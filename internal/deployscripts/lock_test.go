package deployscripts_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// wantBusy checks a refusal because the environment is locked: exit 1 and a
// message that says so, since when, and how to clear the lock.
func wantBusy(t *testing.T, res result, environment string) {
	t.Helper()
	if res.code != 1 {
		t.Errorf("exit %d, stderr %q; want 1", res.code, res.stderr)
	}
	for _, want := range []string{
		"busy",
		"unlock " + environment,
		time.Now().UTC().Format("2006"),
	} {
		if !strings.Contains(res.stderr, want) {
			t.Errorf("stderr %q does not mention %q", res.stderr, want)
		}
	}
}

func lockName(environment string) string { return fmt.Sprintf(lockOf, environment) }

// hold takes the lock of an environment with the real script and returns its
// id.
func (st *stage) hold(environment, what string) string {
	st.tb.Helper()
	res := st.run("", "lock", "take", environment, what)
	if res.code != 0 {
		st.tb.Fatalf("taking the lock: exit %d, stderr %q", res.code, res.stderr)
	}
	return strings.TrimSpace(res.stdout)
}

func (st *stage) wantLockHeld(t *testing.T, environment, id string) {
	t.Helper()
	if _, held := st.eng.config(lockName(environment)); !held {
		t.Errorf("the lock of %s is gone; want it held", environment)
		return
	}
	if got := st.eng.configID(lockName(environment)); got != id {
		t.Errorf("the lock of %s has id %s, want %s", environment, got, id)
	}
}

func (st *stage) wantNoLock(t *testing.T, environment string) {
	t.Helper()
	if _, held := st.eng.config(lockName(environment)); held {
		t.Errorf("the lock of %s is still held; want it gone", environment)
	}
}

// Criterion 22 and the plan's interface: take prints the lock's id alone, and
// release removes the lock only by that id.
func TestLockTakePrintsTheIdAndReleaseNeedsIt(t *testing.T) {
	t.Parallel()
	st := newStage(t)
	st.eng.addConfig(fmt.Sprintf(valuesOf, "check"), "SITE_HOST=x\n")
	res := st.run("", "lock", "take", "check", "a test")
	id := strings.TrimSpace(res.stdout)
	if res.code != 0 || id == "" || strings.ContainsAny(id, " \t\r\n") || strings.Count(res.stdout, "\n") > 1 {
		t.Fatalf("exit %d, stdout %q, stderr %q; want 0 and an id alone", res.code, res.stdout, res.stderr)
	}
	st.wantLockHeld(t, "check", id)

	valuesID := st.eng.configID(fmt.Sprintf(valuesOf, "check"))
	for _, other := range []string{"no-such-id", valuesID} {
		if res := st.run("", "lock", "release", "check", other); res.code != 0 {
			t.Errorf("release by %s: exit %d, stderr %q; want 0", other, res.code, res.stderr)
		}
		st.wantLockHeld(t, "check", id)
	}
	if _, kept := st.eng.config(fmt.Sprintf(valuesOf, "check")); !kept {
		t.Error("release by the id of the values removed the values")
	}

	if res := st.run("", "lock", "release", "check", id); res.code != 0 {
		t.Errorf("release: exit %d, stderr %q; want 0", res.code, res.stderr)
	}
	st.wantNoLock(t, "check")
	if res := st.run("", "lock", "release", "check", id); res.code != 0 {
		t.Errorf("release of a lock already gone: exit %d, stderr %q; want 0", res.code, res.stderr)
	}
}

// Criteria 19 and 21: a second take is refused as busy, says since when and
// how to clear, and leaves the lock it was refused by.
func TestLockSecondTakeIsBusy(t *testing.T) {
	t.Parallel()
	st := newStage(t)
	id := st.hold("check", "the first")
	res := st.run("", "lock", "take", "check", "the second")
	wantBusy(t, res, "check")
	if strings.TrimSpace(res.stdout) != "" {
		t.Errorf("a refused take printed %q on standard output; want nothing", res.stdout)
	}
	st.wantLockHeld(t, "check", id)
}

// Criterion 19: another environment is not affected.
func TestLockIsOfOneEnvironment(t *testing.T) {
	t.Parallel()
	st := newStage(t)
	checkID := st.hold("check", "one")
	otherID := st.hold("other", "two")
	if checkID == otherID {
		t.Errorf("two locks have the id %s", checkID)
	}
	st.wantLockHeld(t, "check", checkID)
	st.wantLockHeld(t, "other", otherID)
	if res := st.run("", "lock", "release", "check", otherID); res.code != 0 {
		t.Errorf("exit %d; want 0", res.code)
	}
	st.wantLockHeld(t, "other", otherID)
	st.run("", "unlock", "check")
	st.wantNoLock(t, "check")
	st.wantLockHeld(t, "other", otherID)
}

// Criterion 22: clear removes a lock left by a killed deploy, whoever took it,
// and says what it removed.
func TestLockClearRemovesTheLockAndSaysWhat(t *testing.T) {
	t.Parallel()
	st := newStage(t)
	st.hold("check", "a deploy that was killed")
	res := st.run("", "unlock", "check")
	if res.code != 0 {
		t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
	}
	if out := res.stdout + res.stderr; !strings.Contains(out, "a deploy that was killed") {
		t.Errorf("output %q does not say what was removed", out)
	}
	st.wantNoLock(t, "check")
	// The lock can be taken again.
	st.hold("check", "the next")
}

