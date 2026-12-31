// Package docker runs the docker command, and is the one package that does.
// Each method asks one question or makes one change. An answer of "not there"
// is never taken from a lookup that failed, since an inspection fails alike
// for a thing that is not there and for a Docker that cannot be asked: what
// may be absent is listed, and compared in full, since Docker's filter by name
// matches a prefix.
//
// A question ends when its context does, and so do a pull, a container run to
// its end and a removal by force. Any other change is not begun once its context
// has ended, and once begun is never cut off: it runs to its end, so that a
// lock is not released while Docker still works.
//
// What ends a command with its context is KILL, but for ComposeUp, ComposeDown
// and RunAttached, which hold no lock and are asked by TERM first: Compose then
// stops in order, and `docker run` passes the signal on to its container, which
// a KILL would leave running.
package docker

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Client runs the docker command.
type Client struct{ environ []string }

// New makes a client whose commands run with this environment, which says
// where Docker is.
func New(environ []string) *Client { return &Client{environ} }

// Error is a docker command that failed.
type Error struct {
	// Command is what was run, without its arguments' values.
	Command string
	Code    int
	// Message is what it printed on standard error, as it was printed.
	Message string
}

func (e *Error) Error() string {
	message := strings.Join(strings.Fields(e.Message), " ")
	if message == "" {
		message = fmt.Sprintf("exit code %d", e.Code)
	}
	return e.Command + ": " + message
}

// run runs `docker args...` and gives what it printed on standard output.
// command names it in an error.
func (c *Client) run(ctx context.Context, command string, stdin io.Reader, args ...string) (string, error) {
	return c.invoke(ctx, invocation{command: command, stdin: stdin, args: args})
}

// invocation is one run of the docker command.
type invocation struct {
	// command names it in an error.
	command string
	args    []string
	// vars are NAME=value settings beside the client's own, in whose place
	// they come.
	vars  []string
	stdin io.Reader
	// stdout and stderr are given what it prints as it comes, when they are
	// set. An error then holds no message, and no output is returned.
	stdout, stderr io.Writer
	// dir is the folder it runs in, this program's own when empty.
	dir string
	// endedBy is the signal that ends it when its context does, KILL when
	// unset. After any other, it is killed if it is still there after endLimit.
	endedBy syscall.Signal
}

// endLimit is how long a command has to end after a signal that asks it to.
const endLimit = 10 * time.Second

func (c *Client) invoke(ctx context.Context, in invocation) (string, error) {
	var out, errOut bytes.Buffer
	if in.stdout == nil {
		in.stdout = &out
	}
	if in.stderr == nil {
		in.stderr = &errOut
	}
	cmd := exec.CommandContext(ctx, "docker", in.args...)
	cmd.Env = slices.Concat(c.environ, in.vars)
	cmd.Dir = in.dir
	cmd.Stdin, cmd.Stdout, cmd.Stderr = in.stdin, in.stdout, in.stderr
	// In a process group of its own, so that Ctrl-C reaches this program and
	// not the call in hand, and a question given up takes its children along.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	kill := func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.Cancel = kill
	cmd.WaitDelay = time.Second
	if in.endedBy != 0 {
		var late *time.Timer
		cmd.Cancel = func() error {
			// The whole group: WaitDelay alone would kill the docker command
			// and leave the plugin it started.
			late = time.AfterFunc(endLimit, func() { _ = kill() })
			return syscall.Kill(-cmd.Process.Pid, in.endedBy)
		}
		cmd.WaitDelay += endLimit
		defer func() {
			if late != nil {
				late.Stop()
			}
		}()
	}
	err := cmd.Run()
	if err == nil {
		return out.String(), nil
	}
	if ctx.Err() != nil {
		return "", fmt.Errorf("%s: %w", in.command, context.Cause(ctx))
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return out.String(), &Error{Command: in.command, Code: exit.ExitCode(), Message: errOut.String()}
	}
	return "", fmt.Errorf("%s: %w", in.command, err)
}

// change runs a command that changes something, to its end.
func (c *Client) change(ctx context.Context, command string, stdin io.Reader, args ...string) (string, error) {
	if ctx.Err() != nil {
		return "", fmt.Errorf("%s: %w", command, context.Cause(ctx))
	}
	return c.run(context.WithoutCancel(ctx), command, stdin, args...)
}

