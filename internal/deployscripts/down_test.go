package deployscripts_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

// downStage is a stage whose stand-in network exists while the stack <stack>
// is kept, so that a stack removed takes its network with it.
func downStage(t *testing.T) *stage {
	t.Helper()
	st := newStage(t)
	st.eng.set("DOCKER_NETWORK_UP", "stack")
	return st
}

// threeStacks are the stacks of an environment, in the order they are removed.
func threeStacks(environment string) []string {
	return []string{"nommie-" + environment + "-migrate", "nommie-" + environment + "-publish", "nommie-" + environment}
}

// removedStacks lists the stacks the `docker stack rm` calls named, in order.
func (st *stage) removedStacks() []string {
	var out []string
	for _, call := range st.eng.calls("stack rm") {
		out = append(out, strings.Fields(call)[2:]...)
	}
	return out
}

func (st *stage) down(extra []string, args ...string) result {
	st.tb.Helper()
	return st.runWith(extra, "", "down", args...)
}

// Criterion 14: the three stacks are removed, the jobs first, each only when
// it exists, and the others are left alone.
func TestDownRemovesTheStacksThatExist(t *testing.T) {
	t.Parallel()
	for _, environment := range environments {
		for mask := range 8 {
			t.Run(fmt.Sprintf("%s, stacks %03b", environment, mask), func(t *testing.T) {
				st := downStage(t)
				var want []string
				for i, name := range threeStacks(environment) {
					if mask&(1<<i) != 0 {
						st.eng.addStack(name)
						want = append(want, name)
					}
				}
				others := []string{"nommie-other", "nommie-other-migrate", "nommie-" + environment + "x"}
				for _, name := range others {
					st.eng.addStack(name)
				}
				res := st.down(nil, environment)
				if res.code != 0 {
					t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
				}
				if got := st.removedStacks(); !slices.Equal(got, want) {
					t.Errorf("stacks removed %v; want %v, in that order", got, want)
				}
				left := st.eng.stacks()
				slices.Sort(left)
				slices.Sort(others)
				if !slices.Equal(left, others) {
					t.Errorf("stacks left %v; want %v", left, others)
				}
				// The wait for the network follows the removals.
				calls := st.eng.calls("")
				inspect := -1
				for i, call := range calls {
					if call == "network inspect nommie-"+environment+"_default" {
						inspect = i
					}
				}
				if inspect < 0 {
					t.Fatalf("the network nommie-%s_default was never asked about: %v", environment, calls)
				}
				for i, call := range calls {
					if strings.HasPrefix(call, "stack rm") && i > inspect {
						t.Errorf("a stack was removed at %d, after the last look at the network at %d", i, inspect)
					}
				}
				st.wantNoLock(t, environment)
			})
		}
	}
}

// Criterion 16: with none of the three stacks it exits 0, says so, and removes
// nothing.
func TestDownWithNoStacks(t *testing.T) {
	t.Parallel()
	st := downStage(t)
	st.eng.addStack("nommie-other")
	res := st.down(nil, "check")
	if res.code != 0 {
		t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
	}
	if strings.TrimSpace(res.stdout+res.stderr) == "" {
		t.Error("down with no stack said nothing")
	}
	if removed := st.removedStacks(); len(removed) != 0 {
		t.Errorf("stacks removed %v; want none", removed)
	}
	st.wantNoLock(t, "check")
}

