package deployscripts_test

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A docker start that fails with the container no longer only created may have
// started the deploy: the container and the record are kept, and the version is
// not tried again.
func TestPollWhenTheStartFailsAndTheContainerRuns(t *testing.T) {
	t.Parallel()
	p := newPollStage(t)
	p.eng.set("DOCKER_START_FAIL", "running")
	res := p.look("releases")
	if res.code != 0 {
		t.Errorf("exit %d, stderr %q; want 0", res.code, res.stderr)
	}
	c, ok := p.eng.containerOf(plContainer)
	if !ok || c.Status != "running" {
		t.Errorf("container %+v (kept %v); want it kept, running", c, ok)
	}
	if record, ok := p.eng.config(plRecord); !ok || !strings.Contains(record, "v2027.3.1") {
		t.Errorf("record %q (kept %v); want it kept, naming v2027.3.1", record, ok)
	}
	p.wantForbiddenNever(t)

	// The deploy ends, and the next look finds the version started.
	c.Status = "exited"
	p.eng.addContainer(plContainer, c)
	p.eng.set("DOCKER_START_FAIL", "")
	before := p.state()
	p.wantNothing(t, before, p.look("releases"), "already started", "v2027.3.1")
}

// A failed start with the container still created, when its removal fails too:
// the record is still removed, and the next look deploys the version.
func TestPollWhenTheStartFailsAndTheContainerCannotBeRemoved(t *testing.T) {
	t.Parallel()
	p := newPollStage(t)
	p.eng.set("DOCKER_START_FAIL", "1")
	p.eng.set("DOCKER_FAIL", "rm:"+plContainer)
	res := p.look("releases")
	if res.code != 0 {
		t.Errorf("exit %d, stderr %q; want 0", res.code, res.stderr)
	}
	if record, ok := p.eng.config(plRecord); ok {
		t.Errorf("record %q kept; want it removed", record)
	}

	p.eng.set("DOCKER_START_FAIL", "")
	p.eng.set("DOCKER_FAIL", "")
	p.wantStarted(t, p.look("releases"), "v2027.3.1")
}

