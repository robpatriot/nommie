package poller_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/robpatriot/nommie/internal/deployer/docker"
	"github.com/robpatriot/nommie/internal/deployer/environment"
)

// lacking is a world whose one new version lacks two things.
func lacking() *world {
	w := ready()
	w.publish("v2027.1.2", 1500, 500)
	w.answers = []checkAnswer{exit(3, "a\n\nb\n")}
	return w
}

func TestLookGoesByTheCheck(t *testing.T) {
	for name, c := range map[string]struct {
		answer                checkAnswer
		deploys, holds, again bool
	}{
		"nothing lacking":            {answer: checkAnswer{}, deploys: true},
		"a version before the check": {answer: exit(2, ""), deploys: true},
		"something lacking":          {answer: exit(3, "a\n"), holds: true},
		"lacking, naming nothing":    {answer: exit(3, "\n \n"), again: true},
		"exit 1":                     {answer: exit(1, "a\n"), again: true},
		"docker failed":              {answer: exit(125, ""), again: true},
		"killed":                     {answer: exit(137, ""), again: true},
		"no exit code":               {answer: checkAnswer{err: errors.New("broken")}, again: true},
	} {
		t.Run(name, func(t *testing.T) {
			w := ready()
			w.answers = []checkAnswer{c.answer}
			log := w.look()
			if got := w.starts() == 1; got != c.deploys {
				t.Errorf("deployed %v, want %v; log %q", got, c.deploys, log)
			}
			if got := w.counts["Hold"] == 1; got != c.holds {
				t.Errorf("held %v, want %v; log %q", got, c.holds, log)
			}
			if name == "a version before the check" && !strings.Contains(log, "no check") {
				t.Errorf("log %q does not say that the version had no check", log)
			}
			if !c.again {
				return
			}
			if log == "" || w.recorded() != "" || w.counts["CreateAutomatic"] != 0 || w.counts["TakeLock"] != 0 {
				t.Errorf("record %q, calls %v, log %q; want nothing done and the reason said", w.recorded(), w.calls, log)
			}
			if w.counts["RemoveCheck"] != 1 {
				t.Errorf("calls %v; want the check's container removed", w.calls)
			}
			w.look()
			if w.counts["Check"] != 2 {
				t.Errorf("%d checks over two looks, want 2", w.counts["Check"])
			}
		})
	}
}

func TestLookHoldsForWhatAVersionLacks(t *testing.T) {
	w := lacking()
	w.answers = []checkAnswer{exit(3, "a\n"), exit(3, "b\n\nc\n")}
	log := w.look()
	holds(t, log, "held", next)

	calls := w.made("TakeLock", "BackendService", "Check", "Hold", "ReleaseLock", "StoreHold")
	calls = calls[slices.IndexFunc(calls, func(c string) bool { return strings.HasPrefix(c, "TakeLock") }):]
	want := []string{
		"TakeLock the poller, to hold staging for " + next,
		"BackendService",
		"Check " + deployerImage(next),
		"BackendService",
		"Hold " + next + " needs: b; c",
		"ReleaseLock lock-1",
		"StoreHold " + next + " b; c",
	}
	if !slices.Equal(calls, want) {
		t.Errorf("calls from the lock on:\n%q\nwant\n%q", calls, want)
	}
	if w.recorded() != "" || w.counts["CreateAutomatic"] != 0 || w.counts["Pull"] != 1 {
		t.Errorf("record %q, calls %v; want nothing recorded and no lower version tried", w.recorded(), w.calls)
	}

	// The environment is held: neither the registry nor the check is asked.
	tags, checks := w.counts["Tags"], w.counts["Check"]
	w.look()
	if w.counts["Tags"] != tags || w.counts["Check"] != checks {
		t.Errorf("calls %v; want a held environment to ask neither", w.calls)
	}
}

func TestLookHoldsAgainForTheSameReason(t *testing.T) {
	w := lacking()
	first := w.look()
	held := w.look() // says the hold as it finds it, which is the same message
	w.resume()
	second := w.look()
	if strings.Count(first, "held") != 1 || held != "" || strings.Count(second, "held") != 1 {
		t.Errorf("logs %q, %q, %q; want the new hold logged though it says what the one before did", first, held, second)
	}
}

