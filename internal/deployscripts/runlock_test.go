package deployscripts_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The run lock of local staging (scripts/staging-run-lock): a flock on the file
// STAGING_RUN_LOCK, held by one end-to-end run or one scripts/staging command
// for as long as it uses staging. These tests hold it themselves with
// syscall.Flock, and use a lock file under each stage, never the machine's.

// heldRecord is the record of a holder that is not the command under test.
const heldRecord = "2020-01-01T00:00:00Z scripts/test e2e in /elsewhere/checkout, process 4242"

// standInGo and standInPnpm stand for go and pnpm. With HOLD_FILE set they
// say they have started, by creating HOLD_FILE.started, and wait until
// HOLD_FILE exists. TOOL_EXIT makes them fail.
const standInTool = `#!/usr/bin/env bash
echo "$(basename "$0") $*" >> "$TOOL_LOG"
if [ -n "${HOLD_FILE:-}" ]; then
  touch "$HOLD_FILE.started"
  for ((i = 0; i < 600; i++)); do [ -e "$HOLD_FILE" ] && break; sleep 0.05; done
fi
if [ "${TOOL_EXIT:-0}" != 0 ]; then
  echo "FAIL example.invalid/pkg"
  exit "$TOOL_EXIT"
fi
printf 'ok  \texample.invalid/pkg\t0.001s\n'
`

// standInStaging stands for scripts/staging, called by scripts/test. It
// records its command, whether it was told its caller holds the run lock, and
// whether the run lock was held when it ran (by a process other than itself:
// it asks through a fresh open of the file).
const standInStaging = `#!/usr/bin/env bash
if flock -n "$STAGING_RUN_LOCK" true; then state=free; else state=busy; fi
echo "$1 held=${STAGING_RUN_LOCK_HELD:-} lock=$state" >> "$STAGING_LOG"
exit "${STAGING_EXIT:-0}"
`

// blockingDocker stands for docker with `docker info` that never answers, so
// that scripts/staging up waits at its first call.
const blockingDocker = `#!/usr/bin/env bash
echo "$*" >> "$DOCKER_LOG"
if [ "${1:-}" = info ]; then
  touch "$UP_STARTED"
  for ((i = 0; i < 600; i++)); do sleep 0.05; done
fi
exit 0
`

// runStage is a stage that holds the real scripts/test and
// scripts/staging-run-lock, a stand-in scripts/staging, and stand-ins for go
// and pnpm.
func runStage(t *testing.T) *stage {
	t.Helper()
	st := newStage(t)
	installTestScript(t, st)
	installFromScripts(t, st.root, "staging-run-lock")
	st.write("scripts/staging", standInStaging, 0o755)
	for _, tool := range []string{"go", "pnpm"} {
		if err := os.WriteFile(filepath.Join(st.eng.bin, tool), []byte(standInTool), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	st.eng.set("TOOL_LOG", st.toolLog())
	st.eng.set("STAGING_LOG", st.stagingLog())
	return st
}

// installTestScript puts the real scripts/test in the stage, with the files
// it reads at its start.
func installTestScript(t *testing.T, st *stage) {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("..", "..", "scripts", "test"))
	if err != nil {
		t.Fatal(err)
	}
	st.write("scripts/test", string(body), 0o755)
	st.write("dev/secrets/database_owner_password", "owner\n", 0o644)
	st.write("dev/secrets/database_password", "app\n", 0o644)
}

func (st *stage) toolLog() string    { return filepath.Join(st.tmp, "tools.log") }
func (st *stage) stagingLog() string { return filepath.Join(st.tmp, "staging.log") }
func (st *stage) testScript() string { return filepath.Join(st.root, "scripts", "test") }
func (st *stage) stagingScript() string {
	return filepath.Join(st.root, "scripts", "staging")
}

// holdTools makes the stand-in go and pnpm wait until the returned file
// exists; the file with ".started" added exists once one has started.
func (st *stage) holdTools() string {
	hold := filepath.Join(st.tmp, "hold")
	st.eng.set("HOLD_FILE", hold)
	return hold
}

// stagingCalls lists what the stand-in scripts/staging recorded.
func (st *stage) stagingCalls() []string {
	body, err := os.ReadFile(st.stagingLog())
	if err != nil {
		return nil
	}
	return strings.Split(strings.TrimSpace(string(body)), "\n")
}

// holdLock takes the run lock at path as another process would, with a
// record in the file, until the test ends.
func holdLock(t *testing.T, path, record string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatalf("taking the lock: %v", err)
	}
	if _, err := f.WriteString(record + "\n"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
}

// lockFree says whether the lock at path could be taken now. It never
// creates or changes the file.
func lockFree(t *testing.T, path string) bool {
	t.Helper()
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return true
	}
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return false
		}
		t.Fatal(err)
	}
	return true
}

