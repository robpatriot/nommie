package deployscripts_test

import (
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

// A stop signal that arrives while the record is being written is held until
// the start is done, and the program then ends.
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
		t.Fatalf("the program did not end after the start was done; log %q", b.log())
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
