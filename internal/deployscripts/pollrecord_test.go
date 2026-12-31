package deployscripts_test

import (
	"strings"
	"syscall"
	"testing"
	"time"
)

// wantUndone checks a look that could not start its deploy: it ends with 0,
// says why, keeps no container and leaves the record before as it was.
func (p *pollStage) wantUndone(t *testing.T, res result) {
	t.Helper()
	if res.code != 0 || res.stderr == "" {
		t.Errorf("exit %d, stderr %q; want 0 and the reason logged", res.code, res.stderr)
	}
	if c, ok := p.eng.containerOf(plContainer); ok {
		t.Errorf("container %+v kept; want it removed", c)
	}
	if record, ok := p.eng.config(plRecord); !ok || record != plOld {
		t.Errorf("record %q (kept %v); want the one before, %q", record, ok, plOld)
	}
}

// A write of the record that fails once: the record before is put back, and
// the next look tries again.
func TestPollWhenTheRecordFailsOnce(t *testing.T) {
	t.Parallel()
	p := newPollStage(t)
	p.eng.addConfig(plRecord, plOld)
	p.eng.set("DOCKER_CONFIG_CREATE_FAIL_ONCE", plRecord)
	p.wantUndone(t, p.look("releases"))
	if starts := p.eng.calls("start "); len(starts) != 0 {
		t.Errorf("started %v; want nothing", starts)
	}

	p.eng.set("DOCKER_CONFIG_CREATE_FAIL_ONCE", "")
	p.wantStarted(t, p.look("releases"), "v2027.3.1")
}

// A record that can be neither written nor put back: the log names the version
// that was recorded, which nothing else then holds.
func TestPollWhenTheRecordCannotBePutBack(t *testing.T) {
	t.Parallel()
	p := newPollStage(t)
	p.eng.addConfig(plRecord, plOld)
	p.eng.set("DOCKER_CONFIG_CREATE_FAIL_FOR", plRecord)
	res := p.look("releases")
	if res.code != 0 {
		t.Errorf("exit %d, stderr %q; want 0", res.code, res.stderr)
	}
	if starts := p.eng.calls("start "); len(starts) != 0 {
		t.Errorf("started %v; want nothing", starts)
	}
	if c, ok := p.eng.containerOf(plContainer); ok {
		t.Errorf("container %+v kept; want it removed", c)
	}
	if !strings.Contains(res.stderr, "v2027.2.1") {
		t.Errorf("log %q does not name the version recorded before, v2027.2.1", res.stderr)
	}
}

// A record of the new version that was written although Docker reported a
// failure does not stay: it would mark the version as started when it never was.
func TestPollWhenTheRecordIsWrittenAndReportedFailed(t *testing.T) {
	t.Parallel()
	for name, before := range map[string]string{
		"a record before":  plOld,
		"no record before": "",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := newPollStage(t)
			if before != "" {
				p.eng.addConfig(plRecord, before)
			}
			p.eng.set("DOCKER_CONFIG_CREATE_LIE_ONCE", plRecord)
			res := p.look("releases")
			if res.code != 0 || res.stderr == "" {
				t.Errorf("exit %d, stderr %q; want 0 and the reason logged", res.code, res.stderr)
			}
			if starts := p.eng.calls("start "); len(starts) != 0 {
				t.Errorf("started %v; want nothing", starts)
			}
			if c, ok := p.eng.containerOf(plContainer); ok {
				t.Errorf("container %+v kept; want it removed", c)
			}
			if record, ok := p.eng.config(plRecord); ok != (before != "") || record != before {
				t.Errorf("record %q (kept %v); want %q", record, ok, before)
			}

			p.wantStarted(t, p.look("releases"), "v2027.3.1")
		})
	}
}

// A start that fails with nothing run puts the record before back, and with it
// the memory of the version it named.
func TestPollWhenTheStartFailsTheRecordBeforeIsPutBack(t *testing.T) {
	t.Parallel()
	p := newPollStage(t)
	p.eng.addConfig(plRecord, plOld)
	p.eng.set("DOCKER_START_FAIL", "1")
	p.wantUndone(t, p.look("releases"))
	if starts := p.eng.calls("start "); len(starts) != 1 {
		t.Errorf("starts %v; want the one that failed", starts)
	}

	p.eng.set("DOCKER_START_FAIL", "")
	p.wantStarted(t, p.look("releases"), "v2027.3.1")
}

// A stop signal during the wait ends the program at once, with 128 and the
// signal's number, and starts nothing more.
func TestPollExitCodeOnASignalDuringTheWait(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		signal syscall.Signal
		code   int
	}{
		"TERM": {syscall.SIGTERM, 143},
		"INT":  {syscall.SIGINT, 130},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := newPollStage(t)
			b := p.startPoll(t, "ACCEPTS=releases")
			if !waitFor(10*time.Second, func() bool { return strings.Contains(b.log(), "starting") }) {
				t.Fatalf("no deploy was started; log %q", b.log())
			}
			before := p.state()
			if err := b.cmd.Process.Signal(c.signal); err != nil {
				t.Fatal(err)
			}
			select {
			case <-b.done:
			case <-time.After(5 * time.Second):
				t.Fatalf("the program did not end; log %q", b.log())
			}
			if got := b.cmd.ProcessState.ExitCode(); got != c.code {
				t.Errorf("exit %d, log %q; want %d", got, b.log(), c.code)
			}
			if after := p.state(); after != before {
				t.Errorf("state after the stop %+v; want %+v", after, before)
			}
		})
	}
}
