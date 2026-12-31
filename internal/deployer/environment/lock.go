package environment

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// The lock lets one deploy at a time change an environment. It is the swarm's
// config nommie-<environment>_deploy-lock. The swarm refuses a second config
// of a name, so creating it is the test and the taking at once, and every
// way of deploying sees the same lock, from the deployer's container or from
// another machine.
//
// A lock outlives a deploy killed outright, which runs no cleanup. It never
// expires by itself, since no age shows that a deploy is over: a person who
// knows that none is running clears it. That is why it records when it was
// taken, and by what.

func (e *Environment) lockName() string { return e.Stack() + "_deploy-lock" }

// BusyError is a lock that another holds.
type BusyError struct{ Environment, Since, By string }

func (e *BusyError) Error() string {
	return fmt.Sprintf("%s is busy: %s has held its lock since %s. If nothing is deploying, clear it with the deployer's unlock %s.",
		e.Environment, e.By, e.Since, e.Environment)
}

// TakeLock takes the lock, recording what took it, and gives its id. The
// error is a *BusyError when another holds it.
func (e *Environment) TakeLock(ctx context.Context, what string) (id string, err error) {
	record := time.Now().UTC().Format("2006-01-02T15:04:05Z") + " " + what + "\n"
	id, err = e.docker.CreateConfig(ctx, e.lockName(), []byte(record))
	if err == nil {
		return id, nil
	}
	// Created by someone else, or not created for another reason, such as no
	// swarm: only the first is busy.
	held, found, lookErr := e.docker.Config(ctx, e.lockName())
	if lookErr != nil || !found {
		return "", err
	}
	since, by, _ := strings.Cut(strings.TrimSpace(string(held.Data)), " ")
	return "", &BusyError{e.Name, since, by}
}

// Locked says whether the lock is taken.
func (e *Environment) Locked(ctx context.Context) (bool, error) {
	_, taken, err := e.docker.ConfigID(ctx, e.lockName())
	return taken, err
}

// ReleaseLock removes the lock if it is still the one with this id. So a
// command refused by another's lock, or one whose lock was cleared and taken
// again, never removes a lock that is not its own. It goes on to its end
// whatever becomes of ctx.
func (e *Environment) ReleaseLock(ctx context.Context, id string) error {
	ctx = context.WithoutCancel(ctx)
	held, found, err := e.docker.ConfigID(ctx, e.lockName())
	if err == nil && (!found || held != id) {
		return nil
	}
	// When the look failed the lock is removed all the same: the id is what
	// taking it gave, and one left held stops every later deploy.
	if err := e.docker.RemoveConfig(ctx, id); err != nil {
		return fmt.Errorf("the lock of %s may still be held: %w", e.Name, err)
	}
	return nil
}

// ClearLock removes the lock, whoever took it, and gives what it recorded.
func (e *Environment) ClearLock(ctx context.Context) (record string, found bool, err error) {
	id, found, err := e.docker.ConfigID(ctx, e.lockName())
	if err != nil || !found {
		return "", false, err
	}
	// A lock whose record cannot be read is removed all the same.
	if held, _, err := e.docker.Config(ctx, e.lockName()); err == nil {
		record = strings.TrimSpace(string(held.Data))
	}
	return record, true, e.docker.RemoveConfig(ctx, id)
}
