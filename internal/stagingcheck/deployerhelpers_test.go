//go:build staging

package stagingcheck

import (
	"bytes"
	"context"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	dockerSocket = "/var/run/docker.sock"
	holdLabel    = "nommie.started-by"
	versionLabel = "nommie.version"
)

// deployerImage is the deployer's image of the tag the backend runs.
func deployerImage(t *testing.T) string { return "nommie-deployer:" + backendTag(t) }

// deployerArgs are the arguments of `docker run` for the deployer's image with
// the host's socket, as the deployer is started by hand.
func deployerArgs(t *testing.T, flags []string, extraEnv []string, command ...string) []string {
	t.Helper()
	return deployerArgsFor(deployerImage(t), flags, extraEnv, command...)
}

// deployerArgsFor is deployerArgs for the deployer's image under another
// name.
func deployerArgsFor(image string, flags []string, extraEnv []string, command ...string) []string {
	args := []string{"run"}
	args = append(args, flags...)
	args = append(args, "-v", dockerSocket+":"+dockerSocket, "-e", "BACKEND_REPLICAS=2")
	for _, e := range extraEnv {
		args = append(args, "-e", e)
	}
	args = append(args, image)
	return append(args, command...)
}

// runDeployer runs the deployer's container to its end with a command, and
// returns what it printed.
func runDeployer(t *testing.T, limit time.Duration, extraEnv []string, command ...string) (string, error) {
	t.Helper()
	return runDeployerAs(deployerImage(t), limit, extraEnv, command...)
}

// runDeployerAs is runDeployer with the deployer's image started under
// another name.
func runDeployerAs(image string, limit time.Duration, extraEnv []string, command ...string) (string, error) {
	return docker(limit, deployerArgsFor(image, []string{"--rm"}, extraEnv, command...)...)
}

// configExists says whether a config of exactly this name is in the swarm.
func configExists(t *testing.T, name string) bool {
	t.Helper()
	out := mustDocker(t, "config", "ls", "--filter", "name="+name, "--format", "{{.Name}}")
	return slices.Contains(strings.Fields(out), name)
}

func lockConfig(environment string) string { return "nommie-" + environment + "_deploy-lock" }

// waitForConfig waits, within the limit, until a config is in the swarm.
func waitForConfig(t *testing.T, name string, limit time.Duration) {
	t.Helper()
	deadline := time.Now().Add(limit)
	for !configExists(t, name) {
		if time.Now().After(deadline) {
			t.Fatalf("the config %s did not appear within %s", name, limit)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func requireNoConfig(t *testing.T, name, when string) {
	t.Helper()
	if configExists(t, name) {
		t.Errorf("the config %s is in the swarm %s", name, when)
	}
}

// holdOf is the value of the label of the backend service that says who
// started the last deploy.
func holdOf(t *testing.T) string {
	t.Helper()
	return strings.TrimSpace(mustDocker(t, "service", "inspect", backendService,
		"--format", `{{index .Spec.Labels "`+holdLabel+`"}}`))
}

// versionOf is the value of the label of the backend service that says
// which version the last deploy was started as.
func versionOf(t *testing.T) string {
	t.Helper()
	return strings.TrimSpace(mustDocker(t, "service", "inspect", backendService,
		"--format", `{{index .Spec.Labels "`+versionLabel+`"}}`))
}

// stackServices are the long-running services of local staging.
var stackServices = []string{postgresService, backendService, caddyService, fakeIDPService}

// tasksOfStack lists the tasks, current and past, of each long-running
// service, sorted.
func tasksOfStack(t *testing.T) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	for _, service := range stackServices {
		tasks := serviceTasks(t, service)
		slices.Sort(tasks)
		out[service] = tasks
	}
	return out
}

func requireSameTasks(t *testing.T, before, after map[string][]string, what string) {
	t.Helper()
	for service, tasks := range before {
		if !slices.Equal(tasks, after[service]) {
			t.Errorf("%s replaced tasks of %s:\nbefore %v\nafter  %v", what, service, tasks, after[service])
		}
	}
}

// runningDeploy is a deploy started in the background.
type runningDeploy struct {
	out    *bytes.Buffer
	done   chan error
	cancel context.CancelFunc
}

// startDeploy starts deploy/scripts/deploy local, as up does, with the tag
// the backend runs and two backends, and does not wait for it.
func startDeploy(t *testing.T, extraEnv ...string) *runningDeploy {
	t.Helper()
	tag := backendTag(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	cmd := exec.CommandContext(ctx, filepath.Join(repoRoot(t), "deploy", "scripts", "deploy"), "local")
	cmd.Dir = repoRoot(t)
	cmd.Env = append(cmd.Environ(), "IMAGE_TAG="+tag, "BACKEND_REPLICAS=2")
	cmd.Env = append(cmd.Env, extraEnv...)
	cmd.WaitDelay = 5 * time.Second
	r := &runningDeploy{out: new(bytes.Buffer), done: make(chan error, 1), cancel: cancel}
	cmd.Stdout, cmd.Stderr = r.out, r.out
	if err := cmd.Start(); err != nil {
		cancel()
		t.Fatal(err)
	}
	go func() { r.done <- cmd.Wait() }()
	t.Cleanup(func() {
		cancel()
		if err := <-r.done; err != nil {
			t.Logf("the deploy started in the background ended with %v", err)
		}
	})
	return r
}

// wait waits for the deploy to end, and returns its output and result.
func (r *runningDeploy) wait() (string, error) {
	err := <-r.done
	r.done <- err
	return r.out.String(), err
}