// Criterion 15: nothing else is removed.
func TestDownRemovesNothingElse(t *testing.T) {
	t.Parallel()
	st := downStage(t)
	const environment = "check"
	configs := map[string]string{
		valuesConfig(environment):                     st.example(),
		fmt.Sprintf(deployedOf, environment):          "2027-01-01T00:00:00Z v2027.1.1 abc\n",
		"nommie-" + environment + "_automatic-deploy": "2027-01-01T00:00:00Z v2027.1.1\n",
		"nommie-" + environment + "_other":            "x",
	}
	for name, body := range configs {
		st.eng.addConfig(name, body)
	}
	st.eng.addSecret("nommie-check_database_password")
	st.eng.setImageName("nommie-deployer:check", "registry.example.invalid/owner/nommie-deployer:abc")
	st.eng.setImageName("nommie-deployer:abc", "x")
	for _, name := range threeStacks(environment) {
		st.eng.addStack(name)
	}
	st.eng.addStack("nommie-other")
	st.eng.setService("nommie-other_backend", service{Replicas: 1, Running: 1})
	st.eng.setService("nommie-check_backend", service{Replicas: 1, Running: 1})

	res := st.down(nil, environment)
	if res.code != 0 {
		t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
	}
	for name, body := range configs {
		if got, ok := st.eng.config(name); !ok || got != body {
			t.Errorf("config %s is %q (kept %v); want it left as it was", name, got, ok)
		}
		if id := st.eng.configID(name); id != "added-"+name {
			t.Errorf("config %s has id %s; want the one it had", name, id)
		}
	}
	for _, name := range []string{"nommie-deployer:check", "nommie-deployer:abc"} {
		if _, ok := st.eng.imageName(name); !ok {
			t.Errorf("the image name %s is gone", name)
		}
	}
	if !slices.Contains(st.eng.stacks(), "nommie-other") {
		t.Error("another stack is gone")
	}
	for _, forbidden := range []string{
		"volume rm", "volume prune", "secret rm", "secret create", "image rm", "image tag", "image prune",
		"network rm", "network create", "network prune", "service rm", "service update", "service create",
		"stack deploy", "system prune", "container rm", "rm ", "kill ", "config rm nommie-", "compose ",
	} {
		if calls := st.eng.calls(forbidden); len(calls) != 0 {
			t.Errorf("down ran %v", calls)
		}
	}
	for _, call := range st.eng.calls("config create") {
		if call != "config create "+lockName(environment)+" -" {
			t.Errorf("down ran %q; want no config made but the lock", call)
		}
	}
	for _, call := range st.eng.calls("stack rm") {
		for _, name := range strings.Fields(call)[2:] {
			if !slices.Contains(threeStacks(environment), name) {
				t.Errorf("down removed the stack %s", name)
			}
		}
	}
}

// Criterion 13: while another holds the lock it exits 1 and removes nothing.
func TestDownIsRefusedWhileLocked(t *testing.T) {
	t.Parallel()
	for _, environment := range environments {
		t.Run(environment, func(t *testing.T) {
			st := downStage(t)
			for _, name := range threeStacks(environment) {
				st.eng.addStack(name)
			}
			id := st.hold(environment, "another deploy")
			res := st.down(nil, environment)
			wantBusy(t, res, environment)
			st.wantLockHeld(t, environment, id)
			if removed := st.removedStacks(); len(removed) != 0 {
				t.Errorf("stacks removed %v; want none", removed)
			}
			if left := st.eng.stacks(); len(left) != 3 {
				t.Errorf("stacks left %v; want all three", left)
			}
		})
	}
	t.Run("another environment is not affected", func(t *testing.T) {
		st := downStage(t)
		st.eng.addStack("nommie-check")
		id := st.hold("other", "another deploy")
		if res := st.down(nil, "check"); res.code != 0 {
			t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
		}
		st.wantLockHeld(t, "other", id)
	})
}

