package deployscripts_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The place of local staging's run lock (scripts/staging-run-lock), which
// take_run_lock works out. Every test here gives a HOME of its own, or none:
// none touches the user's home.

const noRunLockPlace = "the run lock of local staging has no place: neither HOME nor STAGING_RUN_LOCK is set"

func defaultRunLock(home string) string {
	return filepath.Join(home, ".local", "state", "nommie", "local-staging-run.lock")
}

// envWithout is the stage's environment less the variables named.
func (st *stage) envWithout(names []string, extra ...string) []string {
	env := slices.DeleteFunc(st.env(), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return slices.Contains(names, name)
	})
	return append(env, extra...)
}

// lockStage is a stage holding the real scripts/staging-run-lock.
func lockStage(t *testing.T) *stage {
	t.Helper()
	st := newStage(t)
	installFromScripts(t, st.root, "staging-run-lock")
	return st
}

// sourced runs a shell in the stage that sources the run lock's script and
// then runs command.
func (st *stage) sourced(env []string, command string) result {
	return run(st.root, env, "", "bash", "-c", "set -euo pipefail; . scripts/staging-run-lock; "+command)
}

// wantTaken takes the lock and checks that it is the file at path, which
// STAGING_RUN_LOCK then names.
func (st *stage) wantTaken(t *testing.T, env []string, path string) {
	t.Helper()
	res := st.sourced(env, `umask 0; take_run_lock "a test"; printf %s "$STAGING_RUN_LOCK"`)
	if res.code != 0 || res.stdout != path {
		t.Fatalf("take_run_lock: exit %d, STAGING_RUN_LOCK %q, stderr %q; want 0 and %q", res.code, res.stdout, res.stderr, path)
	}
	if got := readText(t, path); !strings.Contains(got, " a test in "+st.root+", process ") {
		t.Errorf("the lock file %s holds %q; want the holder's record", path, got)
	}
}

func wantMode(t *testing.T, dir string, want os.FileMode) {
	t.Helper()
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != want {
		t.Errorf("%s has mode %o; want %o", dir, got, want)
	}
}

// entriesUnder lists everything under dir.
func entriesUnder(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(dir, func(path string, _ os.DirEntry, err error) error {
		out = append(out, path)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestRunLockDefaultIsUnderHome(t *testing.T) {
	t.Parallel()
	st := lockStage(t)
	env := st.envWithout([]string{"STAGING_RUN_LOCK"})
	want := defaultRunLock(st.home)
	st.wantTaken(t, env, want)
	wantMode(t, filepath.Dir(want), 0o700)
}

func TestRunLockDefaultDoesNotFollowTheXDGFolders(t *testing.T) {
	t.Parallel()
	st := lockStage(t)
	state, runtime := t.TempDir(), t.TempDir()
	env := st.envWithout([]string{"STAGING_RUN_LOCK"}, "XDG_STATE_HOME="+state, "XDG_RUNTIME_DIR="+runtime)
	st.wantTaken(t, env, defaultRunLock(st.home))
	for _, dir := range []string{state, runtime} {
		if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
			t.Errorf("%s holds %v (%v); want nothing", dir, entries, err)
		}
	}
}

func TestRunLockLeavesAnExistingFoldersMode(t *testing.T) {
	t.Parallel()
	for _, mode := range []os.FileMode{0o755, 0o750, 0o700} {
		t.Run(mode.String(), func(t *testing.T) {
			t.Parallel()
			st := lockStage(t)
			env := st.envWithout([]string{"STAGING_RUN_LOCK"})
			want := defaultRunLock(st.home)
			dir := filepath.Dir(want)
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(dir, mode); err != nil {
				t.Fatal(err)
			}
			st.wantTaken(t, env, want)
			wantMode(t, dir, mode)
		})
	}
}

func TestRunLockGivenOverridesTheDefaultAndGetsItsFolder(t *testing.T) {
	t.Parallel()
	for name, without := range map[string][]string{"with HOME": nil, "without HOME": {"HOME"}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st := lockStage(t)
			path := filepath.Join(st.tmp, "made", "for", "it", "run.lock")
			env := st.envWithout(append([]string{"STAGING_RUN_LOCK"}, without...), "STAGING_RUN_LOCK="+path)
			st.wantTaken(t, env, path)
			wantMode(t, filepath.Dir(path), 0o700)
			if _, err := os.Stat(filepath.Join(st.home, ".local")); !os.IsNotExist(err) {
				t.Errorf("something was made under HOME: %v", err)
			}
		})
	}
}

