package poller_test

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/deployer/docker"
	"github.com/robpatriot/nommie/internal/deployer/environment"
	"github.com/robpatriot/nommie/internal/deployer/registry"
	"github.com/robpatriot/nommie/internal/deployer/schema"
)

// ready is a world with one version that may be deployed.
func ready() *world {
	w := newWorld()
	w.publish(next, 2000, 500)
	return w
}

// wantNothing looks once, and wants no deploy's container created or started,
// no record written and nothing held, and the reason said.
func wantNothing(t *testing.T, w *world) string {
	t.Helper()
	before := w.recorded()
	created, started := w.created, w.starts()
	recorded, held := w.counts["RecordAutomatic"], w.counts["Hold"]
	log := w.look()
	if w.created != created || w.starts() != started || w.counts["RecordAutomatic"] != recorded ||
		w.counts["Hold"] != held || w.recorded() != before {
		t.Errorf("record %q, was %q; calls %v; want nothing started", w.recorded(), before, w.calls)
	}
	if log == "" {
		t.Error("nothing was said")
	}
	return log
}

// wantStarted looks once, and wants a deploy of v started.
func wantStarted(t *testing.T, w *world, v string) string {
	t.Helper()
	started := w.starts()
	log := w.look()
	if w.starts() != started+1 || w.status() != "running" || w.recorded() != v ||
		w.container.Labels[environment.AutomaticDeploy] != v {
		t.Fatalf("status %q, record %q; want a deploy of %s started; log %q; calls %v", w.status(), w.recorded(), v, log, w.calls)
	}
	return log
}

func holds(t *testing.T, log string, words ...string) {
	t.Helper()
	for _, word := range words {
		if !strings.Contains(log, word) {
			t.Errorf("log %q does not hold %q", log, word)
		}
	}
}

func TestLookStartsNothingWithoutABackend(t *testing.T) {
	w := ready()
	w.deployed = false
	wantNothing(t, w)
	if got := w.made("Tags", "Pull", "Check"); len(got) != 0 {
		t.Errorf("calls %v; want neither registry nor image asked", got)
	}
}

func TestLookStartsNothingWhileHeld(t *testing.T) {
	for _, c := range []struct{ reason, word string }{
		{"v9 needs: a stored value", "v9 needs: a stored value"},
		{"", "person"},
	} {
		w := ready()
		w.hold(c.reason)
		holds(t, wantNothing(t, w), c.word)
		if got := w.made("Tags", "Pull", "Check"); len(got) != 0 {
			t.Errorf("calls %v; want the registry not asked", got)
		}
	}
}

func TestLookStartsNothingWhileADeployRunsOrTheLockIsTaken(t *testing.T) {
	cases := map[string]func(w *world){"locked": func(w *world) { w.taken = true }}
	for _, status := range []string{"running", "restarting", "paused", "removing"} {
		cases[status] = func(w *world) { w.container = &docker.Container{Status: status} }
	}
	for name, set := range cases {
		t.Run(name, func(t *testing.T) {
			w := ready()
			set(w)
			status := w.status()
			wantNothing(t, w)
			if got := w.changes(); len(got) != 0 || w.status() != status {
				t.Errorf("changes %v, container %q; want both left alone", got, w.status())
			}
		})
	}
}

func TestLookStartsNothingWithoutAVersionFromTheRegistry(t *testing.T) {
	for name, c := range map[string]struct {
		set  func(w *world)
		word string
	}{
		"denied":  {func(w *world) { w.listFailed = &registry.Error{Denied: true, What: "port 1234"} }, "denied"},
		"unknown": {func(w *world) { w.listFailed = &registry.Error{What: "port 1234"} }, "unknown"},
		"candidates alone, for releases": {func(w *world) {
			w.tags = []string{"latest", "v2027.3.1-rc.1"}
		}, "releases"},
	} {
		t.Run(name, func(t *testing.T) {
			w := ready()
			c.set(w)
			log := wantNothing(t, w)
			holds(t, log, c.word)
			if strings.Contains(log, "1234") {
				t.Errorf("log %q holds the registry's reason, which may differ at each look", log)
			}
			if got := w.made("Pull"); len(got) != 0 {
				t.Errorf("pulls %v; want none", got)
			}
		})
	}
}