// A stop signal that arrives while the record is being written is held until
// the start is done, and the script then ends.
func TestPollHoldsASignalUntilTheStartIsDone(t *testing.T) {
	t.Parallel()
	p := newPollStage(t)
	release := filepath.Join(t.TempDir(), "release")
	b := p.startPoll(t, "ACCEPTS=releases", "DOCKER_CONFIG_CREATE_WAIT="+release)
	waiting := filepath.Join(p.eng.state, "config-create-waiting")
	if !waitFor(10*time.Second, func() bool { _, err := os.Stat(waiting); return err == nil }) {
		t.Fatalf("the record was never written; log %q", b.log())
	}
	if err := b.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(release, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	select {
	case <-b.done:
	case <-time.After(5 * time.Second):
		t.Fatalf("the script did not end after the start was done; log %q", b.log())
	}
	c, ok := p.eng.containerOf(plContainer)
	if !ok || c.Status != "running" {
		t.Errorf("container %+v (kept %v); want it running, not merely created", c, ok)
	}
	if record, ok := p.eng.config(plRecord); !ok || !strings.Contains(record, "v2027.3.1") {
		t.Errorf("record %q (kept %v); want it naming v2027.3.1", record, ok)
	}
}

// A docker start that fails while the container is only created: the
// container and the record are removed, and the next look tries again.
func TestPollWhenTheStartFailsAndNothingRan(t *testing.T) {
	t.Parallel()
	p := newPollStage(t)
	p.eng.set("DOCKER_START_FAIL", "1")
	res := p.look("releases")
	if res.code != 0 {
		t.Errorf("exit %d, stderr %q; want 0", res.code, res.stderr)
	}
	if c, ok := p.eng.containerOf(plContainer); ok {
		t.Errorf("container %+v kept; want it removed", c)
	}
	if record, ok := p.eng.config(plRecord); ok {
		t.Errorf("record %q kept; want it removed", record)
	}
	if !strings.Contains(res.stderr, "next look tries again") {
		t.Errorf("log %q does not say that the next look tries again", res.stderr)
	}
	p.wantForbiddenNever(t)

	p.eng.set("DOCKER_START_FAIL", "")
	p.wantStarted(t, p.look("releases"), "v2027.3.1")
}

// Looks that find the backend running the highest version do not pull or run
// the deployer again; once the backend's image changes, the next look deploys.
func TestPollLoopDoesNotPullAgainWhileNothingChanges(t *testing.T) {
	t.Parallel()
	p := newPollStage(t)
	p.backend("commit1", "automatic", 1)
	b := p.startPoll(t, "ACCEPTS=releases", "POLL_INTERVAL=1")
	if !waitFor(10*time.Second, func() bool { return p.backendListings() >= 4 }) {
		t.Fatalf("only %d looks in ten seconds; log %q", p.backendListings(), b.log())
	}
	if pulls := p.eng.calls("pull "); len(pulls) != 1 {
		t.Errorf("pulls %v over four looks; want one", pulls)
	}
	if runs := p.eng.calls("run "); len(runs) != 1 {
		t.Errorf("runs %v over four looks; want one", runs)
	}

	p.backend("run9", "automatic", 1)
	if !waitFor(10*time.Second, func() bool { return len(p.eng.calls("start ")) == 1 }) {
		t.Errorf("the backend's image changed and no deploy was started; log %q", b.log())
	}
	if _, ended := b.stop(2 * time.Second); !ended {
		t.Error("the script did not end after SIGTERM")
	}
}

// POLL_INTERVAL and LIST_TAGS_PAGE are numbers above 0.
func TestPollRefusesABadInterval(t *testing.T) {
	t.Parallel()
	for _, bad := range []string{"0", "-1", "x", "1.5", "1x", " 5"} {
		t.Run(bad, func(t *testing.T) {
			p := newPollStage(t)
			res := p.look("releases", "POLL_INTERVAL="+bad)
			if res.code != 2 {
				t.Errorf("exit %d, stderr %q; want 2", res.code, res.stderr)
			}
			if calls := p.eng.calls(""); len(calls) != 0 {
				t.Errorf("docker was asked %v before the refusal", calls)
			}
			if n := p.reg.asked(); n != 0 {
				t.Errorf("the registry was asked %d times", n)
			}
		})
	}
	t.Run("empty is the default", func(t *testing.T) {
		p := newPollStage(t)
		p.backend("run0", "manual", 1)
		before := p.state()
		p.wantNothing(t, before, p.look("releases", "POLL_INTERVAL="), "held")
	})
}

const backendTags = "owner/nommie-backend"

// lister runs the program's tags.
type lister struct{ program, home string }

func newLister(tb testing.TB) *lister {
	tb.Helper()
	return &lister{program: installProgram(tb, tb.TempDir()), home: tb.TempDir()}
}

func (l *lister) list(image string, extraEnv ...string) result {
	return run(l.home, baseEnv(l.home, extraEnv...), "", l.program, "tags", image)
}

// wantWord checks the whole failure: no tags on standard output, exit 1, and
// one word first on standard error.
func wantListFailure(t *testing.T, res result, word string) {
	t.Helper()
	if res.stdout != "" {
		t.Errorf("stdout %q; want nothing", res.stdout)
	}
	if res.code != 1 {
		t.Errorf("exit %d, stderr %q; want 1", res.code, res.stderr)
	}
	first, _, _ := strings.Cut(res.stderr, "\n")
	if strings.TrimSpace(first) != word {
		t.Errorf("first line of stderr %q; want %q (stderr %q)", first, word, res.stderr)
	}
}

func TestListTagsRefusesABadPage(t *testing.T) {
	t.Parallel()
	l := newLister(t)
	for _, bad := range []string{"0", "-1", "x", "1.5"} {
		t.Run(bad, func(t *testing.T) {
			reg := newFakeRegistry(t)
			reg.setTags(backendTags, "a", "b")
			res := l.list(hostOf(reg.srv)+"/"+backendTags, "LIST_TAGS_PAGE="+bad)
			if res.code != 2 || res.stdout != "" {
				t.Errorf("exit %d, stdout %q, stderr %q; want 2 and nothing", res.code, res.stdout, res.stderr)
			}
			if n := reg.asked(); n != 0 {
				t.Errorf("the registry was asked %d times", n)
			}
		})
	}
}

// A Link to another host is not followed: the list is unknown. A null list is
// an empty one.
func TestListTagsLinkAndNullBody(t *testing.T) {
	t.Parallel()
	l := newLister(t)
	t.Run("a next page at another host", func(t *testing.T) {
		other := serveHandler(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"name":"x","tags":["z"]}`))
		}))
		srv := serveHandler(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Link", `<`+other.URL+`/v2/`+backendTags+`/tags/list?n=2&last=b>; rel="next"`)
			_, _ = w.Write([]byte(`{"name":"x","tags":["a","b"]}`))
		}))
		wantListFailure(t, l.list(hostOf(srv)+"/"+backendTags), "unknown")
	})
	t.Run("tags null", func(t *testing.T) {
		srv := serveHandler(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"name":"x","tags":null}`))
		}))
		res := l.list(hostOf(srv) + "/" + backendTags)
		if res.code != 0 || res.stdout != "" {
			t.Errorf("exit %d, stdout %q, stderr %q; want 0 and nothing", res.code, res.stdout, res.stderr)
		}
	})
}