// Criterion 13: with LOCK_ID set the caller holds the lock: down takes and
// releases none, and runs although the lock is held.
func TestDownWithLockIDTakesAndReleasesNoLock(t *testing.T) {
	t.Parallel()
	t.Run("the lock is held", func(t *testing.T) {
		st := downStage(t)
		for _, name := range threeStacks("check") {
			st.eng.addStack(name)
		}
		id := st.hold("check", "the caller")
		res := st.down([]string{"LOCK_ID=" + id}, "check")
		if res.code != 0 {
			t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
		}
		st.wantLockHeld(t, "check", id)
		if removed := st.removedStacks(); len(removed) != 3 {
			t.Errorf("stacks removed %v; want all three", removed)
		}
		// The caller's own take is the one config made.
		if calls := st.eng.calls("config create"); len(calls) != 1 {
			t.Errorf("configs made %v; want the caller's lock alone", calls)
		}
		if calls := st.eng.calls("config rm"); len(calls) != 0 {
			t.Errorf("down ran %v; want no lock released", calls)
		}
	})
	t.Run("the lock is not in the swarm", func(t *testing.T) {
		st := downStage(t)
		st.eng.addStack("nommie-check")
		if res := st.down([]string{"LOCK_ID=anything"}, "check"); res.code != 0 {
			t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
		}
		for _, verb := range []string{"config create", "config rm"} {
			if calls := st.eng.calls(verb); len(calls) != 0 {
				t.Errorf("down ran %v; want no lock taken or released", calls)
			}
		}
	})
}

// Criterion 13: a usage error exits 2 and takes nothing.
func TestDownUsage(t *testing.T) {
	t.Parallel()
	st := downStage(t)
	st.eng.addStack("nommie-check")
	for _, args := range [][]string{nil, {"check", "extra"}, {"Check"}, {"1check"}, {"check_x"}} {
		if res := st.down(nil, args...); res.code != 2 {
			t.Errorf("args %q: exit %d, stderr %q; want 2", args, res.code, res.stderr)
		}
	}
	if removed := st.removedStacks(); len(removed) != 0 {
		t.Errorf("stacks removed %v", removed)
	}
	if names := st.eng.configNames(); len(names) != 0 {
		t.Errorf("a usage error left configs %v", names)
	}
}

// blockedRun is a command started in a process group of its own, as a
// terminal starts one, so that a signal to the group reaches every process.
// Its standard output and error are kept together in out.
type blockedRun struct {
	cmd   *exec.Cmd
	ended chan error
	out   *bytes.Buffer
	ctx   context.Context
}

// startBlocked starts a take-down. The stand-in network never goes away, so
// it waits at the network, holding its lock, until the test ends it.
func (st *stage) startBlocked(t *testing.T, dir, path string, args ...string) *blockedRun {
	t.Helper()
	st.eng.set("DOCKER_NETWORK_UP", "1")
	return st.startCommand(t, dir, path, args...)
}