// inspect reads one thing's JSON into out.
func (c *Client) inspect(ctx context.Context, kind, name string, out any) error {
	command := "docker " + kind + " inspect"
	body, err := c.run(ctx, command, nil, kind, "inspect", name, "--format", "{{json .}}")
	if err != nil {
		return err
	}
	if err := json.Unmarshal([]byte(body), out); err != nil {
		return fmt.Errorf("reading the answer of %s: %w", command, err)
	}
	return nil
}

func lines(text string) []string {
	return strings.FieldsFunc(text, func(r rune) bool { return r == '\n' })
}

// Config is a config of the swarm.
type Config struct {
	ID   string
	Data []byte
}

// ConfigID finds a config by its name.
func (c *Client) ConfigID(ctx context.Context, name string) (id string, found bool, err error) {
	out, err := c.run(ctx, "docker config ls", nil,
		"config", "ls", "--filter", "name="+name, "--format", "{{.ID}} {{.Name}}")
	if err != nil {
		return "", false, err
	}
	for _, line := range lines(out) {
		if id, listed, _ := strings.Cut(line, " "); listed == name {
			return id, true, nil
		}
	}
	return "", false, nil
}

// Config reads a config by its name.
func (c *Client) Config(ctx context.Context, name string) (config Config, found bool, err error) {
	id, found, err := c.ConfigID(ctx, name)
	if err != nil || !found {
		return Config{}, false, err
	}
	// Its data is base64 in the JSON, which decodes by itself.
	var inspected struct{ Spec struct{ Data []byte } }
	if err := c.inspect(ctx, "config", id, &inspected); err != nil {
		return Config{}, false, err
	}
	return Config{ID: id, Data: inspected.Spec.Data}, true, nil
}

// CreateConfig makes a config and gives its id. The swarm refuses a second
// one of a name.
func (c *Client) CreateConfig(ctx context.Context, name string, data []byte) (id string, err error) {
	out, err := c.change(ctx, "docker config create", bytes.NewReader(data), "config", "create", name, "-")
	return strings.TrimSpace(out), err
}

// RemoveConfig removes the config with this id.
func (c *Client) RemoveConfig(ctx context.Context, id string) error {
	_, err := c.change(ctx, "docker config rm", nil, "config", "rm", id)
	return err
}

// Secrets lists the names of the swarm's secrets.
func (c *Client) Secrets(ctx context.Context) ([]string, error) {
	out, err := c.run(ctx, "docker secret ls", nil, "secret", "ls", "--format", "{{.Name}}")
	return lines(out), err
}

// Replicas are how many tasks a service runs and how many it wants.
type Replicas struct{ Running, Wanted int }

// Services lists the services whose names begin with prefix.
func (c *Client) Services(ctx context.Context, prefix string) (map[string]Replicas, error) {
	const command = "docker service ls"
	out, err := c.run(ctx, command, nil,
		"service", "ls", "--filter", "name="+prefix, "--format", "{{.Name}} {{.Replicas}}")
	if err != nil {
		return nil, err
	}
	services := map[string]Replicas{}
	for _, line := range lines(out) {
		// "1/2", and after it a limit for each node when there is one.
		fields := strings.Fields(line)
		if len(fields) < 2 {
			return nil, fmt.Errorf("reading the answer of %s: %q", command, line)
		}
		running, wanted, _ := strings.Cut(fields[1], "/")
		r, errRunning := strconv.Atoi(running)
		w, errWanted := strconv.Atoi(wanted)
		if err := errors.Join(errRunning, errWanted); err != nil {
			return nil, fmt.Errorf("reading the answer of %s: %w", command, err)
		}
		services[fields[0]] = Replicas{r, w}
	}
	return services, nil
}

// Service is the definition of a service.
type Service struct {
	Labels map[string]string
	// Image may end in a digest.
	Image string
	// Env holds NAME=value.
	Env []string
	// Replicas is nil for a service that runs one task on each node.
	Replicas *int
	// UpdateState is where Swarm stands with the service's last update, such
	// as updating or completed, and empty when it has had none.
	UpdateState string
	// UpdateMessage is what Swarm says of that update.
	UpdateMessage string
	// JobRun is the number of a job's last run.
	JobRun int
}