func TestLookStartsAVersionOnce(t *testing.T) {
	w := ready()
	wantStarted(t, w, next)
	// The deploy failed: nothing of the service changed.
	w.container.Status = "exited"
	wantNothing(t, w)

	w.publish("v2027.3.1", 3000, 500)
	before := len(w.calls)
	wantStarted(t, w, "v2027.3.1")
	want := []string{
		"RemoveAutomatic",
		"CreateAutomatic " + deployerImage("v2027.3.1") + " v2027.3.1",
		"RecordAutomatic v2027.3.1",
		"StartAutomatic",
	}
	w.calls = w.calls[before:]
	if got := w.changes(); !slices.Equal(got, want) {
		t.Errorf("changes %v; want %v", got, want)
	}
	if got := w.made("Check", "CreateAutomatic"); len(got) != 2 || got[0] != "Check "+deployerImage("v2027.3.1") {
		t.Errorf("calls %v; want the version's check before anything is created", got)
	}
}

// Docker not answering is never taken for "not there".
func TestLookStartsNothingWhenDockerCannotBeAsked(t *testing.T) {
	for _, c := range []struct {
		op string
		n  int
		// lacking makes the check find something, so that the look would hold.
		lacking bool
	}{
		{op: "BackendService", n: 1},
		{op: "AutomaticContainer", n: 1},
		{op: "Locked", n: 1},
		{op: "LastAutomatic", n: 1},
		{op: "ImageLabels", n: 1}, // of the running backend
		{op: "SchemaRecord", n: 1},
		{op: "Pull", n: 1},
		{op: "ImageLabels", n: 2}, // of the version
		{op: "BackendService", n: 2},
		{op: "Locked", n: 2},
		{op: "TakeLock", n: 1, lacking: true},
		{op: "BackendService", n: 2, lacking: true},
		{op: "BackendService", n: 3, lacking: true},
	} {
		t.Run(fmt.Sprintf("%s %d lacking=%v", c.op, c.n, c.lacking), func(t *testing.T) {
			w := ready()
			if c.lacking {
				w.answers = []checkAnswer{exit(3, "a\n")}
			}
			failed := false
			w.hook = func(op string, n int) error {
				if op == c.op && n == c.n {
					failed = true
					return &docker.Error{Command: "docker", Code: 1, Message: "cannot connect"}
				}
				return nil
			}
			wantNothing(t, w)
			if !failed {
				t.Fatalf("the question was not asked; calls %v", w.calls)
			}
			if w.taken || w.counts["StoreHold"] != 0 {
				t.Errorf("lock taken %v, calls %v; want no lock left and no hold stored", w.taken, w.calls)
			}
		})
	}
}

func TestRunLooksAgainAfterTheIntervalUntilItsContextEnds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld() // nothing in the registry
		start := time.Now()
		var looked []time.Duration
		var alike string
		w.hook = func(op string, n int) error {
			if op != "Tags" {
				return nil
			}
			looked = append(looked, time.Since(start))
			// Three looks alike, and then a version is listed.
			if n == 4 {
				alike = w.logged()
				w.publish(next, 2000, 500)
			}
			return nil
		}
		// The context ends in the middle of the fourth wait.
		stopped := errors.New("stopped")
		ctx, cancel := context.WithTimeoutCause(context.Background(), 3*time.Minute+30*time.Second, stopped)
		defer cancel()

		if err := w.poller.Run(ctx, false); !errors.Is(err, stopped) {
			t.Errorf("Run returned %v; want the context's cause", err)
		}
		if waited := time.Since(start); waited != 3*time.Minute+30*time.Second {
			t.Errorf("Run ended after %s; want as its context did", waited)
		}
		if want := []time.Duration{0, time.Minute, 2 * time.Minute, 3 * time.Minute}; !slices.Equal(looked, want) {
			t.Errorf("looks at %v, want %v", looked, want)
		}
		if !regexp.MustCompile(`^\d\d:\d\d:\d\d poll: [^\n]+\n$`).MatchString(alike) {
			t.Errorf("log %q over three looks alike; want one line, \"<HH:MM:SS> poll: <message>\"", alike)
		}
		if w.recorded() != next {
			t.Errorf("record %q; want the version listed meanwhile", w.recorded())
		}
	})
}

