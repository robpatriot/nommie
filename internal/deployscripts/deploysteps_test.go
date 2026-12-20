package deployscripts_test

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// These tests run the real deploy/deploy against the stand-in for docker,
// which answers every question of a healthy deploy.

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

// stacksDeployed lists the stacks named by the `stack deploy` calls, in order.
func (st *stage) stacksDeployed() []string {
	var out []string
	for _, call := range st.eng.calls("stack deploy") {
		fields := strings.Fields(call)
		out = append(out, fields[len(fields)-1])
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
			if indexOf(stacks, stack+"-migrate") != 0 || indexOf(stacks, stack) < 1 || indexOf(stacks, stack+"-publish") < 1 {
				t.Errorf("stacks deployed %v; want the migration first, then the stack and the publish step", stacks)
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

// Criterion 12: the order comes from the commit times on the images, with no
// git repository present.
func TestDeployOrderComesFromCommitTimes(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name            string
		running, target string
		rollback        bool
	}{
		{"a later commit", "1700000000", "1700000100", false},
		{"an earlier commit", "1700000100", "1700000000", true},
		{"a commit of the same second", "1700000000", "1700000000", false},
		{"the running image having no time", "", "1700000000", false},
		{"the target image having no time", "1700000000", "", false},
		{"neither image having a time", "", "", false},
	}
	for _, environment := range environments {
		for _, c := range cases {
			t.Run(environment+", "+c.name, func(t *testing.T) {
				st := deployStage(t, environment)
				images := st.imagesOf(environment, deployTag)
				target := images[0]
				running := strings.Replace(target, deployTag, "oldtag", 1)
				st.eng.set("DOCKER_HAVE", strings.Join(append(images, running), " "))
				st.eng.set("DOCKER_RUNNING_IMAGE", running+"@sha256:0000")
				var times []string
				if c.running != "" {
					times = append(times, running+"="+c.running)
				}
				if c.target != "" {
					times = append(times, target+"="+c.target)
				}
				st.eng.set("DOCKER_TIMES", strings.Join(times, " "))
				if res := st.deployRun(environment); res.code != 0 {
					t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
				}
				stacks := st.stacksDeployed()
				stack := "nommie-" + environment
				publish, main := indexOf(stacks, stack+"-publish"), indexOf(stacks, stack)
				if publish < 0 || main < 0 {
					t.Fatalf("stacks deployed %v", stacks)
				}
				if got := publish < main; got != c.rollback {
					t.Errorf("stacks deployed %v: the front end published before the backends: %v, want %v", stacks, got, c.rollback)
				}
			})
		}
	}
}

// Criterion 20: the lock is gone when a step fails.
func TestDeployReleasesTheLockWhenAStepFails(t *testing.T) {
	t.Parallel()
	for _, environment := range environments {
		for _, failing := range []string{"stack:config", "stack:deploy", "service:inspect"} {
			t.Run(environment+", "+failing, func(t *testing.T) {
				st := deployStage(t, environment)
				st.eng.set("DOCKER_FAIL", failing)
				if res := st.deployRun(environment); res.code == 0 {
					t.Fatalf("exit 0; want a failure, stderr %q", res.stderr)
				}
				st.wantNoLock(t, environment)
			})
		}
	}
	t.Run("the last check fails", func(t *testing.T) {
		st := deployStage(t, "local")
		st.eng.set("DOCKER_ASK_SITE_EXIT", "1")
		if res := st.deployRun("local"); res.code == 0 {
			t.Fatalf("exit 0; want a failure, stderr %q", res.stderr)
		}
		st.wantNoLock(t, "local")
	})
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

// Criterion 10: the deployer is named among the missing images, for local and
// for a public environment, and only the missing one is named.
func TestDeployNamesTheMissingImages(t *testing.T) {
	t.Parallel()
	for _, environment := range environments {
		st := deployStage(t, environment)
		images := st.imagesOf(environment, deployTag)
		for i, missing := range images {
			t.Run(environment+", without "+missing, func(t *testing.T) {
				st := deployStage(t, environment)
				var have []string
				for j, image := range images {
					if j != i {
						have = append(have, image)
					}
				}
				st.eng.set("DOCKER_HAVE", strings.Join(have, " "))
				res := st.deployRun(environment)
				if res.code == 0 {
					t.Fatal("exit 0 with an image missing")
				}
				for j, image := range images {
					if named := strings.Contains(res.stderr, image); named != (j == i) {
						t.Errorf("image %s: named %v, missing %v; stderr %q", image, named, j == i, res.stderr)
					}
				}
				if calls := st.eng.calls("stack deploy"); len(calls) != 0 {
					t.Errorf("a deploy with an image missing ran %v", calls)
				}
				st.wantNoLock(t, environment)
			})
		}
	}
}

// Criterion 25: only manual and automatic are accepted, and the deploy says
// which to the stack; with nothing said it is manual.
func TestDeployStartedBy(t *testing.T) {
	t.Parallel()
	for _, bogus := range []string{"Automatic", "yes", "manual ", "auto", "0"} {
		t.Run("refuses "+bogus, func(t *testing.T) {
			st := deployStage(t, "local")
			res := st.deployRun("local", "DEPLOY_STARTED_BY="+bogus)
			if res.code == 0 {
				t.Fatalf("exit 0 for %q", bogus)
			}
			if calls := st.eng.calls("stack"); len(calls) != 0 {
				t.Errorf("a refused deploy ran %v", calls)
			}
			st.wantNoLock(t, "local")
		})
	}
	for given, want := range map[string]string{"": "manual", "manual": "manual", "automatic": "automatic"} {
		t.Run("accepts "+given, func(t *testing.T) {
			st := deployStage(t, "local")
			st.eng.set("DOCKER_FAIL", "stack:config")
			var extra []string
			if given != "" {
				extra = []string{"DEPLOY_STARTED_BY=" + given}
			}
			st.deployRun("local", extra...)
			if got := st.eng.configEnv()["DEPLOY_STARTED_BY"]; got != want {
				t.Errorf("the stack is rendered with DEPLOY_STARTED_BY=%q; want %q", got, want)
			}
		})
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
		cmd := exec.CommandContext(ctx, filepath.Join(st.deploy, "deploy"), environment)
		cmd.Dir = st.root
		cmd.Env = st.env("IMAGE_TAG=" + deployTag)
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

// Criterion 19: a deploy to a different environment is not affected by one
// that runs.
func TestDeployRunningDoesNotLockAnotherEnvironment(t *testing.T) {
	t.Parallel()
	st := deployStage(t, "local")
	st.eng.addConfig(valuesConfig("check"), st.example())
	st.eng.set("DOCKER_HAVE", strings.Join(append(st.imagesOf("local", deployTag), st.imagesOf("check", deployTag)...), " "))
	cmd := startBlockedDeploy(t, st, "local")
	res := st.deployRun("check", "DOCKER_ASK_SITE_BLOCK=0")
	if res.code != 0 {
		t.Errorf("a deploy of another environment: exit %d, stderr %q; want 0", res.code, res.stderr)
	}
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	st.wantNoLock(t, "local")
	st.wantNoLock(t, "check")
	if got := fmt.Sprint(st.eng.calls("run ")); !strings.Contains(got, "nommie-check") {
		t.Errorf("the other deploy asked the site of no stack: %s", got)
	}
}
