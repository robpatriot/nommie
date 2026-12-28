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
	needsTodayHeld = "held: staging was deployed by a person; deploy/scripts/resume lifts the hold"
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

// Criteria 8 and 9: the chosen version's deployer is asked before anything is
// created or recorded, and on 0 the deploy goes on.
func TestNeedsPollChecksBeforeItStarts(t *testing.T) {
	t.Parallel()
	p := needsPoll(t, "0")
	old := container{Status: "exited", Labels: []string{"nommie.automatic-deploy=v2027.2.1"}}
	p.eng.addContainer(plContainer, old)
	p.eng.addConfig(plRecord, plOld)
	res := p.look("releases")
	p.wantStarted(t, res, "v2027.3.1")

	runs := p.checkRuns()
	if len(runs) != 1 || !strings.HasSuffix(runs[0], " "+p.deployer("v2027.3.1")+" check "+plEnv) {
		t.Fatalf("checks %v; want one, by the deployer of v2027.3.1", runs)
	}
	calls := p.eng.calls("")
	at := slices.Index(calls, runs[0])
	for _, later := range []string{"create ", "config rm " + plRecord, "config create " + plRecord, "rm " + plContainer} {
		if i := lastCall(calls, later); i >= 0 && i < at {
			t.Errorf("%q at %d, before the check at %d", later, i, at)
		}
	}
}

// Criterion 10.
func TestNeedsPollDeploysAVersionWithNoCheck(t *testing.T) {
	t.Parallel()
	p := needsPoll(t, "2")
	res := p.look("releases")
	p.wantStarted(t, res, "v2027.3.1")
	if !slices.ContainsFunc(strings.Split(res.stderr, "\n"), func(l string) bool {
		return strings.Contains(l, "v2027.3.1") && strings.Contains(l, "no check")
	}) {
		t.Errorf("log %q does not say that v2027.3.1 has no check", res.stderr)
	}
}

// Criteria 11 and 16.
func TestNeedsPollHoldsForWhatIsMissing(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		record string
		out    []string
	}{
		"a record, two faults": {plOld, needsOut},
		"no record, one fault": {"", []string{"no values are stored"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := needsPoll(t, "3 3")
			p.eng.set("DOCKER_CHECK_OUT", strings.Join(c.out, "\n"))
			if c.record != "" {
				p.eng.addConfig(plRecord, c.record)
			}
			old := container{Status: "exited", Exit: 0, Labels: []string{"nommie.automatic-deploy=v2027.2.1"}, Args: "as before"}
			p.eng.addContainer(plContainer, old)

			res := p.look("releases")
			if res.code != 0 {
				t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
			}
			p.wantHeldFor(t, "v2027.3.1 needs: "+strings.Join(c.out, "; "))
			p.wantNothingDeployed(t, c.record)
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

			for _, want := range append([]string{"held", "v2027.3.1"}, c.out...) {
				if !strings.Contains(res.stderr, want) {
					t.Errorf("log %q does not hold %q", res.stderr, want)
				}
			}
			for _, command := range []string{"resume", "deploy/scripts", "docker secret", "values staging"} {
				if strings.Contains(res.stderr, command) {
					t.Errorf("log %q gives %q; want no command or instructions", res.stderr, command)
				}
			}
		})
	}
}

// Criterion 12: a value stored between the two checks, or a second check with
// no check to make, changes nothing; the next look deploys.
func TestNeedsPollSecondCheckPasses(t *testing.T) {
	t.Parallel()
	for name, exits := range map[string]string{"stored meanwhile": "3 0", "no check": "3 2 0"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := needsPoll(t, exits)
			p.eng.addConfig(plRecord, plOld)
			res := p.look("releases")
			if res.code != 0 || res.stderr == "" {
				t.Errorf("exit %d, stderr %q; want 0 and why nothing changed", res.code, res.stderr)
			}
			p.wantUnheld(t, plOld)
			p.wantLockGone(t)
			p.wantStarted0(t, p.look("releases"))
		})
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