// wantFree waits, briefly, for the lock to be free: the last process of a
// run may still be ending.
func wantFree(t *testing.T, path string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !lockFree(t, path) {
		if time.Now().After(deadline) {
			t.Fatal("the run lock is still held after the run and its processes ended")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func readText(t *testing.T, path string) string {
	t.Helper()
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func fileExists(path string) func() bool {
	return func() bool { _, err := os.Stat(path); return err == nil }
}

// wantRecord checks the holder's record: one line,
// "<time> <what> in <folder>, process <pid>", the time in UTC as
// date -u +%Y-%m-%dT%H:%M:%SZ prints it, between from and to.
func wantRecord(t *testing.T, got, what, folder string, pid int, from, to time.Time) {
	t.Helper()
	line := strings.TrimSuffix(got, "\n")
	if line == "" || strings.Contains(line, "\n") {
		t.Fatalf("the record is %q; want one line", got)
	}
	const layout = "2006-01-02T15:04:05Z"
	if len(line) < len(layout) {
		t.Fatalf("the record %q is too short for a time", got)
	}
	stamp, rest := line[:len(layout)], line[len(layout):]
	ts, err := time.Parse(layout, stamp)
	if err != nil {
		t.Fatalf("the record %q does not begin with a UTC time: %v", got, err)
	}
	if ts.Before(from.UTC().Truncate(time.Second)) || ts.After(to.UTC()) {
		t.Errorf("the record's time %s is outside %s to %s", stamp, from.UTC(), to.UTC())
	}
	if want := fmt.Sprintf(" %s in %s, process %d", what, folder, pid); rest != want {
		t.Errorf("the record after its time is %q; want %q", rest, want)
	}
}

// runBounded runs a script and fails the test if it has not ended within 5
// seconds.
func (st *stage) runBounded(t *testing.T, path string, extra []string, args ...string) result {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var out, errOut bytes.Buffer
	cmd, err := start(func() *exec.Cmd {
		c := exec.CommandContext(ctx, path, args...)
		c.Dir = st.root
		c.Env = st.env(extra...)
		c.Stdout = &out
		c.Stderr = &errOut
		c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		c.Cancel = func() error { return syscall.Kill(-c.Process.Pid, syscall.SIGKILL) }
		c.WaitDelay = time.Second
		return c
	})
	if err != nil {
		t.Fatal(err)
	}
	err = cmd.Wait()
	if ctx.Err() != nil {
		t.Fatalf("%s %v did not end within 5 seconds\nstdout: %s\nstderr: %s", filepath.Base(path), args, out.String(), errOut.String())
	}
	res := result{stdout: out.String(), stderr: errOut.String()}
	var exit *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &exit):
		res.code = exit.ExitCode()
	default:
		t.Fatal(err)
	}
	return res
}

// outside is a second stage holding the real scripts/staging, with the run
// lock of st: a command from another checkout.
func (st *stage) outside(t *testing.T) *stage {
	t.Helper()
	other := newStage(t)
	installFromScripts(t, other.root, "staging")
	return other
}

func (st *stage) outsideStaging(t *testing.T, other *stage, command string) result {
	t.Helper()
	return other.runBounded(t, other.stagingScript(), []string{"STAGING_RUN_LOCK=" + st.runLock()}, command)
}

// Criterion 1: with the run lock held by another, every run that uses staging
// is refused within 5 seconds, naming the holder, calling no docker and no
// scripts/staging.
func TestRunIsRefusedWhileAnotherHoldsTheRunLock(t *testing.T) {
	t.Parallel()
	cases := []struct {
		args   []string
		failed string
		once   bool
	}{
		{[]string{"e2e"}, "FAIL: e2e/deploy e2e/browser", true},
		{[]string{"e2e", "--deploy"}, "FAIL: e2e/deploy", false},
		{[]string{"e2e", "--browser"}, "FAIL: e2e/browser", false},
		{[]string{"e2e", "--release"}, "FAIL: e2e/release", false},
		{[]string{"e2e", "--monitoring"}, "FAIL: e2e/monitoring", false},
	}
	for _, c := range cases {
		t.Run(strings.Join(c.args, " "), func(t *testing.T) {
			t.Parallel()
			st := runStage(t)
			holdLock(t, st.runLock(), heldRecord)
			res := st.runBounded(t, st.testScript(), nil, c.args...)
			if res.code != 1 {
				t.Errorf("exit %d; want 1\nstdout: %s\nstderr: %s", res.code, res.stdout, res.stderr)
			}
			all := res.stdout + res.stderr
			n := strings.Count(all, heldRecord)
			if n < 1 || (c.once && n != 1) {
				t.Errorf("the holder's record appears %d times (once only: %v) in:\n%s", n, c.once, all)
			}
			lines := strings.Split(strings.TrimSpace(res.stdout), "\n")
			if last := lines[len(lines)-1]; last != c.failed {
				t.Errorf("the last line is %q; want %q", last, c.failed)
			}
			if calls := st.eng.calls(""); len(calls) != 0 {
				t.Errorf("docker was called: %v", calls)
			}
			if calls := st.stagingCalls(); len(calls) != 0 {
				t.Errorf("scripts/staging ran: %v", calls)
			}
			if got := readText(t, st.runLock()); got != heldRecord+"\n" {
				t.Errorf("a refused run changed the record to %q", got)
			}
		})
	}
}

// Criterion 2: scripts/staging up, down and reset are refused within 5
// seconds while another holds the run lock, with the holder on standard
// error, and call no docker.
func TestStagingIsRefusedWhileAnotherHoldsTheRunLock(t *testing.T) {
	t.Parallel()
	for _, command := range []string{"up", "down", "reset"} {
		t.Run(command, func(t *testing.T) {
			t.Parallel()
			st := newStage(t)
			installFromScripts(t, st.root, "staging")
			holdLock(t, st.runLock(), heldRecord)
			res := st.runBounded(t, st.stagingScript(), nil, command)
			if res.code != 1 {
				t.Errorf("exit %d; want 1\nstderr: %s", res.code, res.stderr)
			}
			if !strings.Contains(res.stderr, heldRecord) {
				t.Errorf("standard error %q does not hold the holder's record", res.stderr)
			}
			if calls := st.eng.calls(""); len(calls) != 0 {
				t.Errorf("docker was called: %v", calls)
			}
			if got := readText(t, st.runLock()); got != heldRecord+"\n" {
				t.Errorf("a refused command changed the record to %q", got)
			}
		})
	}
}

// Criteria 3 and 7: a run takes the run lock before it resets staging and
// holds it, recorded, while its tests run; a second run and scripts/staging
// from outside are refused meanwhile; its own scripts/staging calls are told
// that it holds the lock.
func TestRunHoldsTheRunLockWhileItsTestsRun(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{"e2e"}, {"e2e", "--deploy"}, {"e2e", "--browser"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			t.Parallel()
			st := runStage(t)
			hold := st.holdTools()
			from := time.Now()
			r := st.startCommand(t, st.root, st.testScript(), args...)
			r.waitUntil(t, "the tests to start", fileExists(hold+".started"))
			to := time.Now()

			rec := readText(t, st.runLock())
			wantRecord(t, rec, "scripts/test e2e", st.root, r.cmd.Process.Pid, from, to)
			if lockFree(t, st.runLock()) {
				t.Error("the run lock is free while the tests run")
			}

			for _, second := range [][]string{{"e2e", "--deploy"}, {"e2e", "--browser"}, {"e2e"}} {
				res := st.runBounded(t, st.testScript(), nil, second...)
				if res.code != 1 || !strings.Contains(res.stdout+res.stderr, strings.TrimSuffix(rec, "\n")) {
					t.Errorf("a second run %v: exit %d, output %q %q; want 1 and the holder's record", second, res.code, res.stdout, res.stderr)
				}
			}
			other := st.outside(t)
			for _, command := range []string{"up", "down", "reset"} {
				res := st.outsideStaging(t, other, command)
				if res.code != 1 || !strings.Contains(res.stderr, strings.TrimSuffix(rec, "\n")) {
					t.Errorf("scripts/staging %s from outside: exit %d, stderr %q; want 1 and the holder's record", command, res.code, res.stderr)
				}
				if calls := other.eng.calls(""); len(calls) != 0 {
					t.Errorf("scripts/staging %s called docker: %v", command, calls)
				}
			}
			if got := readText(t, st.runLock()); got != rec {
				t.Errorf("refused commands changed the record from %q to %q", rec, got)
			}

			if err := os.WriteFile(hold, nil, 0o644); err != nil {
				t.Fatal(err)
			}
			if code := r.wait(t); code != 0 {
				t.Fatalf("the run exited %d; want 0\n%s", code, r.out.String())
			}
			want := []string{"reset held=1 lock=busy", "up held=1 lock=busy"}
			if got := st.stagingCalls(); strings.Join(got, "\n") != strings.Join(want, "\n") {
				t.Errorf("scripts/staging calls %v; want %v", got, want)
			}
			wantFree(t, st.runLock())
		})
	}
}