func TestLookStepsUpThroughTheVersionsItCanReach(t *testing.T) {
	w := newWorld()
	w.schema = &schema.Record{Tag: "x", CommitTime: 1000, BoundaryName: "all", Reason: schema.History}
	w.publish("v2027.2.1", 2000, 500)
	w.publish("v2027.3.1", 3000, 1500)
	w.publish("v2027.4.1", 4000, 2500)

	holds(t, wantStarted(t, w, "v2027.2.1"), "v2027.4.1", "v2027.3.1", "removal")
	w.arrives("v2027.2.1", 2000, 500)
	holds(t, wantStarted(t, w, "v2027.3.1"), "v2027.4.1", "removal")
	w.arrives("v2027.3.1", 3000, 1500)
	wantStarted(t, w, "v2027.4.1")

	// No image was pulled below the one chosen, and each only once.
	want := []string{"Pull " + deployerImage("v2027.4.1"), "Pull " + deployerImage("v2027.3.1"), "Pull " + deployerImage("v2027.2.1")}
	if got := w.made("Pull"); !slices.Equal(got, want) {
		t.Errorf("pulls %v; want %v", got, want)
	}
}

func TestLookNeverGoesBackToTheRecordedOrTheRunningName(t *testing.T) {
	for name, set := range map[string]func(w *world){
		"recorded": func(w *world) { w.record = &environment.Deployed{At: "2027-01-01T00:00:00Z", Version: "v2027.3.1"} },
		"running":  func(w *world) { w.runs("run3", "v2027.3.1", 1000) },
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld()
			w.publish("v2027.2.1", 1100, 500)
			w.publish("v2027.3.1", 1200, 500)
			w.publish("v2027.4.1", 4000, 2500) // refused
			set(w)
			for range 2 {
				wantNothingQuietly(t, w)
			}
			want := []string{"Pull " + deployerImage("v2027.4.1")}
			if got := w.made("Pull"); !slices.Equal(got, want) {
				t.Errorf("pulls %v over two looks; want %v alone", got, want)
			}
		})
	}
}

// wantNothingQuietly is a look that may repeat the message before.
func wantNothingQuietly(t *testing.T, w *world) {
	t.Helper()
	w.look()
	if w.starts() != 0 || w.counts["CreateAutomatic"] != 0 || w.counts["Hold"] != 0 {
		t.Errorf("calls %v; want nothing started", w.calls)
	}
}

// A rollback is a high version on an old commit.
func TestLookDeploysARollbackOnlyWhenTheSchemaServesIt(t *testing.T) {
	for _, c := range []struct {
		boundary int
		served   bool
	}{{800, true}, {1500, false}} {
		t.Run(fmt.Sprintf("served %v", c.served), func(t *testing.T) {
			w := newWorld()
			w.runs("run2", "v2027.2.1", 2000)
			w.schema = &schema.Record{Tag: "x", CommitTime: 2000, BoundaryTime: int64(c.boundary), BoundaryName: running, Reason: schema.Removal}
			w.publish("v2027.3.1", 1000, 0)
			if c.served {
				wantStarted(t, w, "v2027.3.1")
			} else {
				holds(t, wantNothing(t, w), "v2027.3.1")
			}
		})
	}
}

func TestLookPassesOverAnImageWithNoWholeRecord(t *testing.T) {
	w := ready()
	w.publish("v2027.3.1", 3000, 500)
	delete(w.images[deployerImage("v2027.3.1")], "nommie.serves-from")
	holds(t, wantStarted(t, w, next), "v2027.3.1")
}

func TestLookStartsNothingItCannotJudge(t *testing.T) {
	w := ready()
	labels := w.images[backendImage("run0")]
	w.images[backendImage("run0")] = map[string]string{}
	wantNothing(t, w)
	w.images[backendImage("run0")] = labels
	wantStarted(t, w, next)
}

func TestLookNeedsNoCommitTimeOfABackendWithNoReplica(t *testing.T) {
	w := newWorld()
	w.publish(next, 2000, 1500) // does not serve the backend of time 1000
	w.images[backendImage("run0")] = map[string]string{}
	*w.service.Replicas = 0
	wantStarted(t, w, next)
}

