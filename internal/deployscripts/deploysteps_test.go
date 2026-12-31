package deployscripts_test

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// These tests run a whole deploy against the stand-in for
// docker, which answers every question of a healthy deploy.

const deployTag = "tag0123"

// publicPrefix is the registry's prefix as a stage names it.
var publicPrefix = strings.TrimSpace(stageRegistry) + "/"

// imagesOf are the images a deploy of tag to the environment looks for.
func (st *stage) imagesOf(environment, tag string) []string {
	if environment == "local" {
		return []string{
			"nommie-backend:" + tag, "nommie-frontend:" + tag, "nommie-fakeidp:" + tag,
			"nommie-deployer:" + tag, "nommie-caddy:" + st.caddyTag(),
		}
	}
	return []string{
		publicPrefix + "nommie-backend:" + tag, publicPrefix + "nommie-frontend:" + tag,
		publicPrefix + "nommie-deployer:" + tag, publicPrefix + "nommie-caddy:" + st.caddyTag(),
	}
}

// deployStage is a stage ready to deploy the environment: its images on the
// host and, for a public one, values stored.
func deployStage(t *testing.T, environment string) *stage {
	t.Helper()
	st := newStage(t)
	st.eng.set("DOCKER_HAVE", strings.Join(st.imagesOf(environment, deployTag), " "))
	if environment != "local" {
		st.eng.addConfig(valuesConfig(environment), st.example())
	}
	return st
}

func (st *stage) deployRun(environment string, extra ...string) result {
	st.tb.Helper()
	return st.runWith(append([]string{"IMAGE_TAG=" + deployTag}, extra...), "", "deploy", environment)
}

// postgresAlone says whether a logged docker call deploys Postgres's file by
// itself.
func postgresAlone(call string) bool {
	return strings.HasPrefix(call, "stack deploy ") && strings.Contains(call, " postgres.yaml ") && !strings.Contains(call, " stack.yaml ")
}

// stacksDeployed lists the stacks named by the `stack deploy` calls, in order.
// A deploy of Postgres alone is named "<stack> postgres".
func (st *stage) stacksDeployed() []string {
	var out []string
	for _, call := range st.eng.calls("stack deploy") {
		fields := strings.Fields(call)
		name := fields[len(fields)-1]
		if postgresAlone(call) {
			name += " postgres"
		}
		out = append(out, name)
	}
	return out
}

func indexOf(list []string, item string) int {
	for i, s := range list {
		if s == item {
			return i
		}
	}
	return -1
}

var environments = []string{"local", "check"}

// Criteria 4 and 20: a deploy runs, releases its lock when it succeeds, and
// asks the site in a container of the deployer's image on the host's network.
func TestDeploySucceedsReleasesTheLockAndAsksFromTheHostsNetwork(t *testing.T) {
	t.Parallel()
	for _, environment := range environments {
		t.Run(environment, func(t *testing.T) {
			st := deployStage(t, environment)
			res := st.deployRun(environment)
			if res.code != 0 {
				t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
			}
			stack := "nommie-" + environment
			stacks := st.stacksDeployed()
			if want := []string{stack + " postgres", stack + "-migrate", stack, stack + "-publish"}; !slices.Equal(stacks, want) {
				t.Errorf("stacks deployed %v; want %v", stacks, want)
			}
			st.wantNoLock(t, environment)

			// Criterion 6.
			runs := st.eng.calls("run ")
			if len(runs) != 1 {
				t.Fatalf("docker run calls %v; want one, for the last check", runs)
			}
			prefix := ""
			if environment != "local" {
				prefix = publicPrefix
			}
			for _, want := range []string{"--network host", " " + prefix + "nommie-deployer:" + deployTag + " ", "ask-site", "https://localhost:8443"} {
				if !strings.Contains(runs[0]+" ", want) {
					t.Errorf("the last check ran as %q; want it to hold %q", runs[0], want)
				}
			}
		})
	}
}

// Criteria 19 and 21: a deploy is refused while the environment's lock is
// held, changes nothing and leaves the lock; another environment is free.
func TestDeployIsRefusedWhileTheEnvironmentIsLocked(t *testing.T) {
	t.Parallel()
	for _, environment := range environments {
		t.Run(environment, func(t *testing.T) {
			st := deployStage(t, environment)
			id := st.hold(environment, "another deploy")
			res := st.deployRun(environment)
			wantBusy(t, res, environment)
			st.wantLockHeld(t, environment, id)
			if calls := st.eng.calls("stack"); len(calls) != 0 {
				t.Errorf("a refused deploy ran %v", calls)
			}
			if calls := st.eng.calls("run "); len(calls) != 0 {
				t.Errorf("a refused deploy ran %v", calls)
			}
		})
	}
	t.Run("another environment is not affected", func(t *testing.T) {
		st := deployStage(t, "local")
		id := st.hold("check", "another deploy")
		if res := st.deployRun("local"); res.code != 0 {
			t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
		}
		st.wantLockHeld(t, "check", id)
	})
}

// Criterion 24: a missing swarm is reported as Docker reports it.
func TestDeployWithNoSwarmIsNotBusy(t *testing.T) {
	t.Parallel()
	st := deployStage(t, "local")
	st.eng.set("DOCKER_NO_SWARM", "1")
	res := st.deployRun("local")
	if res.code == 0 {
		t.Fatal("exit 0 with no swarm")
	}
	if !strings.Contains(res.stderr, "not a swarm manager") || strings.Contains(res.stderr, "busy") {
		t.Errorf("stderr %q; want Docker's message and no mention of busy", res.stderr)
	}
}