// Criterion 4: with STAGING_RUN_LOCK_HELD=1, scripts/staging is not refused by
// a run lock held by another.
func TestStagingWithTheCallerHoldingIsNotRefused(t *testing.T) {
	t.Parallel()
	held := []string{"STAGING_RUN_LOCK_HELD=1"}
	for _, command := range []string{"down", "reset"} {
		t.Run(command, func(t *testing.T) {
			t.Parallel()
			st := downStage(t)
			installFromScripts(t, st.root, "staging")
			st.eng.set("DOCKER_HAVE", "nommie-deployer:built")
			for _, name := range threeStacks("local") {
				st.eng.addStack(name)
			}
			holdLock(t, st.runLock(), heldRecord)
			res := st.runBounded(t, st.stagingScript(), held, command)
			if res.code != 0 {
				t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
			}
			if got := st.removedStacks(); len(got) != 3 {
				t.Errorf("stacks removed %v; want all three", got)
			}
			if calls := st.eng.calls("config create " + lockName("local")); len(calls) != 1 {
				t.Errorf("the deploy lock was made %d times (%v); want once", len(calls), calls)
			}
			st.wantNoLock(t, "local")
			if got := readText(t, st.runLock()); got != heldRecord+"\n" {
				t.Errorf("the command changed the holder's record to %q", got)
			}
		})
	}
	t.Run("up", func(t *testing.T) {
		t.Parallel()
		st := newStage(t)
		installFromScripts(t, st.root, "staging")
		holdLock(t, st.runLock(), heldRecord)
		res := st.runBounded(t, st.stagingScript(), held, "up")
		calls := st.eng.calls("")
		if len(calls) == 0 || !strings.HasPrefix(calls[0], "info") {
			t.Errorf("docker calls %v; want the first to be the swarm's state (info)", calls)
		}
		if strings.Contains(res.stderr, heldRecord) || strings.Contains(res.stderr, "in use") {
			t.Errorf("standard error speaks of the run lock: %q", res.stderr)
		}
		if got := readText(t, st.runLock()); got != heldRecord+"\n" {
			t.Errorf("the command changed the holder's record to %q", got)
		}
	})
}

