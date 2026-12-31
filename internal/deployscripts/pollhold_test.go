package deployscripts_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The poller's check of what a version needs, and the hold.

const (
	needsHeldLabel = "nommie.held-for"
	needsReason    = "SITE_BACKENDS is missing; the secret google_client_secret is missing"
	needsHeldFor   = "v2027.3.1 needs: " + needsReason
	needsTodayHeld = "held: staging was deployed by a person; the deployer's resume lifts the hold"
)

var needsOut = []string{"SITE_BACKENDS is missing", "the secret google_client_secret is missing"}

// needsPoll is a poll stage whose check answers with these exit codes.
func needsPoll(t *testing.T, exits string) *pollStage {
	t.Helper()
	p := newPollStage(t)
	p.eng.set("DOCKER_CHECK_EXITS", exits)
	p.eng.set("DOCKER_CHECK_OUT", strings.Join(needsOut, "\n"))
	return p
}

// checkRuns lists the docker calls that ran a deployer's check.
func (p *pollStage) checkRuns() []string {
	var out []string
	for _, c := range p.eng.calls("run ") {
		if strings.HasSuffix(c, " check "+plEnv) {
			out = append(out, c)
		}
	}
	return out
}

func (p *pollStage) wantLockGone(t *testing.T) {
	t.Helper()
	if _, ok := p.eng.config(plLock); ok {
		t.Error("the lock was left")
	}
}

// wantUnheld checks that nothing was held, started or recorded, and that the
// record is still the one given (none when empty).
func (p *pollStage) wantUnheld(t *testing.T, record string) {
	t.Helper()
	if updates := p.eng.calls("service update"); len(updates) != 0 {
		t.Errorf("service updates %v; want none", updates)
	}
	if got := p.eng.labels(plBackend); !slices.Equal(got, []string{"nommie.started-by=automatic"}) {
		t.Errorf("backend labels %v; want them unchanged", got)
	}
	p.wantNothingDeployed(t, record)
	if calls := p.eng.psqlCalls(); len(calls) != 0 {
		t.Errorf("psql was sent %v; want nothing", calls)
	}
}

func (p *pollStage) wantNothingDeployed(t *testing.T, record string) {
	t.Helper()
	if calls := p.eng.calls("create "); len(calls) != 0 {
		t.Errorf("created %v; want no container", calls)
	}
	if calls := p.eng.calls("start "); len(calls) != 0 {
		t.Errorf("started %v", calls)
	}
	got, ok := p.eng.config(plRecord)
	if got != record || ok != (record != "") {
		t.Errorf("record %q (kept %v); want %q", got, ok, record)
	}
}

func (p *pollStage) wantHeldFor(t *testing.T, reason string) {
	t.Helper()
	if got, _ := p.eng.label(plBackend, "nommie.started-by"); got != "manual" {
		t.Errorf("nommie.started-by is %q; want manual", got)
	}
	if got, ok := p.eng.label(plBackend, needsHeldLabel); !ok || got != reason {
		t.Errorf("%s is %q (there: %v); want %q", needsHeldLabel, got, ok, reason)
	}
}

// Criteria 11 and 16.
func TestNeedsPollHoldsForWhatIsMissing(t *testing.T) {
	t.Parallel()
	p := needsPoll(t, "3 3")
	p.eng.addConfig(plRecord, plOld)
	old := container{Status: "exited", Exit: 0, Labels: []string{"nommie.automatic-deploy=v2027.2.1"}, Args: "as before"}
	p.eng.addContainer(plContainer, old)

	res := p.look("releases")
	if res.code != 0 {
		t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
	}
	p.wantHeldFor(t, needsHeldFor)
	p.wantNothingDeployed(t, plOld)
	if got, ok := p.eng.containerOf(plContainer); !ok || got.Status != old.Status || got.Args != old.Args {
		t.Errorf("container %+v (kept %v); want the last deploy's left as it was", got, ok)
	}
	p.wantLockGone(t)

	updates := p.eng.calls("service update")
	if len(updates) != 1 {
		t.Fatalf("service updates %v; want one", updates)
	}
	// Flags that would replace a task.
	for _, flag := range []string{"--force", "--image", "--container-label", "--env-"} {
		if strings.Contains(updates[0], flag) {
			t.Errorf("update %q has %s; want no task replaced", updates[0], flag)
		}
	}
	runs := p.checkRuns()
	if len(runs) != 2 {
		t.Fatalf("checks %v; want two", runs)
	}
	calls := p.eng.calls("")
	taken := lastCall(calls, "config create "+plLock)
	second := lastCall(calls, runs[1])
	update := lastCall(calls, "service update")
	released := lastCall(calls, "config rm")
	if taken < 0 || second <= taken || update <= second || released <= update {
		t.Errorf("lock at %d, second check at %d, update at %d, release at %d; want in that order (%v)",
			taken, second, update, released, calls)
	}
	if first := slices.Index(calls, runs[0]); first > taken {
		t.Errorf("the first check at %d is after the lock at %d; want it to need no lock", first, taken)
	}

	for _, want := range append([]string{"held", "v2027.3.1"}, needsOut...) {
		if !strings.Contains(res.stderr, want) {
			t.Errorf("log %q does not hold %q", res.stderr, want)
		}
	}
	for _, command := range []string{"resume", "deploy/scripts", "docker secret", "values staging"} {
		if strings.Contains(res.stderr, command) {
			t.Errorf("log %q gives %q; want no command or instructions", res.stderr, command)
		}
	}
}