func TestLookKeepsAHoldThatCannotBeWrittenForTheAdminPage(t *testing.T) {
	w := lacking()
	w.hook = failOnce("StoreHold")
	log := w.look()
	if w.service.Labels[environment.StartedBy] != environment.Manual || w.taken || w.recorded() != "" {
		t.Errorf("labels %v, locked %v, record %q; want the hold alone to stand", w.service.Labels, w.taken, w.recorded())
	}
	if strings.Count(log, "\n") != 2 {
		t.Errorf("log %q; want the hold and the failure", log)
	}
	if again := w.look(); again != "" {
		t.Errorf("log %q; want the failure not to count as the last message", again)
	}
}

func TestLookHoldsOnlyWhenTheSecondAnswerStillLacks(t *testing.T) {
	for name, c := range map[string]struct {
		answer     checkAnswer
		unanswered bool
	}{
		"nothing lacking":            {answer: checkAnswer{}},
		"a version before the check": {answer: exit(2, "")},
		"naming nothing":             {answer: exit(3, "\n"), unanswered: true},
		"docker failed":              {answer: exit(125, ""), unanswered: true},
	} {
		t.Run(name, func(t *testing.T) {
			w := lacking()
			w.answers = []checkAnswer{exit(3, "a\n"), c.answer}
			wantNothing(t, w)
			if w.counts["Check"] != 2 || w.taken || w.counts["StoreHold"] != 0 || w.counts["Pull"] != 1 {
				t.Errorf("calls %v; want the lock released and nothing else", w.calls)
			}
			removed := w.made("ReleaseLock", "RemoveCheck")
			if c.unanswered && !slices.Equal(removed, []string{"ReleaseLock lock-1", "RemoveCheck"}) {
				t.Errorf("calls %v; want the lock released before the container is removed", removed)
			}
		})
	}
}

func TestLookGivesACheckItsLimit(t *testing.T) {
	for name, answers := range map[string][]checkAnswer{
		"first":  {{hangs: true}},
		"second": {exit(3, "a\n"), {hangs: true}},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := ready()
				w.answers = answers
				start := time.Now()
				wantNothing(t, w)
				if waited := time.Since(start); waited != 30*time.Second {
					t.Errorf("the look took %s, want the check's 30s", waited)
				}
				if w.taken || w.counts["RemoveCheck"] != 1 {
					t.Errorf("locked %v, calls %v; want no lock and no container left", w.taken, w.calls)
				}
			})
		})
	}
}

func TestLookHoldsOnlyWhenTheBackendHasSettled(t *testing.T) {
	for state, settled := range map[string]bool{
		"": true, "completed": true, "rollback_completed": true,
		"updating": false, "paused": false, "rollback_started": false, "rollback_paused": false,
	} {
		t.Run("state "+state, func(t *testing.T) {
			w := lacking()
			w.service.UpdateState = state
			log := w.look()
			if got := w.counts["Hold"] == 1; got != settled {
				t.Errorf("held %v, want %v; log %q", got, settled, log)
			}
			if log == "" || w.taken {
				t.Errorf("locked %v, log %q", w.taken, log)
			}
		})
	}
}

func TestLookLeavesAHoldByAPersonOrAnothersLock(t *testing.T) {
	for name, meanwhile := range map[string]func(w *world){
		"held by a person": func(w *world) { w.hold("") },
		"another's lock":   func(w *world) { w.taken = true },
	} {
		t.Run(name, func(t *testing.T) {
			w := lacking()
			w.hook = func(op string, n int) error {
				if op == "TakeLock" {
					meanwhile(w)
				}
				return nil
			}
			wantNothing(t, w)
			if w.counts["Check"] != 1 || w.counts["StoreHold"] != 0 {
				t.Errorf("calls %v; want the check not asked again", w.calls)
			}
			// Another's lock is never removed.
			if name == "another's lock" && (!w.taken || w.counts["ReleaseLock"] != 0) {
				t.Errorf("calls %v; want the lock left", w.calls)
			}
			if name == "held by a person" && w.taken {
				t.Errorf("calls %v; want the lock released", w.calls)
			}
		})
	}
}