// Criteria 5 and 7: scripts/staging up, down and reset by hand, with the run
// lock free, hold it for the whole command, recorded, and refuse a run and
// another command meanwhile.
func TestStagingCommandHoldsTheRunLockThroughout(t *testing.T) {
	t.Parallel()
	for _, command := range []string{"up", "down", "reset"} {
		t.Run(command, func(t *testing.T) {
			t.Parallel()
			st := newStage(t)
			installFromScripts(t, st.root, "staging")
			st.eng.set("DOCKER_HAVE", "nommie-deployer:built")
			installTestScript(t, st)
			from := time.Now()
			var b *blockedRun
			if command == "up" {
				started := filepath.Join(st.tmp, "up-started")
				if err := os.WriteFile(filepath.Join(st.eng.bin, "docker"), []byte(blockingDocker), 0o755); err != nil {
					t.Fatal(err)
				}
				st.eng.set("UP_STARTED", started)
				b = st.startBlocked(t, st.root, st.stagingScript(), command)
				b.waitUntil(t, "up to wait at docker", fileExists(started))
			} else {
				for _, name := range threeStacks("local") {
					st.eng.addStack(name)
				}
				b = st.startBlocked(t, st.root, st.stagingScript(), command)
				b.waitUntil(t, "the second look at the network", st.networkAsked("nommie-local_default"))
			}
			to := time.Now()
			rec := readText(t, st.runLock())
			wantRecord(t, rec, "scripts/staging "+command, st.root, b.cmd.Process.Pid, from, to)
			if lockFree(t, st.runLock()) {
				t.Error("the run lock is free while the command runs")
			}

			res := st.runBounded(t, st.testScript(), nil, "e2e", "--deploy")
			if res.code != 1 || !strings.Contains(res.stdout+res.stderr, strings.TrimSuffix(rec, "\n")) {
				t.Errorf("a run: exit %d, output %q %q; want 1 and the holder's record", res.code, res.stdout, res.stderr)
			}
			before := len(st.eng.calls(""))
			for _, second := range []string{"up", "down", "reset"} {
				res := st.runBounded(t, st.stagingScript(), nil, second)
				if res.code != 1 || !strings.Contains(res.stderr, strings.TrimSuffix(rec, "\n")) {
					t.Errorf("scripts/staging %s meanwhile: exit %d, stderr %q; want 1 and the holder's record", second, res.code, res.stderr)
				}
			}
			if after := len(st.eng.calls("")); after != before {
				t.Errorf("a refused command called docker: %v", st.eng.calls("")[before:])
			}
			if got := readText(t, st.runLock()); got != rec {
				t.Errorf("refused commands changed the record from %q to %q", rec, got)
			}
			b.signal(t, syscall.SIGTERM)
			wantFree(t, st.runLock())
		})
	}
}

