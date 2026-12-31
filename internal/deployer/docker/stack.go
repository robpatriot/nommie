package docker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

func fileArgs(files []string) []string {
	var args []string
	for _, file := range files {
		args = append(args, "-c", file)
	}
	return args
}

// RenderStack renders the files of a stack with the variables given, each as
// NAME=value, and says only whether they render.
func (c *Client) RenderStack(ctx context.Context, vars []string, files ...string) error {
	_, err := c.invoke(ctx, invocation{
		command: "docker stack config", vars: vars, args: append([]string{"stack", "config"}, fileArgs(files)...),
	})
	return err
}

// DeployStack deploys the files of a stack, and does not wait for what comes
// of it. With prune, a service of the stack that the files do not name goes.
//
// No image's name is resolved: that would add a digest to it, and a service is
// replaced whenever its image's name changes, so every one would be whenever a
// registry could not be reached.
func (c *Client) DeployStack(ctx context.Context, vars []string, stack string, prune bool, files ...string) error {
	const command = "docker stack deploy"
	if ctx.Err() != nil {
		return fmt.Errorf("%s: %w", command, context.Cause(ctx))
	}
	args := []string{"stack", "deploy", "--resolve-image", "never", "--quiet", "--detach=true"}
	if prune {
		args = append(args, "--prune")
	}
	_, err := c.invoke(context.WithoutCancel(ctx), invocation{
		command: command, vars: vars, args: append(append(args, fileArgs(files)...), stack),
	})
	return err
}

// Stacks lists the names of the stacks.
func (c *Client) Stacks(ctx context.Context) ([]string, error) {
	out, err := c.run(ctx, "docker stack ls", nil, "stack", "ls", "--format", "{{.Name}}")
	return lines(out), err
}

// RemoveStack begins the removal of a stack, which goes on after it returns.
func (c *Client) RemoveStack(ctx context.Context, name string) error {
	_, err := c.change(ctx, "docker stack rm", nil, "stack", "rm", name)
	return err
}

// HasNetwork says whether there is a network of this name.
func (c *Client) HasNetwork(ctx context.Context, name string) (bool, error) {
	out, err := c.run(ctx, "docker network ls", nil, "network", "ls", "--filter", "name="+name, "--format", "{{.Name}}")
	return slices.Contains(lines(out), name), err
}

// NetworkRanges are the address ranges of a network that exists. Swarm may
// give it one only some time after it was made.
func (c *Client) NetworkRanges(ctx context.Context, name string) ([]string, error) {
	var inspected struct {
		IPAM struct{ Config []struct{ Subnet string } }
	}
	if err := c.inspect(ctx, "network", name, &inspected); err != nil {
		return nil, err
	}
	var ranges []string
	for _, config := range inspected.IPAM.Config {
		if config.Subnet != "" {
			ranges = append(ranges, config.Subnet)
		}
	}
	return ranges, nil
}

// CreateNetwork makes an overlay network that belongs to a stack: the label is
// the one `docker stack deploy` gives what it makes, so removing the stack
// removes the network.
func (c *Client) CreateNetwork(ctx context.Context, name, stack string) error {
	_, err := c.change(ctx, "docker network create", nil,
		"network", "create", "--driver", "overlay", "--label", "com.docker.stack.namespace="+stack, name)
	return err
}

// RemoveNetwork removes a network that nothing uses.
func (c *Client) RemoveNetwork(ctx context.Context, name string) error {
	_, err := c.change(ctx, "docker network rm", nil, "network", "rm", name)
	return err
}

// Task is one task of a service.
type Task struct {
	ID string
	// State is where it stands, such as running or failed, since Since by the
	// daemon's clock, and Err what stopped it.
	State string
	Since time.Time
	Err   string
	// JobRun is the number of the job's run it belongs to.
	JobRun int
}

// Tasks reads the tasks of a service, those of a job's older runs included.
func (c *Client) Tasks(ctx context.Context, service string) ([]Task, error) {
	return c.tasks(ctx, service)
}

// CurrentTasks reads the tasks of a service's current definition that Swarm
// wants running. The filter _up-to-date is undocumented, and is the one
// Docker's own wait uses; a daemon that does not know it answers with an error.
func (c *Client) CurrentTasks(ctx context.Context, service string) ([]Task, error) {
	return c.tasks(ctx, service, "--filter", "_up-to-date=true", "--filter", "desired-state=running")
}

func (c *Client) tasks(ctx context.Context, service string, filters ...string) ([]Task, error) {
	args := append([]string{"service", "ps", "-q", "--no-trunc"}, filters...)
	out, err := c.run(ctx, "docker service ps", nil, append(args, service)...)
	ids := lines(out)
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	const command = "docker inspect"
	out, err = c.run(ctx, command, nil, append([]string{"inspect", "--type", "task", "--format", "{{json .}}"}, ids...)...)
	// A task may go between the two questions. The others are printed all the
	// same, and a caller that waits asks again.
	if failed := (*Error)(nil); err != nil && !errors.As(err, &failed) {
		return nil, err
	}
	var tasks []Task
	for _, line := range lines(out) {
		var inspected struct {
			ID     string
			Status struct {
				State, Err string
				Timestamp  time.Time
			}
			JobIteration struct{ Index int }
		}
		if err := json.Unmarshal([]byte(line), &inspected); err != nil {
			return nil, fmt.Errorf("reading the answer of %s: %w", command, err)
		}
		tasks = append(tasks, Task{
			ID: inspected.ID, State: inspected.Status.State, Since: inspected.Status.Timestamp,
			Err: inspected.Status.Err, JobRun: inspected.JobIteration.Index,
		})
	}
	return tasks, nil
}

// TaskContainer finds the container of a task on the daemon's host. A task
// that Swarm could not start may have none.
func (c *Client) TaskContainer(ctx context.Context, task string) (id string, found bool, err error) {
	out, err := c.run(ctx, "docker ps", nil,
		"ps", "--all", "--quiet", "--filter", "label=com.docker.swarm.task.id="+task)
	id, _, _ = strings.Cut(strings.TrimSpace(out), "\n")
	return id, id != "", err
}

// Now is the time by the daemon's clock, which the times of its tasks are by.
func (c *Client) Now(ctx context.Context) (time.Time, error) {
	const command = "docker info"
	out, err := c.run(ctx, command, nil, "info", "--format", "{{.SystemTime}}")
	if err != nil {
		return time.Time{}, err
	}
	now, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(out))
	if err != nil {
		return time.Time{}, fmt.Errorf("reading the answer of %s: %w", command, err)
	}
	return now, nil
}
