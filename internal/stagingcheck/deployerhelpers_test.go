//go:build staging

package stagingcheck

import (
	"bytes"
	"fmt"
	"os/exec"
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
	r, err := startDeployer(image, nil, extraEnv, command...)
	if err != nil {
		return "", err
	}
	return r.wait(limit)
}

// deployerRun is a container of the deployer's image, started and attached
// to. Killing the docker command would leave its container running, so it is
// ended by stop.
type deployerRun struct {
	name  string
	next  string // the container an `up` with a version hands over to
	out   bytes.Buffer
	ended chan struct{}
	err   error // set once ended is closed
}

// startDeployer starts the deployer's image with a command and does not wait
// for it. flags are further flags of `docker run`.
func startDeployer(image string, flags, extraEnv []string, command ...string) (*deployerRun, error) {
	suffix, err := randomHex(4)
	if err != nil {
		return nil, err
	}
	r := &deployerRun{name: "nommie-check-deployer-" + suffix, ended: make(chan struct{})}
	if len(command) > 2 && command[0] == "up" {
		r.next = "nommie-" + command[1] + "-up"
	}
	flags = append([]string{"--rm", "--name", r.name}, flags...)
	cmd := exec.Command("docker", deployerArgsFor(image, flags, extraEnv, command...)...)
	cmd.Stdout, cmd.Stderr = &r.out, &r.out
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	go func() {
		r.err = cmd.Wait()
		close(r.ended)
	}()
	return r, nil
}

// wait returns what the container printed and how it ended. One that has not
// ended within the limit is stopped, and that is the error.
func (r *deployerRun) wait(limit time.Duration) (string, error) {
	select {
	case <-r.ended:
		return r.out.String(), r.err
	case <-time.After(limit):
		if err := r.stop(); err != nil {
			return "", fmt.Errorf("the deployer passed its limit of %s: %w", limit, err)
		}
		return r.out.String(), fmt.Errorf("the deployer passed its limit of %s and was stopped", limit)
	}
}

// stop ends the container, if it still runs, and the one it handed over to.
// Each has 30 seconds to release the deploy's lock before Docker kills it. The
// container may not have been made yet, so the stop is repeated.
func (r *deployerRun) stop() error {
	select {
	case <-r.ended:
		return nil
	default:
	}
	var out string
	var err error
	for deadline := time.Now().Add(time.Minute); ; {
		out, err = docker(time.Minute, "stop", "-t", "30", r.name)
		if r.next != "" {
			// Usually gone by now: the first passes the signal on and waits.
			_, _ = docker(time.Minute, "stop", "-t", "30", r.next)
		}
		select {
		case <-r.ended:
			return nil
		case <-time.After(200 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("stopping the container %s: %v\n%s", r.name, err, out)
		}
	}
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

// startDeploy starts a deploy of local staging, on the tag the backend runs
// and with two backends, and does not wait for it. It is stopped when the test
// ends, if it still runs.
func startDeploy(t *testing.T, extraEnv ...string) *deployerRun {
	t.Helper()
	r, err := startDeployer(deployerImage(t), nil, extraEnv, "up", "local")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := r.stop(); err != nil {
			t.Error(err)
		}
	})
	return r
}
