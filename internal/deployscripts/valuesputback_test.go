package deployscripts_test

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A config cannot be changed in place, so storing removes the old one first: a
// creation that fails then must not leave the environment with no values.
func TestValuesSetPutsTheOldValuesBackWhenStoringFails(t *testing.T) {
	t.Parallel()
	const env = "staging"
	st := newStage(t)
	// No final newline, and bytes a shell or a rewrite would not keep.
	before := withLine(st.example(), "SITE_CLIENT_ID", "SITE_CLIENT_ID= $HOME \\n `x` ") + "\n\n# é"
	st.eng.addConfig(valuesConfig(env), before)
	st.eng.set("DOCKER_CONFIG_CREATE_FAIL_ONCE", valuesConfig(env))

	res := st.run(st.example(), "values", env, "set")
	if res.code != 1 {
		t.Errorf("exit %d, stderr %q; want 1", res.code, res.stderr)
	}
	if got, ok := st.eng.config(valuesConfig(env)); !ok || got != before {
		t.Errorf("stored (there: %v) %q; want %q", ok, got, before)
	}
	if _, held := st.eng.config(fmt.Sprintf(lockOf, env)); held {
		t.Error("the lock was left")
	}
	// Without the failed creation and the one after it, nothing was tried.
	if made := st.eng.calls("config create " + valuesConfig(env)); len(made) != 2 {
		t.Errorf("creations %q; want the one that failed and the one that put back", made)
	}
}

// A stop signal while a change is in progress ends the command with the
// signal's code, but not before that change has run to its end, the values are
// stored and the lock is gone. The signal goes to the whole group, as a
// terminal sends it, so that it would also cut off a call the program had left
// in that group.
func TestValuesSetStoppedMidway(t *testing.T) {
	t.Parallel()
	const env = "staging"
	lock, values := fmt.Sprintf(lockOf, env), valuesConfig(env)
	// held is the call in progress when the signal arrives.
	type held struct {
		op, config string
		there      bool // whether the values are stored meanwhile
		changes    []string
		stored     bool // whether the new values end up stored
	}
	// Once the values' removal has begun, the two calls are one change.
	replaced := []string{"created " + lock, "removed " + values, "created " + values, "removed " + lock}
	removal := held{"rm", values, true, replaced, true}
	creation := held{"create", values, false, replaced, true}
	locking := held{"create", lock, true, []string{"created " + lock, "removed " + lock}, false}
	for _, c := range []struct {
		name string
		sig  syscall.Signal
		code int
		held held
	}{
		{"TERM while the old values are removed", syscall.SIGTERM, 143, removal},
		{"INT while the old values are removed", syscall.SIGINT, 130, removal},
		{"TERM while the values are created", syscall.SIGTERM, 143, creation},
		{"INT while the values are created", syscall.SIGINT, 130, creation},
		{"TERM while the lock is created", syscall.SIGTERM, 143, locking},
		{"INT while the lock is created", syscall.SIGINT, 130, locking},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			st := newStage(t)
			next := st.example()
			before := withLine(next, "SITE_CLIENT_ID", "SITE_CLIENT_ID=before")
			st.eng.addConfig(values, before)
			release := filepath.Join(t.TempDir(), "release")
			if c.held.op == "rm" {
				// The first removal is that of the old values: the lock's
				// comes after, once the file is there.
				st.eng.set("DOCKER_CONFIG_RM_WAIT", release)
			} else {
				st.eng.set("DOCKER_CONFIG_CREATE_WAIT", release)
				st.eng.set("DOCKER_CONFIG_CREATE_WAIT_FOR", c.held.config)
			}

			b := st.startWithInput(t, next, "values", env, "set")
			waiting := filepath.Join(st.eng.state, "config-"+c.held.op+"-waiting")
			b.waitUntil(t, "the call", func() bool { _, err := os.Stat(waiting); return err == nil })
			if _, there := st.eng.config(values); there != c.held.there {
				t.Fatalf("values there: %v while %s of %s is in progress", there, c.held.op, c.held.config)
			}
			if err := syscall.Kill(-b.cmd.Process.Pid, c.sig); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(release, nil, 0o644); err != nil {
				t.Fatal(err)
			}

			if code := b.wait(t); code != c.code {
				t.Errorf("exit %d; want %d\n%s", code, c.code, b.out)
			}
			want := before
			if c.held.stored {
				want = next
			}
			if got, ok := st.eng.config(values); !ok || got != want {
				t.Errorf("stored (there: %v) %q; want %q\n%s", ok, got, want, b.out)
			}
			if _, left := st.eng.config(lock); left {
				t.Errorf("the lock was left\n%s", b.out)
			}
			done, err := os.ReadFile(filepath.Join(st.eng.state, "config-changes"))
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Split(strings.TrimSuffix(string(done), "\n"), "\n"); !slices.Equal(got, c.held.changes) {
				t.Errorf("changes that ran to their end %q; want %q\n%s", got, c.held.changes, b.out)
			}
		})
	}
}

// startWithInput starts the program as startCommand does, with standard input.
func (st *stage) startWithInput(t *testing.T, stdin string, args ...string) *blockedRun {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	t.Cleanup(cancel)
	b := &blockedRun{ended: make(chan error, 1), out: new(bytes.Buffer), ctx: ctx}
	cmd, err := start(func() *exec.Cmd {
		cmd := exec.CommandContext(ctx, filepath.Join(st.deploy, "deployer"), args...)
		cmd.Dir, cmd.Env, cmd.Stdin = st.deploy, st.env(), strings.NewReader(stdin)
		cmd.Stdout, cmd.Stderr = b.out, b.out
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		cmd.WaitDelay = 2 * time.Second
		return cmd
	})
	if err != nil {
		t.Fatal(err)
	}
	b.cmd = cmd
	go func() { b.ended <- cmd.Wait() }()
	// Ended before the stage's folders are removed, whatever the test did.
	t.Cleanup(func() {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		b.ended <- <-b.ended
	})
	return b
}