// Sourcing the script resolves no place and makes nothing, with a home or
// without one.
func TestSourcingTheRunLockChangesNothing(t *testing.T) {
	t.Parallel()
	for name, without := range map[string][]string{
		"with HOME":    {"STAGING_RUN_LOCK"},
		"without HOME": {"STAGING_RUN_LOCK", "HOME"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st := lockStage(t)
			before := entriesUnder(t, st.root)
			res := st.sourced(st.envWithout(without), `echo "${STAGING_RUN_LOCK-unset}"`)
			if res.code != 0 || res.stdout != "unset\n" || res.stderr != "" {
				t.Errorf("exit %d, stdout %q, stderr %q; want 0 and the variable left unset", res.code, res.stdout, res.stderr)
			}
			if after := entriesUnder(t, st.root); !slices.Equal(after, before) {
				t.Errorf("the stage holds %v; want it as before, %v", after, before)
			}
		})
	}
}

func TestTakingTheRunLockWithNoPlaceFails(t *testing.T) {
	t.Parallel()
	st := lockStage(t)
	env := st.envWithout([]string{"STAGING_RUN_LOCK", "HOME"})
	before := entriesUnder(t, st.root)
	res := st.sourced(env, `code=0; take_run_lock "a test" || code=$?; echo "returned $code"`)
	if res.code != 0 || res.stdout != "returned 1\n" {
		t.Errorf("exit %d, stdout %q; want take_run_lock to return 1", res.code, res.stdout)
	}
	if res.stderr != noRunLockPlace+"\n" {
		t.Errorf("stderr %q; want %q", res.stderr, noRunLockPlace)
	}
	if after := entriesUnder(t, st.root); !slices.Equal(after, before) {
		t.Errorf("the stage holds %v; want it as before, %v", after, before)
	}
}

func TestStagingWithNoHomeAndTheCallerHoldingNeedsNoPlace(t *testing.T) {
	t.Parallel()
	st := downStage(t)
	installFromScripts(t, st.root, "staging")
	st.eng.set("DOCKER_HAVE", "nommie-deployer:built")
	for _, name := range threeStacks("local") {
		st.eng.addStack(name)
	}
	env := st.envWithout([]string{"STAGING_RUN_LOCK", "HOME"}, "STAGING_RUN_LOCK_HELD=1")
	res := run(st.root, env, "", st.stagingScript(), "down")
	if res.code != 0 {
		t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
	}
	if got := st.removedStacks(); len(got) != 3 {
		t.Errorf("stacks removed %v; want all three", got)
	}
}

func TestStagingWithNoHomeAndNoPlaceIsRefused(t *testing.T) {
	t.Parallel()
	for _, command := range []string{"up", "down", "reset"} {
		t.Run(command, func(t *testing.T) {
			t.Parallel()
			st := newStage(t)
			installFromScripts(t, st.root, "staging")
			installFromScripts(t, st.root, "staging-run-lock")
			env := st.envWithout([]string{"STAGING_RUN_LOCK", "HOME"})
			res := run(st.root, env, "", st.stagingScript(), command)
			if res.code != 1 || !strings.Contains(res.stderr, noRunLockPlace) {
				t.Errorf("exit %d, stderr %q; want 1 and %q", res.code, res.stderr, noRunLockPlace)
			}
			if calls := st.eng.calls(""); len(calls) != 0 {
				t.Errorf("docker was called: %v", calls)
			}
		})
	}
}

// Every checkout of a user shares the lock: a command from one is refused
// while the lock at the default place is held, whatever its XDG folders are.
func TestStagingSharesTheDefaultRunLockBetweenCheckouts(t *testing.T) {
	t.Parallel()
	st := newStage(t)
	installFromScripts(t, st.root, "staging")
	installFromScripts(t, st.root, "staging-run-lock")
	path := defaultRunLock(st.home)
	env := st.envWithout([]string{"STAGING_RUN_LOCK"}, "XDG_STATE_HOME="+t.TempDir(), "XDG_RUNTIME_DIR="+t.TempDir())
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	holdLock(t, path, heldRecord)
	res := run(st.root, env, "", st.stagingScript(), "down")
	if res.code != 1 || !strings.Contains(res.stderr, heldRecord) {
		t.Errorf("exit %d, stderr %q; want 1 and the holder's record", res.code, res.stderr)
	}
	if calls := st.eng.calls(""); len(calls) != 0 {
		t.Errorf("docker was called: %v", calls)
	}
}
