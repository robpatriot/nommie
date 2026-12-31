package docker

import (
	"context"
	"io"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// The labels by which Compose marks a container with its project and its
// service.
const (
	projectLabel = "com.docker.compose.project"
	serviceLabel = "com.docker.compose.service"
)

// ComposeUp starts a Compose project from its file, or updates it to the file,
// with the variables given, each as NAME=value. It waits until every container
// is healthy, for at most limit, and removes the containers of services that
// the file does not hold. A signal leaves what it has made, for the next one to
// go on from.
func (c *Client) ComposeUp(ctx context.Context, vars []string, project, file string, limit time.Duration, stdout, stderr io.Writer) error {
	_, err := c.invoke(ctx, invocation{
		command: "docker compose up", vars: vars, stdout: stdout, stderr: stderr, endedBy: syscall.SIGTERM,
		args: []string{
			"compose", "--progress", "quiet", "--project-name", project, "--file", file,
			"up", "--detach", "--wait", "--wait-timeout", strconv.Itoa(int(limit.Seconds())), "--remove-orphans",
		},
	})
	return err
}

// ComposeDown removes the containers and networks of a Compose project, and
// keeps its volumes. It goes by the project's name alone, so that all of it
// goes, whichever version of the file started it.
func (c *Client) ComposeDown(ctx context.Context, project string, stdout, stderr io.Writer) error {
	_, err := c.invoke(ctx, invocation{
		command: "docker compose down", stdout: stdout, stderr: stderr, endedBy: syscall.SIGTERM,
		// Compose given no file looks for one in its folder and those above it.
		dir:  "/",
		args: []string{"compose", "--progress", "quiet", "--project-name", project, "down"},
	})
	return err
}

// ProjectContainers lists the ids of the containers of a Compose project,
// running or not, the newest first.
func (c *Client) ProjectContainers(ctx context.Context, project string) ([]string, error) {
	out, err := c.run(ctx, "docker ps", nil, "ps", "--quiet", "--all", "--filter", "label="+projectLabel+"="+project)
	return strings.Fields(out), err
}

// RunningServiceContainers lists the ids of the running containers of one
// service of a Compose project, the newest first.
func (c *Client) RunningServiceContainers(ctx context.Context, project, service string) ([]string, error) {
	out, err := c.run(ctx, "docker ps", nil, "ps", "--quiet",
		"--filter", "label="+projectLabel+"="+project, "--filter", "label="+serviceLabel+"="+service)
	return strings.Fields(out), err
}

// ServiceContainer is a container of a Compose project.
type ServiceContainer struct {
	Service string
	// Status is such as running or exited.
	Status string
	// Health is such as healthy or starting, and empty for a container with
	// no health check.
	Health string
}

// ServiceContainer reads a container of a Compose project by its id.
func (c *Client) ServiceContainer(ctx context.Context, id string) (ServiceContainer, error) {
	var inspected struct {
		State struct {
			Status string
			Health struct{ Status string }
		}
		Config struct{ Labels map[string]string }
	}
	if err := c.inspect(ctx, "container", id, &inspected); err != nil {
		return ServiceContainer{}, err
	}
	return ServiceContainer{
		Service: inspected.Config.Labels[serviceLabel],
		Status:  inspected.State.Status, Health: inspected.State.Health.Status,
	}, nil
}

// LogEnd passes on the last lines of a container's log, both its outputs to one
// writer. It ends when ctx does.
func (c *Client) LogEnd(ctx context.Context, container string, count int, to io.Writer) error {
	_, err := c.invoke(ctx, invocation{
		command: "docker logs", args: []string{"logs", "--tail", strconv.Itoa(count), container}, stdout: to, stderr: to,
	})
	return err
}
