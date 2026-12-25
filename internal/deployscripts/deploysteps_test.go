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
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// These tests run the real deploy/scripts/deploy against the stand-in for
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
				st.eng.set("DOCKER_TIMES", running+"="+c.running+" "+target+"="+c.target)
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

// DEPLOY_VERSION: a version name, none or unknown is the label as given, and
// unset or empty is none; anything else is refused with exit 2, naming the
// variable, before anything changes.
func TestDeployVersion(t *testing.T) {
	t.Parallel()
	for _, bogus := range []string{
		"latest", "main", "Unknown", "None", "none ", " none", "unknown ", "v2027.3", "2027.3.1", "V2027.3.1",
		"v2027.03.1", "v2027.13.1", "v2027.3.0", "v2027.3.1-rc", "v2027.3.1-beta.1", "v2027.3.1-rc.0",
		"v2027.3.1-rc.01", "v2027.3.1 ", "v2027.3.1,v2027.3.2", wholeCommit, "x", "0",
	} {
		for _, environment := range environments {
			t.Run("refuses "+bogus+" for "+environment, func(t *testing.T) {
				st := deployStage(t, environment)
				res := st.deployRun(environment, "DEPLOY_VERSION="+bogus)
				if res.code != 2 {
					t.Errorf("exit %d, stderr %q; want 2", res.code, res.stderr)
				}
				if !strings.Contains(res.stderr, "DEPLOY_VERSION") {
					t.Errorf("stderr %q; want the variable named", res.stderr)
				}
				if calls := st.eng.calls("stack"); len(calls) != 0 {
					t.Errorf("a refused deploy ran %v", calls)
				}
				if calls := st.eng.calls("config create"); len(calls) != 0 {
					t.Errorf("a refused deploy ran %v", calls)
				}
				st.wantNoLock(t, environment)
			})
		}
	}
	cases := []struct {
		name  string
		extra []string
		want  string
	}{
		{"unset", nil, "none"},
		{"empty", []string{"DEPLOY_VERSION="}, "none"},
		{"none", []string{"DEPLOY_VERSION=none"}, "none"},
		{"unknown", []string{"DEPLOY_VERSION=unknown"}, "unknown"},
		{"a release", []string{"DEPLOY_VERSION=v2027.3.1"}, "v2027.3.1"},
		{"a release of two digits", []string{"DEPLOY_VERSION=v2099.12.10"}, "v2099.12.10"},
		{"a candidate", []string{"DEPLOY_VERSION=v2027.3.1-rc.2"}, "v2027.3.1-rc.2"},
		{"a candidate of two digits", []string{"DEPLOY_VERSION=v2027.12.1-rc.10"}, "v2027.12.1-rc.10"},
	}
	for _, c := range cases {
		for _, environment := range environments {
			t.Run("accepts "+c.name+" for "+environment, func(t *testing.T) {
				st := deployStage(t, environment)
				st.eng.set("DOCKER_FAIL", "stack:config")
				st.deployRun(environment, c.extra...)
				if got := st.eng.configEnv()["DEPLOY_VERSION"]; got != c.want {
					t.Errorf("the stack is rendered with DEPLOY_VERSION=%q; want %q", got, c.want)
				}
			})
		}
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
		cmd := exec.CommandContext(ctx, filepath.Join(st.deploy, "scripts", "deploy"), environment)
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

// mainServices are the services the main stack's update may replace, in the
// environment: Postgres has an update of its own before it.
func mainServices(environment string) []string {
	out := []string{"backend", "caddy"}
	if environment == "local" {
		out = append(out, "fakeidp")
	}
	return out
}

// wantStoppedAtTheMainStack fails unless the deploy failed after the main
// stack's update with nothing later run, and released its lock.
func wantStoppedAtTheMainStack(t *testing.T, st *stage, environment string, res result) {
	t.Helper()
	if res.code != 1 {
		t.Errorf("exit %d, stderr %q; want 1", res.code, res.stderr)
	}
	stack := "nommie-" + environment
	if stacks := st.stacksDeployed(); indexOf(stacks, stack) < 0 || indexOf(stacks, stack+"-publish") >= 0 {
		t.Errorf("stacks deployed %v; want the main stack and no publish step", stacks)
	}
	if runs := st.eng.calls("run "); len(runs) != 0 {
		t.Errorf("docker run calls %v; want no check of the site", runs)
	}
	st.wantNoLock(t, environment)
}

// wantHeld fails unless the deploy set the label nommie.started-by to manual
// on the backend service, and said that the environment is held.
func wantHeld(t *testing.T, st *stage, environment string, res result) {
	t.Helper()
	labels := st.eng.labels(backendOf(environment))
	if len(labels) == 0 || labels[len(labels)-1] != "nommie.started-by=manual" {
		t.Errorf("the backend's labels are %v; want nommie.started-by=manual last", labels)
	}
	for _, want := range []string{"held", "deploy/scripts/resume " + environment} {
		if !strings.Contains(res.stderr, want) {
			t.Errorf("stderr %q; want it to hold %q", res.stderr, want)
		}
	}
}

// A deploy whose update of a service Swarm rolls back waits for the rollback
// to end, then fails naming the service, runs no later step and releases
// its lock.
func TestDeployFailsWhenSwarmRollsAnUpdateBack(t *testing.T) {
	t.Parallel()
	// Local staging has every service there is; the backend's case is a public
	// environment's.
	for _, name := range mainServices("local") {
		environment := "local"
		if name == "backend" {
			environment = "check"
		}
		t.Run(environment+", "+name, func(t *testing.T) {
			t.Parallel()
			st := rollbackStage(t, environment)
			svc := "nommie-" + environment + "_" + name
			if name != "backend" {
				st.eng.setService(svc, service{Replicas: 1, Running: 1})
			}
			st.eng.setUpdates(svc, "rollback_started", "rollback_started", "rollback_started", "rollback_completed")
			res := st.deployRun(environment)
			wantStoppedAtTheMainStack(t, st, environment, res)
			if !strings.Contains(res.stderr, "rolled back: "+svc) {
				t.Errorf("stderr %q; want %s named as rolled back", res.stderr, svc)
			}
			// The rollback was watched until it ended: the fake's last
			// state is the one left.
			body, err := os.ReadFile(filepath.Join(st.eng.state, "services", svc+".updates"))
			if err != nil || strings.TrimSpace(string(body)) != "rollback_completed" {
				t.Errorf("update states left %q (%v); want the deploy to have read them all", body, err)
			}
		})
	}
	t.Run("two services, one still updating when the other has rolled back", func(t *testing.T) {
		t.Parallel()
		st := rollbackStage(t, "local")
		caddy := "nommie-local_caddy"
		st.eng.setService(caddy, service{Replicas: 1, Running: 1})
		st.eng.setUpdates(caddy, "rollback_completed")
		st.eng.setUpdates(backendOf("local"), "updating", "updating", "rollback_started", "rollback_completed")
		res := st.deployRun("local")
		wantStoppedAtTheMainStack(t, st, "local", res)
		for _, want := range []string{caddy, backendOf("local"), "rolled back"} {
			if !strings.Contains(res.stderr, want) {
				t.Errorf("stderr %q; want it to hold %q", res.stderr, want)
			}
		}
	})
	t.Run("the poller is not waited for", func(t *testing.T) {
		t.Parallel()
		st := pollerStage(t, "manual")
		st.eng.setService(pollerOfCheck, service{Replicas: 0, Running: 0})
		st.eng.setUpdates(pollerOfCheck, "rollback_started")
		if res := st.deployRun("check"); res.code != 0 {
			t.Errorf("exit %d, stderr %q; want 0", res.code, res.stderr)
		}
	})
}

// A rollback still under way when ROLLBACK_TIMEOUT runs out fails the deploy
// as a timeout, naming the service as still rolling back.
func TestDeployGivesUpOnARollbackThatDoesNotEnd(t *testing.T) {
	t.Parallel()
	st := rollbackStage(t, "local")
	caddy := "nommie-local_caddy"
	st.eng.setService(caddy, service{Replicas: 1, Running: 1})
	st.eng.setUpdates(caddy, "rollback_started")
	begin := time.Now()
	res := st.deployRun("local", "ROLLBACK_TIMEOUT=2")
	took := time.Since(begin)
	wantStoppedAtTheMainStack(t, st, "local", res)
	if !strings.Contains(res.stderr, "timed out: still rolling back: "+caddy) {
		t.Errorf("stderr %q; want %s named as still rolling back, as a timeout", res.stderr, caddy)
	}
	// Bash counts whole seconds, so a limit of 2 may end after just over 1.
	if took < time.Second || took > 30*time.Second {
		t.Errorf("the deploy took %v; want it to wait about the 2 seconds given", took)
	}
	wantHeld(t, st, "local", res)
}

// When a rollback that does not end brings the wait to its end, a service
// whose update is still under way is named as not converged.
func TestDeployNamesAnUpdateUnderWayWhenARollbackDoesNotEnd(t *testing.T) {
	t.Parallel()
	st := rollbackStage(t, "local")
	caddy, backend := "nommie-local_caddy", backendOf("local")
	st.eng.setService(caddy, service{Replicas: 1, Running: 1})
	st.eng.setUpdates(caddy, "rollback_started")
	st.eng.setUpdates(backend, "updating")
	res := st.deployRun("local", "ROLLBACK_TIMEOUT=2")
	wantStoppedAtTheMainStack(t, st, "local", res)
	for _, want := range []string{"timed out: not converged: " + backend, "timed out: still rolling back: " + caddy} {
		if !strings.Contains(res.stderr, want) {
			t.Errorf("stderr %q; want it to hold %q", res.stderr, want)
		}
	}
}

// ROLLBACK_TIMEOUT is a whole number of seconds above 0; anything else is
// refused before the deploy changes anything.
func TestDeployRefusesARollbackTimeoutThatIsNotANumber(t *testing.T) {
	t.Parallel()
	for _, bogus := range []string{"two", "-1", "0", "1.5", "2s"} {
		t.Run(bogus, func(t *testing.T) {
			t.Parallel()
			st := deployStage(t, "local")
			if res := st.deployRun("local", "ROLLBACK_TIMEOUT="+bogus); res.code != 2 {
				t.Errorf("exit %d, stderr %q; want 2", res.code, res.stderr)
			}
			if calls := st.eng.calls("stack"); len(calls) != 0 {
				t.Errorf("a refused deploy ran %v", calls)
			}
		})
	}
}

// An update or a rollback that stops paused fails the deploy at once, naming
// the service and the state.
func TestDeployFailsAtOnceWhenAnUpdateStopsPaused(t *testing.T) {
	t.Parallel()
	for _, state := range []string{"paused", "rollback_paused"} {
		t.Run(state, func(t *testing.T) {
			t.Parallel()
			st := rollbackStage(t, "local")
			caddy := "nommie-local_caddy"
			st.eng.setService(caddy, service{Replicas: 1, Running: 1})
			st.eng.setUpdates(caddy, state)
			begin := time.Now()
			res := st.deployRun("local")
			wantStoppedAtTheMainStack(t, st, "local", res)
			if !strings.Contains(res.stderr, caddy+": update "+state) {
				t.Errorf("stderr %q; want %s named with the state %s", res.stderr, caddy, state)
			}
			if took := time.Since(begin); took > 20*time.Second {
				t.Errorf("the deploy took %v; want it to fail at once", took)
			}
		})
	}
	t.Run("while another service is still rolling back", func(t *testing.T) {
		t.Parallel()
		st := rollbackStage(t, "local")
		caddy, backend := "nommie-local_caddy", backendOf("local")
		st.eng.setService(caddy, service{Replicas: 1, Running: 1})
		st.eng.setUpdates(caddy, "rollback_paused")
		st.eng.setUpdates(backend, "rollback_started", "rollback_started", "rollback_started", "rollback_completed")
		res := st.deployRun("local")
		wantStoppedAtTheMainStack(t, st, "local", res)
		for _, want := range []string{caddy + ": update rollback_paused", "rolled back: " + backend} {
			if !strings.Contains(res.stderr, want) {
				t.Errorf("stderr %q; want it to hold %q", res.stderr, want)
			}
		}
		body, err := os.ReadFile(filepath.Join(st.eng.state, "services", backend+".updates"))
		if err != nil || strings.TrimSpace(string(body)) != "rollback_completed" {
			t.Errorf("the backend's update states left %q (%v); want the deploy to have waited for its rollback to end", body, err)
		}
	})
}

// A deploy by a person whose update fails holds the environment. Where the
// backend has settled, rolled back or untouched, the deploy sets the label
// again, whatever the rollback restored. Where its update is under way or
// paused, the service keeps this deploy's label and is left alone. Where its
// rollback has not ended, it is left alone too, and the deploy says that the
// environment may not be held. An automatic deploy leaves the label as
// Swarm left it; a deploy that succeeds sets no label itself.
func TestDeployHoldsAfterAFailedUpdateByAPerson(t *testing.T) {
	t.Parallel()
	const (
		labelSet = iota
		leftHeld
		leftUnsure
	)
	failures := []struct {
		name    string
		failing string // the service whose update fails
		states  []string
		caddy   []string // Caddy's states besides, if any
		hold    int
		by      string // DEPLOY_STARTED_BY, unset when empty
	}{
		{"the backend rolled back", "backend", []string{"rollback_started", "rollback_completed"}, nil, labelSet, ""},
		{"the backend rolled back", "backend", []string{"rollback_started", "rollback_completed"}, nil, labelSet, "automatic"},
		{"Caddy rolled back", "caddy", []string{"rollback_completed"}, nil, labelSet, "manual"},
		{"the backend paused", "backend", []string{"paused"}, nil, leftHeld, ""},
		{"the backend still rolling back", "backend", []string{"rollback_started"}, nil, leftUnsure, "manual"},
		{"the backend's rollback paused", "backend", []string{"rollback_paused"}, nil, leftUnsure, ""},
		// Caddy's rollback that does not end brings the wait to its end
		// within ROLLBACK_TIMEOUT, with the backend's update under way.
		{"the backend still updating", "backend", []string{"updating"}, []string{"rollback_started"}, leftUnsure, "manual"},
	}
	for _, c := range failures {
		startedBy := c.by
		t.Run(c.name+", DEPLOY_STARTED_BY="+startedBy, func(t *testing.T) {
			t.Parallel()
			st := rollbackStage(t, "local")
			svc := "nommie-local_" + c.failing
			if c.failing != "backend" {
				st.eng.setService(svc, service{Replicas: 1, Running: 1})
			}
			st.eng.setUpdates(svc, c.states...)
			if c.caddy != nil {
				st.eng.setService("nommie-local_caddy", service{Replicas: 1, Running: 1})
				st.eng.setUpdates("nommie-local_caddy", c.caddy...)
			}
			extra := []string{"ROLLBACK_TIMEOUT=2"}
			if startedBy != "" {
				extra = append(extra, "DEPLOY_STARTED_BY="+startedBy)
			}
			res := st.deployRun("local", extra...)
			wantStoppedAtTheMainStack(t, st, "local", res)
			calls := st.eng.calls("service update")
			switch {
			case startedBy == "automatic":
				if len(calls) != 0 {
					t.Errorf("an automatic deploy ran %v; want the label left as Swarm left it", calls)
				}
				if strings.Contains(res.stderr, "held") {
					t.Errorf("stderr %q; an automatic deploy holds nothing", res.stderr)
				}
			case c.hold == labelSet:
				wantHeld(t, st, "local", res)
			case c.hold == leftHeld:
				if len(calls) != 0 {
					t.Errorf("the deploy ran %v; want a backend under way left alone", calls)
				}
				for _, want := range []string{"local is held", "deploy/scripts/resume local"} {
					if !strings.Contains(res.stderr, want) {
						t.Errorf("stderr %q; want it to hold %q", res.stderr, want)
					}
				}
			default:
				if len(calls) != 0 {
					t.Errorf("the deploy ran %v; want a backend rolling back left alone", calls)
				}
				for _, want := range []string{"may not be held", c.states[len(c.states)-1], "deploy/scripts/status local"} {
					if !strings.Contains(res.stderr, want) {
						t.Errorf("stderr %q; want it to hold %q", res.stderr, want)
					}
				}
			}
		})
	}
	t.Run("a deploy that succeeds", func(t *testing.T) {
		t.Parallel()
		st := rollbackStage(t, "local")
		if res := st.deployRun("local"); res.code != 0 {
			t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
		}
		if calls := st.eng.calls("service update"); len(calls) != 0 {
			t.Errorf("a deploy that succeeded ran %v", calls)
		}
	})
}

// In the rollback order the front end is published before the main stack:
// when the backend's update is rolled back, or still rolling back, the
// deploy says that the target's front end is published while the backends
// run the image they ran before.
func TestDeployInTheRollbackOrderSaysWhichFrontEndIsPublished(t *testing.T) {
	t.Parallel()
	const frontEnd = "the front end of " + deployTag + " is published"
	cases := []struct {
		name     string
		rollback bool   // the target is older than the running backends
		failing  string // the service whose update fails
		states   []string
		want     bool
	}{
		{"the backend rolled back", true, "backend", []string{"rollback_completed"}, true},
		{"the backend still rolling back", true, "backend", []string{"rollback_started"}, true},
		{"Caddy rolled back", true, "caddy", []string{"rollback_completed"}, false},
		{"the ordinary order", false, "backend", []string{"rollback_completed"}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			st := rollbackStage(t, "local")
			images := st.imagesOf("local", deployTag)
			target := images[0]
			running := strings.Replace(target, deployTag, "oldtag", 1)
			st.eng.set("DOCKER_HAVE", strings.Join(append(images, running), " "))
			st.eng.set("DOCKER_RUNNING_IMAGE", running+"@sha256:0000")
			runningTime, targetTime := "1700000000", "1700000100"
			if c.rollback {
				runningTime, targetTime = targetTime, runningTime
			}
			st.eng.set("DOCKER_TIMES", running+"="+runningTime+" "+target+"="+targetTime)
			svc := "nommie-local_" + c.failing
			if c.failing != "backend" {
				st.eng.setService(svc, service{Replicas: 1, Running: 1})
			}
			st.eng.setUpdates(svc, c.states...)
			res := st.deployRun("local", "ROLLBACK_TIMEOUT=2")
			if res.code != 1 {
				t.Errorf("exit %d, stderr %q; want 1", res.code, res.stderr)
			}
			said := strings.Contains(res.stderr, frontEnd) && strings.Contains(res.stderr, running)
			if said != c.want {
				t.Errorf("stderr %q: says the front end of %s is published while the backends run %s: %v, want %v",
					res.stderr, deployTag, running, said, c.want)
			}
			st.wantNoLock(t, "local")
		})
	}
}