// wantStarted0 checks that a later look deployed v2027.3.1, for a stage that
// has taken the lock before, which wantStarted does not allow.
func (p *pollStage) wantStarted0(t *testing.T, res result) {
	t.Helper()
	c, ok := p.eng.containerOf(plContainer)
	record, _ := p.eng.config(plRecord)
	if res.code != 0 || !ok || c.Status != "running" || !strings.HasSuffix(c.Args, " "+p.deployer("v2027.3.1")+" up "+plEnv) ||
		!strings.HasSuffix(record, " v2027.3.1\n") {
		t.Errorf("exit %d, container %+v (kept %v), record %q, log %q; want a deploy of v2027.3.1",
			res.code, c, ok, record, res.stderr)
	}
}

// lookWhileTakingTheLock runs a look, calls meanwhile as the look is about to
// take the lock, and then lets it go on.
func (p *pollStage) lookWhileTakingTheLock(t *testing.T, meanwhile func()) result {
	t.Helper()
	release := filepath.Join(t.TempDir(), "release")
	done := make(chan result, 1)
	go func() { done <- p.look("releases", "DOCKER_CONFIG_CREATE_WAIT="+release) }()
	waiting := filepath.Join(p.eng.state, "config-create-waiting")
	if !waitFor(20*time.Second, func() bool { _, err := os.Stat(waiting); return err == nil }) {
		t.Fatal("the lock was never taken")
	}
	meanwhile()
	if err := os.WriteFile(release, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	return <-done
}

// Criterion 14: another takes the lock first.
func TestNeedsPollLockTakenByAnother(t *testing.T) {
	t.Parallel()
	p := needsPoll(t, "3")
	p.eng.addConfig(plRecord, plOld)
	res := p.lookWhileTakingTheLock(t, func() {
		p.eng.addConfig(plLock, "2027-03-01T10:20:30Z another deploy")
	})
	if res.code != 0 || !strings.Contains(res.stderr, "another deploy") && !strings.Contains(res.stderr, "busy") {
		t.Errorf("exit %d, stderr %q; want 0 and that the lock is taken", res.code, res.stderr)
	}
	p.wantUnheld(t, plOld)
	if got, ok := p.eng.config(plLock); !ok || got != "2027-03-01T10:20:30Z another deploy" {
		t.Errorf("the other's lock is %q (kept %v); want it left", got, ok)
	}
}

// Swarm's last word on the backend is read from the service: a hold waits
// while an update is under way.
func TestNeedsPollDoesNotHoldWhileTheBackendUpdates(t *testing.T) {
	t.Parallel()
	p := needsPoll(t, "3")
	p.eng.setUpdates(plBackend, "updating")
	if res := p.look("releases"); res.code != 0 || !strings.Contains(res.stderr, "updating") {
		t.Errorf("exit %d, stderr %q; want 0 and that the backend is updating", res.code, res.stderr)
	}
	p.wantLockGone(t)
	p.wantUnheld(t, "")
}

// A check that does not end within CHECK_TIMEOUT, as the lock is held: the lock
// is released and then the check's container removed, which still runs.
func TestNeedsPollGivesUpOnACheck(t *testing.T) {
	t.Parallel()
	p := needsPoll(t, "3")
	p.eng.set("DOCKER_CHECK_BLOCK", "2")
	p.eng.addConfig(plRecord, plOld)
	if res := p.look("releases", "CHECK_TIMEOUT=1"); res.code != 0 || res.stderr == "" {
		t.Errorf("exit %d, stderr %q; want 0 and why", res.code, res.stderr)
	}
	p.wantUnheld(t, plOld)
	p.wantLockGone(t)
	calls := p.eng.calls("")
	released, removed := lastCall(calls, "config rm"), lastCall(calls, "rm --force nommie-staging-check")
	if released < 0 || removed < released {
		t.Errorf("lock released at %d, container removed at %d; want both, in that order (%v)", released, removed, calls)
	}
}

// Criterion 18: a stop while the second check runs, inside the 10 seconds Swarm
// gives.
func TestNeedsPollReleasesTheLockWhenStoppedDuringTheCheck(t *testing.T) {
	t.Parallel()
	for name, sig := range map[string]syscall.Signal{"TERM": syscall.SIGTERM, "INT": syscall.SIGINT} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := needsPoll(t, "3")
			p.eng.set("DOCKER_CHECK_BLOCK", "2")
			b := p.startPoll(t, "ACCEPTS=releases")
			blocked := filepath.Join(p.eng.state, "check-blocked")
			if !waitFor(20*time.Second, func() bool { _, err := os.Stat(blocked); return err == nil }) {
				t.Fatalf("the second check never ran; log %q", b.log())
			}
			if _, ok := p.eng.config(plLock); !ok {
				t.Error("the second check runs without the lock")
			}
			if err := b.cmd.Process.Signal(sig); err != nil {
				t.Fatal(err)
			}
			select {
			case <-b.done:
			case <-time.After(8 * time.Second):
				t.Fatalf("still running 8s after %s; log %q", name, b.log())
			}
			p.wantLockGone(t)
			p.wantUnheld(t, "")
		})
	}
}