// runStopped runs a looping poller whose context ends as the nth call of
// method begins, and wants Run to give the context's cause.
func runStopped(t *testing.T, w *world, method string, nth int, then func(op string, n int) error) {
	t.Helper()
	stopped := errors.New("stopped")
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)
	w.hook = func(op string, n int) error {
		if op == method && n == nth {
			cancel(stopped)
		}
		if then != nil {
			return then(op, n)
		}
		return nil
	}
	if err := w.poller.Run(ctx, false); !errors.Is(err, stopped) {
		t.Fatalf("Run returned %v; want the context's cause; calls %v", err, w.calls)
	}
}

func TestRunStoppedWhileHoldingReleasesTheLock(t *testing.T) {
	// The lock is a change, which runs to its end once begun.
	t.Run("as the lock is taken", func(t *testing.T) {
		w := lacking()
		stopped := errors.New("stopped")
		ctx, cancel := context.WithCancelCause(context.Background())
		defer cancel(nil)
		w.lockTaken = func() { cancel(stopped) }
		if err := w.poller.Run(ctx, false); !errors.Is(err, stopped) {
			t.Fatalf("Run returned %v; want the context's cause", err)
		}
		if w.counts["TakeLock"] != 1 || w.taken || w.counts["Hold"] != 0 {
			t.Errorf("locked %v, calls %v; want the lock released and no hold", w.taken, w.calls)
		}
	})
	t.Run("during the second check", func(t *testing.T) {
		w := lacking()
		runStopped(t, w, "Check", 2, nil)
		if w.checksRemoved != 1 {
			t.Errorf("calls %v; want the check's container removed", w.calls)
		}
		if w.taken || w.counts["Hold"] != 0 {
			t.Errorf("locked %v, calls %v; want the lock released and no hold", w.taken, w.calls)
		}
		want := []string{"ReleaseLock lock-1", "RemoveCheck"}
		if got := w.made("ReleaseLock", "RemoveCheck"); !slices.Equal(got, want) {
			t.Errorf("calls %v; want %v", got, want)
		}
	})
}

// A deploy by a person that began during the check is neither replaced nor
// uses the version up.
func TestLookReadsTheHoldAndTheLockAgainAfterTheCheck(t *testing.T) {
	for name, meanwhile := range map[string]func(w *world){
		"held":   func(w *world) { w.hold("") },
		"locked": func(w *world) { w.taken = true },
	} {
		for _, answer := range []checkAnswer{{}, exit(2, "")} {
			t.Run(fmt.Sprintf("%s, %v", name, answer.err), func(t *testing.T) {
				w := ready()
				w.answers = []checkAnswer{answer}
				w.container = &docker.Container{Status: "exited"}
				w.hook = func(op string, n int) error {
					if op == "Check" {
						meanwhile(w)
					}
					return nil
				}
				wantNothing(t, w)
				if got := w.changes(); len(got) != 0 {
					t.Errorf("changes %v; want none", got)
				}
			})
		}
	}
}

// earlier is a world whose last automatic deploy, of v2027.1.2, has ended.
func earlier() *world {
	w := ready()
	w.record = &environment.Deployed{At: "2027-01-01T00:00:00Z", Version: "v2027.1.2"}
	w.container = &docker.Container{Status: "exited"}
	return w
}

func TestLookTriesAgainWhenTheContainerCannotBeReplaced(t *testing.T) {
	for _, method := range []string{"RemoveAutomatic", "CreateAutomatic"} {
		t.Run(method, func(t *testing.T) {
			w := earlier()
			w.hook = failOnce(method)
			wantNothing(t, w)
			wantStarted(t, w, next)
		})
	}
}

func TestLookStartsNothingWhenTheRecordCannotBeWritten(t *testing.T) {
	w := earlier()
	w.hook = failOnce("RecordAutomatic")
	w.look()
	if w.starts() != 0 || w.status() != "" || w.recorded() != "v2027.1.2" {
		t.Errorf("starts %d, container %q, record %q; want the new container removed and the record kept", w.starts(), w.status(), w.recorded())
	}
	wantStarted(t, w, next)
}