// Criterion 6: --publishing never takes the run lock and is not refused when
// another holds it.
func TestPublishingNeverTakesTheRunLock(t *testing.T) {
	t.Parallel()
	t.Run("held by another", func(t *testing.T) {
		t.Parallel()
		st := runStage(t)
		holdLock(t, st.runLock(), heldRecord)
		res := st.runBounded(t, st.testScript(), nil, "e2e", "--publishing")
		if res.code != 0 {
			t.Errorf("exit %d; want 0\nstdout: %s\nstderr: %s", res.code, res.stdout, res.stderr)
		}
		if calls := st.stagingCalls(); len(calls) != 0 {
			t.Errorf("scripts/staging ran: %v", calls)
		}
		if got := readText(t, st.runLock()); got != heldRecord+"\n" {
			t.Errorf("the run changed the holder's record to %q", got)
		}
	})
	t.Run("free", func(t *testing.T) {
		t.Parallel()
		st := runStage(t)
		hold := st.holdTools()
		r := st.startCommand(t, st.root, st.testScript(), "e2e", "--publishing")
		r.waitUntil(t, "the tests to start", fileExists(hold+".started"))
		if !lockFree(t, st.runLock()) {
			t.Error("the run lock is held while the publishing tests run")
		}
		if err := os.WriteFile(hold, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		if code := r.wait(t); code != 0 {
			t.Fatalf("exit %d; want 0\n%s", code, r.out.String())
		}
		if calls := st.stagingCalls(); len(calls) != 0 {
			t.Errorf("scripts/staging ran: %v", calls)
		}
		if info, err := os.Stat(st.runLock()); err == nil && info.Size() != 0 {
			t.Errorf("the run wrote %q to the run lock's file", readText(t, st.runLock()))
		}
	})
}

// Criterion 8: however a run ends, the run lock is free once it and every
// process it started have ended.
func TestRunLockIsFreeWhenTheRunEnds(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		vars map[string]string
		sig  syscall.Signal
		code int
	}{
		{"passed", nil, 0, 0},
		{"tests failed", map[string]string{"TOOL_EXIT": "1"}, 0, 1},
		{"staging failed to start", map[string]string{"STAGING_EXIT": "1"}, 0, 1},
		{"SIGINT", nil, syscall.SIGINT, -1},
		{"SIGTERM", nil, syscall.SIGTERM, -1},
		{"SIGKILL", nil, syscall.SIGKILL, -1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			st := runStage(t)
			for k, v := range c.vars {
				st.eng.set(k, v)
			}
			if c.sig == 0 {
				r := st.startCommand(t, st.root, st.testScript(), "e2e", "--deploy")
				if code := r.wait(t); code != c.code {
					t.Errorf("exit %d; want %d\n%s", code, c.code, r.out.String())
				}
				wantFree(t, st.runLock())
				return
			}
			hold := st.holdTools()
			r := st.startCommand(t, st.root, st.testScript(), "e2e", "--deploy")
			r.waitUntil(t, "the tests to start", fileExists(hold+".started"))
			if lockFree(t, st.runLock()) {
				t.Fatal("the run lock is free while the tests run")
			}
			r.signal(t, c.sig)
			wantFree(t, st.runLock())
		})
	}
}