// startBlockedDeploy starts a deploy whose last check does not end, and
// returns once that check is running: the deploy then holds its lock.
func startBlockedDeploy(t *testing.T, st *stage, environment string) *exec.Cmd {
	t.Helper()
	st.eng.set("DOCKER_ASK_SITE_BLOCK", "1")
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	t.Cleanup(cancel)
	var stderr io.ReadCloser
	cmd, err := start(func() *exec.Cmd {
		cmd := exec.CommandContext(ctx, filepath.Join(st.deploy, "deployer"), "up", environment)
		cmd.Dir = st.deploy
		cmd.Env = st.env(st.deployed([]string{"IMAGE_TAG=" + deployTag})...)
		cmd.WaitDelay = 5 * time.Second
		var err error
		if stderr, err = cmd.StderrPipe(); err != nil {
			t.Fatal(err)
		}
		return cmd
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pids, _ := filepath.Glob(filepath.Join(st.eng.state, "ask.*.pid"))
		for _, file := range pids {
			if body, err := os.ReadFile(file); err == nil {
				if pid, err := strconv.Atoi(strings.TrimSpace(string(body))); err == nil {
					_ = syscall.Kill(pid, syscall.SIGKILL)
				}
			}
		}
	})
	var seen strings.Builder
	scanner := bufio.NewScanner(stderr)
	for scanner.Scan() {
		seen.WriteString(scanner.Text() + "\n")
		if strings.Contains(scanner.Text(), "ASK-SITE-RUNNING") {
			return cmd
		}
	}
	t.Fatalf("the deploy ended before its last check ran: %v\n%s", cmd.Wait(), seen.String())
	return nil
}

// Criteria 19, 20 and 21: while a deploy runs another to the environment is
// refused and leaves its lock; when the running one is stopped, by SIGINT or
// SIGTERM, which is what docker stop sends, its lock is gone.
func TestDeployStoppedBySignalReleasesTheLock(t *testing.T) {
	t.Parallel()
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM} {
		t.Run(sig.String(), func(t *testing.T) {
			st := deployStage(t, "local")
			cmd := startBlockedDeploy(t, st, "local")
			id := st.eng.configID(lockName("local"))

			res := st.deployRun("local")
			wantBusy(t, res, "local")
			st.wantLockHeld(t, "local", id)

			if err := cmd.Process.Signal(sig); err != nil {
				t.Fatal(err)
			}
			err := cmd.Wait()
			var exit *exec.ExitError
			if err == nil || !errors.As(err, &exit) || exit.ExitCode() == 0 {
				t.Errorf("the stopped deploy ended with %v; want a non-zero exit", err)
			}
			st.wantNoLock(t, "local")
			// The next deploy is not refused.
			st.eng.set("DOCKER_ASK_SITE_BLOCK", "0")
			if res := st.deployRun("local"); res.code != 0 {
				t.Errorf("a deploy after the stop: exit %d, stderr %q; want 0", res.code, res.stderr)
			}
		})
	}
}

// rollbackStage is a deploy stage of the environment whose backend service
// is kept with the label a deploy by the poller leaves, so that a test sees
// whether the deploy sets it.
func rollbackStage(t *testing.T, environment string) *stage {
	t.Helper()
	st := deployStage(t, environment)
	st.eng.setService(backendOf(environment), service{Labels: []string{"nommie.started-by=automatic"}, Replicas: 1, Running: 1})
	return st
}

func backendOf(environment string) string { return "nommie-" + environment + "_backend" }

// wantHeld fails unless the deploy set the label nommie.started-by to manual
// on the backend service, and said that the environment is held.
func wantHeld(t *testing.T, st *stage, environment string, res result) {
	t.Helper()
	labels := st.eng.labels(backendOf(environment))
	if len(labels) == 0 || labels[len(labels)-1] != "nommie.started-by=manual" {
		t.Errorf("the backend's labels are %v; want nommie.started-by=manual last", labels)
	}
	for _, want := range []string{"held", "deployer's resume " + environment} {
		if !strings.Contains(res.stderr, want) {
			t.Errorf("stderr %q; want it to hold %q", res.stderr, want)
		}
	}
}

// A rollback whose backends Swarm rolls back: the environment is held, no step
// runs after the main stack, and the deploy says that the target's front end is
// published while the backends run the image they ran before.
func TestDeployWhoseRollbackIsRolledBack(t *testing.T) {
	t.Parallel()
	st := rollbackStage(t, "local")
	images := st.imagesOf("local", deployTag)
	target := images[0]
	running := strings.Replace(target, deployTag, "oldtag", 1)
	st.eng.set("DOCKER_HAVE", strings.Join(append(images, running), " "))
	st.eng.set("DOCKER_RUNNING_IMAGE", running+"@sha256:0000")
	st.eng.set("DOCKER_TIMES", running+"=1700000100 "+target+"=1700000000")
	st.eng.setUpdates(backendOf("local"), "rollback_started", "rollback_completed")
	res := st.deployRun("local")
	if res.code != 1 {
		t.Errorf("exit %d, stderr %q; want 1", res.code, res.stderr)
	}
	stacks := st.stacksDeployed()
	if want := []string{"nommie-local postgres", "nommie-local-migrate", "nommie-local-publish", "nommie-local"}; !slices.Equal(stacks, want) {
		t.Errorf("stacks deployed %v; want %v", stacks, want)
	}
	if runs := st.eng.calls("run "); len(runs) != 0 {
		t.Errorf("docker run calls %v; want no check of the site", runs)
	}
	st.wantNoLock(t, "local")
	wantHeld(t, st, "local", res)
	for _, want := range []string{"rolled back: " + backendOf("local"), "the front end of " + deployTag + " is published", running} {
		if !strings.Contains(res.stderr, want) {
			t.Errorf("stderr %q; want it to hold %q", res.stderr, want)
		}
	}
}