func TestLookNamesTheEarlierVersionWhenTheRecordCannotBePutRight(t *testing.T) {
	w := earlier()
	w.hook = func(op string, n int) error {
		if op == "RecordAutomatic" {
			w.record = &environment.Deployed{At: "2027-02-01T00:00:00Z", Version: next}
			return fmt.Errorf("%w: docker failed", environment.ErrRecordUnknown)
		}
		return nil
	}
	log := w.look()
	holds(t, log, "v2027.1.2")
	if w.starts() != 0 || w.status() != "" {
		t.Errorf("starts %d, container %q; want the new container removed", w.starts(), w.status())
	}
	// The next look goes by the record it finds.
	w.hook = nil
	wantNothing(t, w)
}

func TestLookTriesAgainAContainerThatNeverRan(t *testing.T) {
	for _, recorded := range []bool{true, false} {
		t.Run(fmt.Sprintf("a record before %v", recorded), func(t *testing.T) {
			w := earlier()
			before := "v2027.1.2"
			if !recorded {
				w.record, before = nil, ""
			}
			w.hook = failOnce("StartAutomatic")
			w.look()
			if w.status() != "" || w.recorded() != before {
				t.Errorf("container %q, record %q; want none, and %q", w.status(), w.recorded(), before)
			}
			wantStarted(t, w, next)
		})
	}
}

func TestLookRemovesLaterAContainerItCouldNotRemove(t *testing.T) {
	for _, method := range []string{"RecordAutomatic", "StartAutomatic"} {
		t.Run(method, func(t *testing.T) {
			w := ready()
			w.hook = func(op string, n int) error {
				if n == 1 && (op == method || op == "RemoveAutomatic") {
					return errors.New("docker failed")
				}
				return nil
			}
			w.look()
			if w.status() != "created" || w.recorded() != "" {
				t.Fatalf("container %q, record %q; want the container left and no record", w.status(), w.recorded())
			}
			wantStarted(t, w, next)
		})
	}
}

func TestLookKeepsAContainerThatMayHaveRun(t *testing.T) {
	for name, c := range map[string]struct {
		status     string
		unreadable bool
		unrestored bool
	}{
		"running":                  {status: "running"},
		"exited":                   {status: "exited"},
		"its state unreadable":     {status: "created", unreadable: true},
		"the record not put right": {status: "created", unrestored: true},
	} {
		t.Run(name, func(t *testing.T) {
			w := ready()
			w.hook = func(op string, n int) error {
				switch {
				case op == "StartAutomatic":
					w.container.Status = c.status
					return errors.New("docker failed")
				case op == "AutomaticContainer" && n > 1 && c.unreadable:
					return errors.New("docker failed")
				case op == "RestoreAutomatic" && c.unrestored:
					return fmt.Errorf("%w: docker failed", environment.ErrRecordUnknown)
				}
				return nil
			}
			log := w.look()
			holds(t, log, "not tried again")
			if w.status() != c.status || w.recorded() != next || w.counts["RemoveAutomatic"] != 0 {
				t.Errorf("container %q, record %q, calls %v; want both kept", w.status(), w.recorded(), w.calls)
			}
			w.hook = nil
			w.look()
			if w.starts() != 1 {
				t.Errorf("%d starts; want the version not tried again", w.starts())
			}
		})
	}
}

// A signal once the recording has begun ends the poller only after the start,
// or its undoing.
func TestRunStoppedWhileRecordingFinishesFirst(t *testing.T) {
	for name, c := range map[string]struct {
		fails    string
		status   string
		recorded string
	}{
		"the start":                           {status: "running", recorded: next},
		"the record fails":                    {fails: "RecordAutomatic", recorded: "v2027.1.2"},
		"the start fails, nothing having run": {fails: "StartAutomatic", recorded: "v2027.1.2"},
	} {
		t.Run(name, func(t *testing.T) {
			w := earlier()
			runStopped(t, w, "RecordAutomatic", 1, func(op string, n int) error {
				if op == c.fails {
					return errors.New("docker failed")
				}
				return nil
			})
			if w.status() != c.status || w.recorded() != c.recorded {
				t.Errorf("container %q, record %q; want %q and %q; calls %v", w.status(), w.recorded(), c.status, c.recorded, w.calls)
			}
		})
	}
}