// Criterion 9: the stages of this package use a run lock of their own under
// the stage's folder, and scripts/staging takes that one.
func TestStagesUseARunLockOfTheirOwn(t *testing.T) {
	t.Parallel()
	st := downStage(t)
	installFromScripts(t, st.root, "staging")
	st.eng.set("DOCKER_HAVE", "nommie-deployer:built")
	var path string
	for _, kv := range st.env() {
		if v, ok := strings.CutPrefix(kv, "STAGING_RUN_LOCK="); ok {
			path = v
		}
	}
	if path == "" || !strings.HasPrefix(path, st.root+string(filepath.Separator)) {
		t.Fatalf("the stage's run lock is %q; want a file under %s", path, st.root)
	}
	st.eng.addStack("nommie-local")
	if res := st.runScripts(nil, "staging", "down"); res.code != 0 {
		t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
	}
	body := readText(t, path)
	line := strings.TrimSuffix(body, "\n")
	if !strings.Contains(line, " scripts/staging down in "+st.root+", process ") {
		t.Errorf("the stage's lock file holds %q; want the record of scripts/staging down in %s", body, st.root)
	}
	wantFree(t, path)
}

// holdEmptyLock takes the run lock at path as another process would, writing
// nothing into the file, until the test ends.
func holdEmptyLock(t *testing.T, path string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatalf("taking the lock: %v", err)
	}
	t.Cleanup(func() { _ = f.Close() })
}

// wantEmptyFile checks that the lock file is still empty.
func wantEmptyFile(t *testing.T, path string) {
	t.Helper()
	if got := readText(t, path); got != "" {
		t.Errorf("a refused process wrote %q to the empty lock file", got)
	}
}

// The refusal, with the lock file empty: it says that another process holds
// the lock.
func TestRefusalWithAnEmptyRunLockFileSaysAnotherProcessHoldsIt(t *testing.T) {
	t.Parallel()
	const want = "another process"
	for _, command := range []string{"up", "down", "reset"} {
		t.Run("staging "+command, func(t *testing.T) {
			t.Parallel()
			st := newStage(t)
			installFromScripts(t, st.root, "staging")
			holdEmptyLock(t, st.runLock())
			res := st.runBounded(t, st.stagingScript(), nil, command)
			if res.code != 1 {
				t.Errorf("exit %d; want 1\nstderr: %s", res.code, res.stderr)
			}
			if !strings.Contains(res.stderr, want) {
				t.Errorf("standard error %q does not say that another process holds the lock", res.stderr)
			}
			if calls := st.eng.calls(""); len(calls) != 0 {
				t.Errorf("docker was called: %v", calls)
			}
			wantEmptyFile(t, st.runLock())
		})
	}
	t.Run("test e2e --deploy", func(t *testing.T) {
		t.Parallel()
		st := runStage(t)
		holdEmptyLock(t, st.runLock())
		res := st.runBounded(t, st.testScript(), nil, "e2e", "--deploy")
		if res.code != 1 {
			t.Errorf("exit %d; want 1\nstdout: %s\nstderr: %s", res.code, res.stdout, res.stderr)
		}
		if all := res.stdout + res.stderr; !strings.Contains(all, want) {
			t.Errorf("the output %q does not say that another process holds the lock", all)
		}
		if calls := st.eng.calls(""); len(calls) != 0 {
			t.Errorf("docker was called: %v", calls)
		}
		if calls := st.stagingCalls(); len(calls) != 0 {
			t.Errorf("scripts/staging ran: %v", calls)
		}
		wantEmptyFile(t, st.runLock())
	})
}