// Service reads a service that exists.
func (c *Client) Service(ctx context.Context, name string) (Service, error) {
	var inspected struct {
		Spec struct {
			Labels       map[string]string
			TaskTemplate struct {
				ContainerSpec struct {
					Image string
					Env   []string
				}
			}
			Mode struct {
				Replicated struct{ Replicas *int }
			}
		}
		UpdateStatus struct{ State, Message string }
		JobStatus    struct{ JobIteration struct{ Index int } }
	}
	if err := c.inspect(ctx, "service", name, &inspected); err != nil {
		return Service{}, err
	}
	spec := inspected.Spec
	return Service{
		Labels: spec.Labels, Replicas: spec.Mode.Replicated.Replicas,
		Image: spec.TaskTemplate.ContainerSpec.Image, Env: spec.TaskTemplate.ContainerSpec.Env,
		UpdateState: inspected.UpdateStatus.State, UpdateMessage: inspected.UpdateStatus.Message,
		JobRun: inspected.JobStatus.JobIteration.Index,
	}, nil
}

// SetServiceLabels sets labels of a service and removes others, in one update.
// Labels belong to the service and not to its tasks, so none is replaced.
func (c *Client) SetServiceLabels(ctx context.Context, service string, set map[string]string, remove ...string) error {
	args := []string{"service", "update", "--detach", "--quiet"}
	for _, label := range slices.Sorted(maps.Keys(set)) {
		args = append(args, "--label-add", label+"="+set[label])
	}
	for _, label := range remove {
		args = append(args, "--label-rm", label)
	}
	_, err := c.change(ctx, "docker service update", nil, append(args, service)...)
	return err
}

// Container is a container, running or not.
type Container struct {
	Status   string
	ExitCode int
	Labels   map[string]string
}

// Container reads a container by its name.
func (c *Client) Container(ctx context.Context, name string) (container Container, found bool, err error) {
	// The filter matches any part of a name.
	out, err := c.run(ctx, "docker ps", nil, "ps", "--all", "--filter", "name="+name, "--format", "{{.Names}}")
	if err != nil || !slices.Contains(lines(out), name) {
		return Container{}, false, err
	}
	var inspected struct {
		State struct {
			Status   string
			ExitCode int
		}
		Config struct{ Labels map[string]string }
	}
	if err := c.inspect(ctx, "container", name, &inspected); err != nil {
		return Container{}, false, err
	}
	return Container{inspected.State.Status, inspected.State.ExitCode, inspected.Config.Labels}, true, nil
}

// Run runs a container to its end, with these arguments of `docker run`, and
// gives what it printed on standard output, also when it fails: an *Error then
// holds its exit code and standard error. It ends when ctx does. That ends the
// command alone and leaves the container running, for the caller to remove.
func (c *Client) Run(ctx context.Context, args ...string) (string, error) {
	return c.run(ctx, "docker run", nil, append([]string{"run"}, args...)...)
}

// RunTo runs a container as Run does, and passes on what it prints as it
// comes. An *Error holds its exit code alone.
func (c *Client) RunTo(ctx context.Context, stdout, stderr io.Writer, args ...string) error {
	_, err := c.invoke(ctx, invocation{
		command: "docker run", args: append([]string{"run"}, args...), stdout: stdout, stderr: stderr,
	})
	return err
}

// RunAttached runs a container as RunTo does, but one that is gone when the
// command has ended, also when ctx ended it. It is removed by name: a signal
// that comes while it is being made is passed on to nothing, and
// `docker run --rm` then leaves it behind, or running.
func (c *Client) RunAttached(ctx context.Context, stdout, stderr io.Writer, args ...string) error {
	name := "nommie-run-" + strings.ToLower(rand.Text())
	_, err := c.invoke(ctx, invocation{
		command: "docker run", args: append([]string{"run", "--rm", "--name", name}, args...),
		stdout: stdout, stderr: stderr, endedBy: syscall.SIGTERM,
	})
	if ctx.Err() == nil {
		return err
	}
	limited, cancel := context.WithTimeout(context.WithoutCancel(ctx), endLimit)
	defer cancel()
	if left := c.removeLeft(limited, name); left != nil {
		_, _ = fmt.Fprintf(stderr, "the container %s may be left: %v\n", name, left)
	}
	return err
}

// removeLeft removes the container of a `docker run` that has ended, if there
// is one. One that runs is there at the first look, since only the command that
// ended could start it. One still being made may come a moment later.
func (c *Client) removeLeft(ctx context.Context, name string) error {
	for range 5 {
		out, err := c.run(ctx, "docker ps", nil, "ps", "--all", "--quiet", "--filter", "name="+name)
		if err != nil {
			return err
		}
		if strings.TrimSpace(out) != "" {
			return c.RemoveByForce(ctx, name)
		}
		time.Sleep(200 * time.Millisecond)
	}
	return nil
}