// Criterion 22: with no lock, clear says so and exits 0, and leaves other
// configs whose names only begin like the lock's.
func TestLockClearWithNoLock(t *testing.T) {
	t.Parallel()
	st := newStage(t)
	longer := lockName("check") + "-old"
	st.eng.addConfig(longer, "x")
	res := st.run("", "unlock", "check")
	if res.code != 0 {
		t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
	}
	if strings.TrimSpace(res.stdout+res.stderr) == "" {
		t.Error("clear with no lock said nothing")
	}
	if _, kept := st.eng.config(longer); !kept {
		t.Errorf("clear removed %s, which is not the lock", longer)
	}
}

// Criterion 24: a lock that cannot be taken for another reason is reported
// with Docker's own message and not as busy.
func TestLockNoSwarmIsNotBusy(t *testing.T) {
	t.Parallel()
	st := newStage(t)
	st.eng.set("DOCKER_NO_SWARM", "1")
	res := st.run("", "lock", "take", "check", "a test")
	if res.code != 1 {
		t.Errorf("exit %d; want 1", res.code)
	}
	if !strings.Contains(res.stderr, "not a swarm manager") {
		t.Errorf("stderr %q does not hold Docker's message", res.stderr)
	}
	if strings.Contains(res.stderr, "busy") {
		t.Errorf("stderr %q calls a missing swarm busy", res.stderr)
	}
}

// With a swarm and no lock there, a creation that fails is not another's lock.
func TestLockThatCannotBeCreatedIsNotBusy(t *testing.T) {
	t.Parallel()
	st := newStage(t)
	st.eng.set("DOCKER_CONFIG_CREATE_FAIL_ONCE", lockName("check"))
	res := st.run("", "lock", "take", "check", "a test")
	if res.code != 1 || res.stdout != "" {
		t.Errorf("exit %d, stdout %q; want 1 and nothing", res.code, res.stdout)
	}
	if !strings.Contains(res.stderr, "creating the config "+lockName("check")+" fails once") {
		t.Errorf("stderr %q does not hold Docker's message", res.stderr)
	}
	if strings.Contains(res.stderr, "busy") {
		t.Errorf("stderr %q calls the failure busy", res.stderr)
	}
}

// Criterion 23: resume and values set are
// refused as busy while the lock is held, and leave it.
func TestResumeAndValuesSetAreRefusedWhileLocked(t *testing.T) {
	t.Parallel()
	st := newStage(t)
	st.eng.addService("nommie-check_backend")
	st.eng.addConfig(fmt.Sprintf(valuesOf, "check"), st.example())
	id := st.hold("check", "a deploy")
	before, _ := st.eng.config(fmt.Sprintf(valuesOf, "check"))

	wantBusy(t, st.run("", "resume", "check"), "check")
	st.wantLockHeld(t, "check", id)
	if updates := st.eng.calls("service update"); len(updates) != 0 {
		t.Errorf("a refused resume ran %v", updates)
	}

	changed := strings.ReplaceAll(st.example(), "SITE_ACCEPTS=releases", "SITE_ACCEPTS=candidates")
	wantBusy(t, st.run(changed, "values", "check", "set"), "check")
	st.wantLockHeld(t, "check", id)
	if after, _ := st.eng.config(fmt.Sprintf(valuesOf, "check")); after != before {
		t.Errorf("a refused set changed the stored values to %q", after)
	}
}

// Criterion 23: scripts/staging down and reset are refused in the same way.
func TestStagingDownAndResetAreRefusedWhileLocked(t *testing.T) {
	t.Parallel()
	st := newStage(t)
	installFromScripts(t, st.root, "staging")
	st.eng.set("DOCKER_NETWORK_UP", "")
	id := st.hold("local", "a deploy")
	for _, command := range []string{"down", "reset"} {
		t.Run(command, func(t *testing.T) {
			res := st.runScripts(nil, "staging", command)
			wantBusy(t, res, "local")
			st.wantLockHeld(t, "local", id)
			for _, verb := range []string{"stack", "volume", "secret", "network"} {
				if calls := st.eng.calls(verb); len(calls) != 0 {
					t.Errorf("a refused %s ran %v", command, calls)
				}
			}
		})
	}
}

// Criterion 23: when the lock is free they run, and it is gone again at the end.
func TestStagingDownAndResetTakeAndReleaseTheLock(t *testing.T) {
	t.Parallel()
	st := newStage(t)
	installFromScripts(t, st.root, "staging")
	st.eng.set("DOCKER_HAVE", "nommie-deployer:built")
	st.eng.set("DOCKER_NETWORK_UP", "")
	for _, command := range []string{"down", "reset"} {
		if res := st.runScripts(nil, "staging", command); res.code != 0 {
			t.Fatalf("%s: exit %d, stderr %q; want 0", command, res.code, res.stderr)
		}
		st.wantNoLock(t, "local")
	}
	if slices.Contains(st.eng.configNames(), lockName("local")) {
		t.Error("the lock is left")
	}
}