// Criterion 18: a stop as the lock is being taken.
func TestNeedsPollReleasesTheLockWhenStoppedWhileTakingIt(t *testing.T) {
	t.Parallel()
	p := needsPoll(t, "3")
	release := filepath.Join(t.TempDir(), "release")
	b := p.startPoll(t, "ACCEPTS=releases", "DOCKER_CONFIG_CREATE_WAIT="+release)
	waiting := filepath.Join(p.eng.state, "config-create-waiting")
	if !waitFor(20*time.Second, func() bool { _, err := os.Stat(waiting); return err == nil }) {
		t.Fatalf("the lock was never taken; log %q", b.log())
	}
	if err := b.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(release, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	select {
	case <-b.done:
	case <-time.After(8 * time.Second):
		t.Fatalf("still running 8s after the lock was taken; log %q", b.log())
	}
	p.wantLockGone(t)
}

// Criterion 25: from stored values with email addresses in every place a fault
// can quote them, through the check's own output, to the poller's log, the
// labels and the columns.
func TestNeedsNoStoredValueReachesTheHold(t *testing.T) {
	t.Parallel()
	const mark = "zqxperson"
	stored := readExample(t)
	for _, v := range []string{"SITE_HOST", "SITE_DNS_ZONE", "SITE_DNS_RECORD", "SITE_DEPLOYS", "SITE_ACCEPTS", "SITE_POLL_INTERVAL", "SITE_BACKENDS"} {
		stored = withLine(stored, v, fmt.Sprintf("%s=%s.%s@private.test", v, mark, strings.ToLower(v)))
	}
	stored = withLine(stored, "SITE_ADMIN_EMAIL", "SITE_ADMIN_EMAIL="+mark+".admin@private.test")
	stored = withLine(stored, "SITE_ALLOWED_EMAILS", "SITE_ALLOWED_EMAILS="+mark+".player@private.test")
	stored = withLine(stored, "SITE_CLIENT_ID", "")
	st := needsBare(t)
	st.eng.addConfig(valuesConfig("check"), stored)
	checked := st.run("", "check", "check")
	if checked.code != 3 {
		t.Fatalf("check: exit %d, stderr %q; want 3", checked.code, checked.stderr)
	}

	p := needsPoll(t, "3")
	p.eng.set("DOCKER_CHECK_OUT", strings.TrimSuffix(checked.stdout, "\n"))
	res := p.look("releases")
	if _, ok := p.eng.label(plBackend, needsHeldLabel); !ok {
		t.Fatalf("not held; log %q", res.stderr)
	}
	seen := map[string]string{"the check's output": checked.stdout + checked.stderr, "the log": res.stderr,
		"the labels": strings.Join(p.eng.labels(plBackend), "\n")}
	for i, c := range p.eng.psqlCalls() {
		seen[fmt.Sprintf("psql call %d", i)] = c.stdin + strings.Join(c.others, "\n")
	}
	if len(p.eng.psqlCalls()) == 0 {
		t.Error("nothing was written to the columns")
	}
	for where, text := range seen {
		for _, value := range []string{mark, "@private.test"} {
			if strings.Contains(text, value) {
				t.Errorf("%s holds %q: %q", where, value, text)
			}
		}
	}
}
