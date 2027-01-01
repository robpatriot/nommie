package deployscripts_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The place of local staging's run lock (scripts/staging-run-lock), which
// take_run_lock works out. The test gives a HOME of its own, so it does not
// touch the user's.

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