// statusLines reads the name: value lines of the status.
func statusLines(out string) map[string]string {
	m := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		if k, v, ok := strings.Cut(line, ": "); ok {
			m[k] = v
		}
	}
	return m
}

// Docker that cannot be asked gives unknown, and the exit is 0.
func TestStatusWhenDockerCannotBeAsked(t *testing.T) {
	t.Parallel()
	const at = "2027-03-01T10:20:30Z"
	cases := []struct {
		name    string
		fail    string
		unknown []string
	}{
		{"the services cannot be listed", "service:ls", []string{"running", "held", "polling"}},
		{"the backend cannot be inspected", "service:inspect", []string{"running", "held"}},
		{"the configs cannot be listed", "config:ls", []string{"last automatic", "last automatic result"}},
		{"the containers cannot be listed", "ps:--all", []string{"last automatic result"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := newStatusStage(t)
			p.eng.addConfig(plRecord, at+" v2027.2.1\n")
			p.eng.addContainer(plContainer, container{Status: "exited", Exit: 0, Labels: []string{"nommie.automatic-deploy=v2027.2.1"}})
			p.eng.set("DOCKER_FAIL", c.fail)
			res := p.status()
			if res.code != 0 {
				t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
			}
			got := statusLines(res.stdout)
			for _, name := range c.unknown {
				if got[name] != "unknown" {
					t.Errorf("%s is %q; want unknown (stdout %q)", name, got[name], res.stdout)
				}
			}
			if got["environment"] != plEnv {
				t.Errorf("environment is %q; want %s", got["environment"], plEnv)
			}
		})
	}
}

// Docker that cannot be asked at one of the poller's questions: nothing is
// started, and the log says so.
func TestPollWhenDockerCannotBeAsked(t *testing.T) {
	t.Parallel()
	for name, fail := range map[string]string{
		"the backend's listing": "service:ls",
		"the backend's label":   "service:inspect",
		"the containers":        "ps:--all",
		"the lock's listing":    "config:ls",
		"the record":            "config:inspect",
	} {
		t.Run(name, func(t *testing.T) {
			p := newPollStage(t)
			p.eng.addConfig(plRecord, plOld)
			p.eng.set("DOCKER_FAIL", fail)
			before := p.state()
			res := p.look("releases")
			p.wantNothing(t, before, res, "Docker cannot be asked")
			if got, _ := p.eng.config(plRecord); got != plOld {
				t.Errorf("record %q; want it unchanged", got)
			}
		})
	}
}