// Signal sends a signal, such as TERM, to a running container.
func (c *Client) Signal(ctx context.Context, container, signal string) error {
	_, err := c.run(ctx, "docker kill", nil, "kill", "--signal", signal, container)
	return err
}

// ContainerImage is the name of the image a container was started under.
func (c *Client) ContainerImage(ctx context.Context, container string) (string, error) {
	out, err := c.run(ctx, "docker container inspect", nil,
		"container", "inspect", "--format", "{{.Config.Image}}", container)
	return strings.TrimSpace(out), err
}

// Logs passes on the log of a container, running or not, both its outputs to
// one writer. It ends when ctx does.
func (c *Client) Logs(ctx context.Context, container string, to io.Writer) error {
	_, err := c.invoke(ctx, invocation{
		command: "docker logs", args: []string{"logs", container}, stdout: to, stderr: to,
	})
	return err
}

// Create makes a container, with these arguments of `docker create`.
func (c *Client) Create(ctx context.Context, args ...string) error {
	_, err := c.change(ctx, "docker create", nil, append([]string{"create"}, args...)...)
	return err
}

// Start starts a container that was created.
func (c *Client) Start(ctx context.Context, name string) error {
	_, err := c.change(ctx, "docker start", nil, "start", name)
	return err
}

// Remove removes a container that does not run.
func (c *Client) Remove(ctx context.Context, name string) error {
	_, err := c.change(ctx, "docker rm", nil, "rm", name)
	return err
}

// RemoveByForce removes a container, running or not. Unlike other changes it
// ends when ctx does, so that a caller about to be killed can give it a time.
func (c *Client) RemoveByForce(ctx context.Context, name string) error {
	_, err := c.run(ctx, "docker rm", nil, "rm", "--force", name)
	return err
}

// RunningContainers lists the ids of a service's running containers on the
// daemon's host.
func (c *Client) RunningContainers(ctx context.Context, service string) ([]string, error) {
	out, err := c.run(ctx, "docker ps", nil, "ps", "-q",
		"--filter", "label=com.docker.swarm.service.name="+service, "--filter", "status=running")
	return strings.Fields(out), err
}

// Pull brings an image to the host. It ends when ctx does.
func (c *Client) Pull(ctx context.Context, image string) error {
	_, err := c.run(ctx, "docker pull", nil, "pull", "--quiet", image)
	return err
}

// HasImage says whether the host holds an image of this name and tag.
func (c *Client) HasImage(ctx context.Context, image string) (bool, error) {
	out, err := c.run(ctx, "docker image ls", nil, "image", "ls", image, "--format", "{{.Repository}}:{{.Tag}}")
	return slices.Contains(lines(out), image), err
}

// TagImage gives an image on the host another name.
func (c *Client) TagImage(ctx context.Context, image, name string) error {
	_, err := c.change(ctx, "docker image tag", nil, "image", "tag", image, name)
	return err
}

// ImageLabels reads the labels of an image on the host.
func (c *Client) ImageLabels(ctx context.Context, image string) (map[string]string, error) {
	const command = "docker image inspect"
	out, err := c.run(ctx, command, nil, "image", "inspect", image, "--format", "{{json .Config.Labels}}")
	if err != nil {
		return nil, err
	}
	var labels map[string]string
	if err := json.Unmarshal([]byte(out), &labels); err != nil {
		return nil, fmt.Errorf("reading the answer of %s: %w", command, err)
	}
	return labels, nil
}

// Exec runs a command in a container, with stdin as its standard input, and
// gives what it printed on standard output. It ends when ctx does; a caller
// whose command changes something passes one that only a time limit ends.
func (c *Client) Exec(ctx context.Context, container, stdin string, command ...string) (string, error) {
	return c.run(ctx, command[0], strings.NewReader(stdin), append([]string{"exec", "-i", container}, command...)...)
}

// ExecAsRoot is Exec as the user root, whichever user the container runs as.
func (c *Client) ExecAsRoot(ctx context.Context, container, stdin string, command ...string) (string, error) {
	return c.run(ctx, command[0], strings.NewReader(stdin), append([]string{"exec", "-i", "-u", "0", container}, command...)...)
}
