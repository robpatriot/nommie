package deploy

import (
	"context"
	"fmt"
	"time"

	"github.com/robpatriot/nommie/internal/deployer/docker"
)

// logLimit is how long each question about a job's log is given, because the
// deploy holds the lock.
const logLimit = 10 * time.Second

// job deploys a job's stack, which runs the job again, and waits for that run's
// task to finish. Waiting with `--detach=false` never returns when a job fails.
func (d *Deploy) job(ctx context.Context, name string) error {
	stack := d.env.Stack() + "-" + name
	service := stack + "_" + name
	d.log("running %s", name)
	if err := d.docker.DeployStack(ctx, d.environ(), stack, true, d.jobFiles(name)...); err != nil {
		return err
	}
	job, err := d.docker.Service(ctx, service)
	if err != nil {
		return err
	}
	var ended docker.Task
	over, err := wait(ctx, stepLimit, func() (bool, error) {
		tasks, err := d.docker.Tasks(ctx, service)
		for _, task := range tasks {
			// Older runs stay listed.
			if task.JobRun == job.JobRun && isOver(task.State) {
				ended = task
				return true, err
			}
		}
		return false, err
	})
	switch {
	case err != nil:
		return err
	case !over:
		return fmt.Errorf("%s did not finish within %s", name, stepLimit)
	case ended.State != "complete":
		d.log("%s %s: %s", name, ended.State, ended.Err)
		d.taskLog(ctx, ended.ID)
		return errSaid
	}
	d.log("%s complete", name)
	return nil
}

func isOver(state string) bool {
	switch state {
	case "complete", "failed", "rejected", "shutdown", "orphaned":
		return true
	}
	return false
}

// taskLog passes on a task's log, read from its container, which has stopped:
// docker service logs can stop partway without an error, and lose the line that
// says what failed.
func (d *Deploy) taskLog(ctx context.Context, task string) {
	within := func() (context.Context, context.CancelFunc) { return context.WithTimeout(ctx, logLimit) }
	asked, cancel := within()
	defer cancel()
	container, found, err := d.docker.TaskContainer(asked, task)
	switch {
	case err != nil:
		d.log("the containers cannot be listed, so the task's log is not shown: %v", err)
		return
	case !found:
		d.log("the task has no container, so it has no log")
		return
	}
	read, cancelRead := within()
	defer cancelRead()
	if err := d.docker.Logs(read, container, d.Log); err != nil {
		d.log("the log of container %s may be incomplete: %v", container, err)
	}
}