// startCommand starts a command of the stage, in dir, in a process group of
// its own.
func (st *stage) startCommand(t *testing.T, dir, path string, args ...string) *blockedRun {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	t.Cleanup(cancel)
	b := &blockedRun{ended: make(chan error, 1), out: new(bytes.Buffer), ctx: ctx}
	cmd, err := start(func() *exec.Cmd {
		cmd := exec.CommandContext(ctx, path, args...)
		cmd.Dir = dir
		cmd.Env = st.env()
		cmd.Stdout = b.out
		cmd.Stderr = b.out
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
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

// waitUntil waits until cond holds, failing if the command ends or the
// limit passes first.
func (b *blockedRun) waitUntil(t *testing.T, what string, cond func() bool) {
	t.Helper()
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for !cond() {
		select {
		case err := <-b.ended:
			b.ended <- err
			t.Fatalf("the command ended before %s: %v\n%s", what, err, b.out.String())
		case <-b.ctx.Done():
			t.Fatalf("%s never happened\n%s", what, b.out.String())
		case <-tick.C:
		}
	}
}

// running says whether the command has not ended.
func (b *blockedRun) running() bool {
	select {
	case err := <-b.ended:
		b.ended <- err
		return false
	default:
		return true
	}
}

// wait waits for the command to end and returns its exit code, -1 when a
// signal ended it.
func (b *blockedRun) wait(t *testing.T) int {
	t.Helper()
	var err error
	select {
	case err = <-b.ended:
		b.ended <- err
	case <-b.ctx.Done():
		t.Fatalf("the command did not end\n%s", b.out.String())
	}
	var exit *exec.ExitError
	switch {
	case err == nil:
		return 0
	case errors.As(err, &exit):
		return exit.ExitCode()
	}
	t.Fatal(err)
	return -1
}

// signal sends sig to the command's whole group and waits for it to end.
func (b *blockedRun) signal(t *testing.T, sig syscall.Signal) {
	t.Helper()
	if err := syscall.Kill(-b.cmd.Process.Pid, sig); err != nil {
		t.Fatal(err)
	}
	b.wait(t)
}

// networkAsked says whether the stage's log holds at least two looks at the
// network, so that the command waits at it.
func (st *stage) networkAsked(network string) func() bool {
	return func() bool {
		n := 0
		for _, call := range st.eng.calls("network inspect") {
			if call == "network inspect "+network {
				n++
			}
		}
		return n >= 2
	}
}

// Criteria 13 and 14: down holds the lock, recording deploy/scripts/down,
// while it waits for the network, after the stacks are removed; it does not
// end while the network is there.
func TestDownHoldsTheLockWhileItWaitsForTheNetwork(t *testing.T) {
	t.Parallel()
	st := newStage(t)
	for _, name := range threeStacks("check") {
		st.eng.addStack(name)
	}
	b := st.startBlocked(t, st.root, filepath.Join(st.deploy, "scripts", "down"), "check")
	b.waitUntil(t, "the second look at the network", st.networkAsked("nommie-check_default"))
	if !b.running() {
		t.Error("down ended while the network was there")
	}
	held, ok := st.eng.config(lockName("check"))
	if !ok || !strings.HasSuffix(strings.TrimSpace(held), " deploy/scripts/down") {
		t.Errorf("the lock holds %q (kept %v); want it to record deploy/scripts/down", held, ok)
	}
	if got := st.removedStacks(); !slices.Equal(got, threeStacks("check")) {
		t.Errorf("stacks removed %v; want %v before the wait", got, threeStacks("check"))
	}
	b.signal(t, syscall.SIGTERM)
	st.wantNoLock(t, "check")
}

// Criterion 17: scripts/staging down and reset hold the lock throughout,
// recorded as the command, and down runs under that lock without taking
// another.
func TestStagingDownAndResetHoldTheLock(t *testing.T) {
	t.Parallel()
	for _, command := range []string{"down", "reset"} {
		t.Run(command, func(t *testing.T) {
			st := newStage(t)
			installFromScripts(t, st.root, "staging")
			st.eng.set("DOCKER_HAVE", "nommie-deployer:built")
			for _, name := range threeStacks("local") {
				st.eng.addStack(name)
			}
			b := st.startBlocked(t, st.root, filepath.Join(st.root, "scripts", "staging"), command)
			b.waitUntil(t, "the second look at the network", st.networkAsked("nommie-local_default"))
			held, ok := st.eng.config(lockName("local"))
			if !ok || !strings.HasSuffix(strings.TrimSpace(held), " scripts/staging "+command) {
				t.Errorf("the lock holds %q (kept %v); want it to record scripts/staging %s", held, ok, command)
			}
			if got := st.removedStacks(); !slices.Equal(got, threeStacks("local")) {
				t.Errorf("stacks removed %v; want %v", got, threeStacks("local"))
			}
			if calls := st.eng.calls("config create " + lockName("local")); len(calls) != 1 {
				t.Errorf("the lock was made %d times (%v); want once", len(calls), calls)
			}
			b.signal(t, syscall.SIGTERM)
			st.wantNoLock(t, "local")
		})
	}
}

// Criterion 17: scripts/staging down removes the stacks and keeps what a deploy
// needs to bring the site back, the record and the image name included; the
// lock is free again at the end.
func TestStagingDownRemovesTheStacksAndKeepsTheRecord(t *testing.T) {
	t.Parallel()
	st := downStage(t)
	installFromScripts(t, st.root, "staging")
	for _, name := range threeStacks("local") {
		st.eng.addStack(name)
	}
	st.eng.addStack("nommie-other")
	st.eng.addConfig(fmt.Sprintf(deployedOf, "local"), "2027-01-01T00:00:00Z none abc\n")
	st.eng.setImageName("nommie-deployer:local", "nommie-deployer:abc")
	st.eng.set("DOCKER_HAVE", "nommie-deployer:local")
	if res := st.runScripts(nil, "staging", "down"); res.code != 0 {
		t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
	}
	if left := st.eng.stacks(); !slices.Equal(left, []string{"nommie-other"}) {
		t.Errorf("stacks left %v; want the other one alone", left)
	}
	if calls := st.eng.calls("compose "); len(calls) != 0 {
		t.Errorf("down ran %v; want monitoring left alone", calls)
	}
	if _, ok := st.eng.config(fmt.Sprintf(deployedOf, "local")); !ok {
		t.Error("down removed the record of the last deploy")
	}
	if _, ok := st.eng.imageName("nommie-deployer:local"); !ok {
		t.Error("down removed the name nommie-deployer:local")
	}
	if calls := st.eng.calls("config create " + lockName("local")); len(calls) != 1 {
		t.Errorf("the lock was made %d times (%v); want once", len(calls), calls)
	}
	st.wantNoLock(t, "local")
}

// Criterion 12: scripts/staging reset removes the config nommie-local_deployed
// and the image name nommie-deployer:local, each when present, and no other
// environment's.
func TestStagingResetRemovesTheRecordAndTheName(t *testing.T) {
	t.Parallel()
	for _, recorded := range []bool{false, true} {
		for _, named := range []bool{false, true} {
			t.Run(fmt.Sprintf("a record: %v, a name: %v", recorded, named), func(t *testing.T) {
				st := downStage(t)
				installFromScripts(t, st.root, "staging")
				st.eng.addStack("nommie-local")
				// Another environment's, which reset leaves.
				st.eng.addConfig(fmt.Sprintf(deployedOf, "check"), "2027-01-01T00:00:00Z none abc\n")
				st.eng.setImageName("nommie-deployer:check", "x")
				have := []string{"nommie-deployer:check"}
				if recorded {
					st.eng.addConfig(fmt.Sprintf(deployedOf, "local"), "2027-01-01T00:00:00Z none abc\n")
				}
				if named {
					st.eng.setImageName("nommie-deployer:local", "x")
					have = append(have, "nommie-deployer:local")
				}
				st.eng.set("DOCKER_HAVE", strings.Join(have, " "))
				res := st.runScripts(nil, "staging", "reset")
				if res.code != 0 {
					t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
				}
				if _, ok := st.eng.config(fmt.Sprintf(deployedOf, "local")); ok {
					t.Error("the record nommie-local_deployed is left")
				}
				if _, ok := st.eng.imageName("nommie-deployer:local"); ok {
					t.Error("the name nommie-deployer:local is left")
				}
				if _, ok := st.eng.config(fmt.Sprintf(deployedOf, "check")); !ok {
					t.Error("reset removed another environment's record")
				}
				if _, ok := st.eng.imageName("nommie-deployer:check"); !ok {
					t.Error("reset removed another environment's name")
				}
				if !recorded {
					if calls := st.eng.calls("config rm " + fmt.Sprintf(deployedOf, "local")); len(calls) != 0 {
						t.Errorf("reset ran %v with no record", calls)
					}
				}
				if !named {
					if calls := st.eng.calls("image rm"); len(calls) != 0 {
						t.Errorf("reset ran %v with no name", calls)
					}
				}
				st.wantNoLock(t, "local")
			})
		}
	}
}