func TestLookDeploysTheHighestAllowedVersion(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		w := newWorld()
		at := rapid.IntRange(1, 6)
		backendAt := at.Draw(rt, "running commit time")
		w.runs("run0", "v2027.9.1", backendAt)
		recordAt, recordBoundary := 0, 0
		if rapid.Bool().Draw(rt, "has a schema record") {
			recordAt = at.Draw(rt, "record time")
			recordBoundary = rapid.IntRange(0, recordAt).Draw(rt, "record boundary")
			w.schema = &schema.Record{Tag: "x", CommitTime: int64(recordAt), BoundaryTime: int64(recordBoundary), BoundaryName: running, Reason: schema.Removal}
		}

		// Months from 8, one below the running, to 11: not the order of the
		// text.
		floor := 9
		if month := rapid.IntRange(0, 11).Draw(rt, "recorded month"); month >= 8 {
			w.record = &environment.Deployed{At: "2027-01-01T00:00:00Z", Version: fmt.Sprintf("v2027.%d.1", month)}
			floor = max(floor, month)
		}
		want, input := "", []string{}
		for month := 8; month <= 8+rapid.IntRange(1, 4).Draw(rt, "versions")-1; month++ {
			v := fmt.Sprintf("v2027.%d.1", month)
			target := at.Draw(rt, "target time")
			boundary := rapid.IntRange(0, target).Draw(rt, "target boundary")
			w.publish(v, target, boundary)
			input = append(input, fmt.Sprintf("%s time %d boundary %d", v, target, boundary))

			counts := boundary
			if recordAt > target {
				counts = recordBoundary
			}
			if month > floor && target >= counts && backendAt >= counts {
				want = v // the months rise, so the last is the highest
			}
		}

		before := w.recorded()
		log := w.look()
		if want == "" {
			if w.starts() != 0 || w.created != 0 || w.recorded() != before {
				rt.Fatalf("running %d, record %d back to %d, %v: calls %v; want nothing started", backendAt, recordAt, recordBoundary, input, w.calls)
			}
			return
		}
		if w.starts() != 1 || w.recorded() != want {
			rt.Fatalf("running %d, record %d back to %d, %v: recorded %q, started %d; want %s; log %q",
				backendAt, recordAt, recordBoundary, input, w.recorded(), w.starts(), want, log)
		}
	})
}

// failOnce fails the first call of a method.
func failOnce(method string) func(string, int) error {
	return func(op string, n int) error {
		if op == method && n == 1 {
			return &docker.Error{Command: "docker", Code: 1, Message: "failed"}
		}
		return nil
	}
}

func TestLookTriesNoLowerVersionWhenOneCannotBePulled(t *testing.T) {
	w := ready()
	w.publish("v2027.3.1", 3000, 500)
	w.hook = failOnce("Pull")
	wantNothing(t, w)
	want := []string{"Pull " + deployerImage("v2027.3.1")}
	if got := w.made("Pull"); !slices.Equal(got, want) {
		t.Errorf("pulls %v; want %v", got, want)
	}
	wantStarted(t, w, "v2027.3.1")
}

func TestLookPullsAgainAnImageWhoseLabelsCouldNotBeRead(t *testing.T) {
	w := ready()
	w.publish("v2027.3.1", 3000, 500)
	w.hook = func(op string, n int) error {
		if op == "ImageLabels" && n == 2 { // the first is the running backend's
			return &docker.Error{Command: "docker image inspect", Code: 1}
		}
		return nil
	}
	wantNothing(t, w)
	if got := w.made("Pull"); len(got) != 1 {
		t.Errorf("pulls %v; want no lower version tried", got)
	}
	wantStarted(t, w, "v2027.3.1")
	if got := w.counts["Pull"]; got != 2 {
		t.Errorf("%d pulls over the two looks, want 2: %v", got, w.made("Pull"))
	}
}

func TestLookPullsAgainOnlyAfterAFailureToRunAnImage(t *testing.T) {
	for name, c := range map[string]struct {
		set   func(w *world)
		pulls int
	}{
		"the check found nothing to run": {func(w *world) { w.answers = []checkAnswer{exit(125, ""), {}} }, 2},
		"the container was not created":  {func(w *world) { w.hook = failOnce("CreateAutomatic") }, 2},
		"the lock was taken meanwhile": {func(w *world) {
			w.hook = func(op string, n int) error {
				if op == "Locked" && n == 2 {
					w.taken = true
				}
				return nil
			}
		}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			w := ready()
			c.set(w)
			wantNothing(t, w)
			w.hook = nil
			w.taken = false
			wantStarted(t, w, next)
			if got := w.counts["Pull"]; got != c.pulls {
				t.Errorf("%d pulls over the two looks, want %d", got, c.pulls)
			}
		})
	}
}

func TestLookDeploysAHigherNameForTheRunningCommitOnce(t *testing.T) {
	w := newWorld()
	w.publish(next, 1000, 500)
	wantStarted(t, w, next)

	// The deploy ends: the same commit, under the new name.
	w.runs("run0", next, 1000)
	w.container.Status = "exited"
	wantNothing(t, w)
}