// Criterion 12: a person holds the environment before the lock is taken.
func TestNeedsPollHeldByAPersonMeanwhile(t *testing.T) {
	t.Parallel()
	p := needsPoll(t, "3")
	p.eng.addConfig(plRecord, plOld)
	res := p.lookWhileTakingTheLock(t, func() { p.backend("run0", "manual", 2) })
	if res.code != 0 || res.stderr == "" {
		t.Errorf("exit %d, stderr %q; want 0 and why nothing changed", res.code, res.stderr)
	}
	if updates := p.eng.calls("service update"); len(updates) != 0 {
		t.Errorf("service updates %v; want none", updates)
	}
	if got := p.eng.labels(plBackend); !slices.Equal(got, []string{"nommie.started-by=manual"}) {
		t.Errorf("labels %v; want the person's hold as it was", got)
	}
	p.wantNothingDeployed(t, plOld)
	p.wantLockGone(t)

	// It says which of the two it was: not what it says when the value was
	// stored meanwhile.
	other := needsPoll(t, "3 0")
	stored := other.look("releases")
	without := func(log string) string {
		var out []string
		for _, line := range strings.Split(log, "\n") {
			_, rest, _ := strings.Cut(line, " ")
			out = append(out, rest)
		}
		return strings.Join(out, "\n")
	}
	if without(res.stderr) == without(stored.stderr) {
		t.Errorf("both reasons are logged as %q; want them told apart", res.stderr)
	}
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

// Criterion 14: the backend's last update.
func TestNeedsPollHoldsOnlyASettledBackend(t *testing.T) {
	t.Parallel()
	for state, settled := range map[string]bool{
		"completed": true, "rollback_completed": true,
		"updating": false, "paused": false, "rollback_started": false, "rollback_paused": false,
	} {
		t.Run(state, func(t *testing.T) {
			t.Parallel()
			p := needsPoll(t, "3")
			p.eng.setUpdates(plBackend, state)
			res := p.look("releases")
			if res.code != 0 {
				t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
			}
			p.wantLockGone(t)
			if settled {
				p.wantHeldFor(t, needsHeldFor)
				return
			}
			p.wantUnheld(t, "")
			if !strings.Contains(res.stderr, state) {
				t.Errorf("log %q does not say why: the update is %s", res.stderr, state)
			}
		})
	}
}

// Criterion 15: no lower version is tried.
func TestNeedsPollHoldsWithoutTryingALowerVersion(t *testing.T) {
	t.Parallel()
	p := needsPoll(t, "3 3 0")
	res := p.look("candidates")
	if res.code != 0 {
		t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
	}
	p.wantHeldFor(t, "v2027.3.2-rc.1 needs: "+needsReason)
	p.wantNothingDeployed(t, "")
	for _, run := range p.checkRuns() {
		if !strings.Contains(run, " "+p.deployer("v2027.3.2-rc.1")+" ") {
			t.Errorf("check %q; want the newest version's alone", run)
		}
	}
}

// Criterion 15: a version the schema refuses is passed over, and the one then
// chosen is checked and held for.
func TestNeedsPollPassesOverForTheSchemaAsBefore(t *testing.T) {
	t.Parallel()
	p := psChain(t)
	p.eng.set("DOCKER_CHECK_EXITS", "3")
	p.eng.set("DOCKER_CHECK_OUT", needsOut[0])
	res := p.look("releases")
	if res.code != 0 {
		t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
	}
	p.wantHeldFor(t, "v2027.2.1 needs: "+needsOut[0])
	p.wantNothingDeployed(t, "")
	runs := p.checkRuns()
	if len(runs) == 0 {
		t.Fatal("no check ran")
	}
	for _, run := range runs {
		if !strings.Contains(run, " "+p.deployer("v2027.2.1")+" ") {
			t.Errorf("check %q; want the chosen version's alone", run)
		}
	}
}

// Criteria 13 and 12: any other answer starts, records and holds nothing, says
// why, and the next look asks again.
func TestNeedsPollOtherAnswers(t *testing.T) {
	t.Parallel()
	const why = "the-stand-in-could-not-ask"
	for name, exits := range map[string]string{
		"first exits 1": "1", "first exits 125": "125", "first exits 127": "127", "first exits 139": "139",
		"second exits 1": "3 1", "second exits 125": "3 125",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := needsPoll(t, exits)
			p.eng.set("DOCKER_CHECK_ERR", why)
			p.eng.addConfig(plRecord, plOld)
			res := p.look("releases")
			if res.code != 0 || !strings.Contains(res.stderr, why) {
				t.Errorf("exit %d, stderr %q; want 0 and the reason %q", res.code, res.stderr, why)
			}
			p.wantUnheld(t, plOld)
			p.wantLockGone(t)
			if !strings.Contains(exits, " ") {
				p.wantForbiddenNever(t)
			}
			before := len(p.checkRuns())
			p.look("releases")
			if len(p.checkRuns()) == before {
				t.Error("the next look did not ask again")
			}
		})
	}
}

