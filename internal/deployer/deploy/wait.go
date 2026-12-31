package deploy

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/robpatriot/nommie/internal/deployer/docker"
)

// wait asks done again and again until it says so, or limit has passed, when it
// gives false. An error of done's, or the end of ctx, ends it.
func wait(ctx context.Context, limit time.Duration, done func() (bool, error)) (bool, error) {
	deadline := time.Now().Add(limit)
	for {
		if ok, err := done(); ok || err != nil {
			return ok && err == nil, err
		}
		if !time.Now().Before(deadline) {
			return false, nil
		}
		if err := pause(ctx); err != nil {
			return false, err
		}
	}
}

// pause waits for the time between two questions.
func pause(ctx context.Context) error {
	timer := time.NewTimer(between)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return context.Cause(ctx)
	}
}

// stableFor is how long a task must have been running to count as settled.
// Swarm watches a new task this long, but only during an update: a first deploy,
// whose services were created before the migration, and a deploy of the same
// images again start none, and a task that crashes a few seconds after it starts
// would otherwise count. Five seconds is Swarm's own monitoring period.
const stableFor = 5 * time.Second

// standing is where one service stands.
type standing struct {
	service         string
	wanted, settled int
	// state and message are of its last update.
	state, message string
}

// round is what one look at the services came to.
type round struct {
	// waiting are those not converged, with their numbers, and stopped those
	// whose update or rollback stopped in another state than an end, with
	// Swarm's message.
	waiting, stopped []string
	// rollingBack and rolledBack are names.
	rollingBack, rolledBack []string
	// failed says that the wait ended with an update that failed, or without an
	// end.
	failed bool
}

func judge(services []standing) round {
	var r round
	for _, s := range services {
		numbers := fmt.Sprintf("%s (%d/%d", s.service, s.settled, s.wanted)
		switch s.state {
		case "", "completed":
			if s.settled != s.wanted {
				r.waiting = append(r.waiting, numbers+")")
			}
		case "updating":
			r.waiting = append(r.waiting, numbers+", updating)")
		case "rollback_started":
			r.rollingBack = append(r.rollingBack, s.service)
		case "rollback_completed":
			r.rolledBack = append(r.rolledBack, s.service)
		default:
			r.stopped = append(r.stopped, fmt.Sprintf("%s: update %s: %s", s.service, s.state, s.message))
		}
	}
	r.failed = len(r.stopped) > 0 || len(r.rolledBack) > 0
	return r
}

// over says that there is nothing to wait for: every service has converged, or
// an update has stopped. The lock is not released while Swarm still restores a
// service, so a rollback under way is always waited for.
func (r round) over() bool {
	return len(r.rollingBack) == 0 && (len(r.waiting) == 0 || len(r.stopped) > 0)
}

func (r round) wentBack(service string) bool {
	return slices.Contains(r.rolledBack, service) || slices.Contains(r.rollingBack, service)
}

// converge waits until each service runs as many settled tasks of its current
// definition as it wants, with no update or rollback under way, for at most
// stepLimit or, once a rollback is seen, RollbackLimit from then. It logs what
// failed. Swarm goes on after the deploy has given up.
func (d *Deploy) converge(ctx context.Context, services []string) (round, error) {
	slices.Sort(services)
	deadline, seen := time.Now().Add(stepLimit), false
	for {
		var standings []standing
		for _, service := range services {
			s, err := d.standing(ctx, service)
			if err != nil {
				return round{}, err
			}
			standings = append(standings, s)
		}
		r := judge(standings)
		if len(r.rollingBack) > 0 && !seen {
			seen, deadline = true, time.Now().Add(d.RollbackLimit)
		}
		late := !r.over() && !time.Now().Before(deadline)
		if late {
			if len(r.waiting) > 0 {
				d.log("timed out: not converged: %s", strings.Join(r.waiting, " "))
			}
			if len(r.rollingBack) > 0 {
				d.log("timed out: still rolling back: %s", strings.Join(r.rollingBack, " "))
			}
			r.failed = true
		}
		if late || r.over() {
			for _, line := range r.stopped {
				d.log("%s", line)
			}
			if len(r.rolledBack) > 0 {
				d.log("the update failed and was rolled back: %s run as before this deploy", strings.Join(r.rolledBack, " "))
			}
			return r, nil
		}
		if err := pause(ctx); err != nil {
			return round{}, err
		}
	}
}

// standing reads the tasks before the service. Neither is enough alone. The
// state of the update is empty both when there is nothing to update and when
// Swarm has not started yet. The count of tasks of the current definition is
// short after a change until Swarm has made new ones, and by then it has set the
// state: read the other way round, an update starting between the two could be
// missed.
func (d *Deploy) standing(ctx context.Context, name string) (standing, error) {
	tasks, err := d.docker.CurrentTasks(ctx, name)
	if err != nil {
		return standing{}, err
	}
	now, err := d.docker.Now(ctx)
	if err != nil {
		return standing{}, err
	}
	service, err := d.docker.Service(ctx, name)
	if err != nil {
		return standing{}, err
	}
	s := standing{
		service: name, wanted: 1, settled: settled(tasks, now),
		state: service.UpdateState, message: service.UpdateMessage,
	}
	if service.Replicas != nil {
		s.wanted = *service.Replicas
	}
	return s, nil
}

func settled(tasks []docker.Task, now time.Time) int {
	n := 0
	for _, task := range tasks {
		if task.State == "running" && now.Sub(task.Since) >= stableFor {
			n++
		}
	}
	return n
}