// Criterion 13 and 12: a check that does not end within CHECK_TIMEOUT.
func TestNeedsPollGivesUpOnACheck(t *testing.T) {
	t.Parallel()
	for name, block := range map[string]string{"first": "1", "second": "2"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := needsPoll(t, "3")
			p.eng.set("DOCKER_CHECK_BLOCK", block)
			p.eng.addConfig(plRecord, plOld)
			begin := time.Now()
			res := p.look("releases", "CHECK_TIMEOUT=1")
			if took := time.Since(begin); took > 25*time.Second {
				t.Errorf("the look took %v with CHECK_TIMEOUT=1", took)
			}
			if res.code != 0 || res.stderr == "" {
				t.Errorf("exit %d, stderr %q; want 0 and why", res.code, res.stderr)
			}
			p.wantUnheld(t, plOld)
			p.wantLockGone(t)
		})
	}
}

// Criterion 13.
func TestNeedsPollRefusesABadCheckTimeout(t *testing.T) {
	t.Parallel()
	for _, bad := range []string{"0", "-1", "x", "1.5", "1s", " 5"} {
		t.Run(bad, func(t *testing.T) {
			t.Parallel()
			p := needsPoll(t, "0")
			res := p.look("releases", "CHECK_TIMEOUT="+bad)
			if res.code != 2 {
				t.Errorf("exit %d, stderr %q; want 2", res.code, res.stderr)
			}
			p.wantUnheld(t, "")
		})
	}
}

// Criteria 12 and 13: the loop looks again at the next interval.
func TestNeedsPollLoopLooksAgain(t *testing.T) {
	t.Parallel()
	for name, exits := range map[string]string{"after a failed check": "1 0", "after a value was stored": "3 0 0"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := needsPoll(t, exits)
			b := p.startPoll(t, "ACCEPTS=releases", "POLL_INTERVAL=1")
			if !waitFor(20*time.Second, func() bool { return len(p.eng.calls("start ")) >= 1 }) {
				t.Fatalf("no deploy followed; log %q", b.log())
			}
			if updates := p.eng.calls("service update"); len(updates) != 0 {
				t.Errorf("service updates %v; want none", updates)
			}
		})
	}
}

// Criterion 17.
func TestNeedsPollAHeldEnvironmentIsNotAsked(t *testing.T) {
	t.Parallel()
	p := needsPoll(t, "3")
	b := p.startPoll(t, "ACCEPTS=releases", "POLL_INTERVAL=1")
	if !waitFor(20*time.Second, func() bool { return len(p.eng.calls("service update")) >= 1 }) {
		t.Fatalf("never held; log %q", b.log())
	}
	asked := p.reg.asked()
	looks := p.backendListings()
	if !waitFor(20*time.Second, func() bool { return p.backendListings() >= looks+3 }) {
		t.Fatalf("the poller stopped looking; log %q", b.log())
	}
	if n := len(p.checkRuns()); n != 2 {
		t.Errorf("%d checks; want the two of the hold alone", n)
	}
	if n := p.reg.asked(); n != asked {
		t.Errorf("the registry was asked %d times more", n-asked)
	}
	if !strings.Contains(b.log(), "held: "+needsHeldFor+"\n") {
		t.Errorf("log %q does not say held: %s", b.log(), needsHeldFor)
	}
}

// Criterion 17: what the log of a held environment says.
func TestNeedsPollLogsWhyItIsHeld(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		labels []string
		want   string
	}{
		"with the label": {[]string{"nommie.started-by=manual", needsHeldLabel + "=" + needsHeldFor}, "held: " + needsHeldFor},
		"without":        {[]string{"nommie.started-by=manual"}, needsTodayHeld},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := needsPoll(t, "3")
			p.labelledBackend(c.labels...)
			res := p.look("releases")
			if res.code != 0 || !strings.HasSuffix(res.stderr, " poll: "+c.want+"\n") {
				t.Errorf("exit %d, stderr %q; want 0 and %q", res.code, res.stderr, c.want)
			}
			if runs := p.checkRuns(); len(runs) != 0 {
				t.Errorf("checks %v; want none", runs)
			}
			if n := p.reg.asked(); n != 0 {
				t.Errorf("the registry was asked %d times", n)
			}
		})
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
