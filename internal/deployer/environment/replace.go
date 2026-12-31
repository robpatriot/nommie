package environment

import (
	"bytes"
	"context"
	"fmt"

	"github.com/robpatriot/nommie/internal/deployer/docker"
)

// A config cannot be changed in place: the old one is removed and a new one
// made. When that fails, the caller puts the old one back (putBack), by its own
// rule for a config found under the name.

// replaceError is a replacement that failed once it had begun, so that the
// config may hold the old, the new or be gone.
type replaceError struct{ err error }

func (e *replaceError) Error() string { return e.err.Error() }
func (e *replaceError) Unwrap() error { return e.err }

// replace puts data in the place of old, or makes the config when old is nil.
// The two changes are one: a signal between them ends neither. what names
// the contents in an error, which is a *replaceError once a change was begun.
func (e *Environment) replace(ctx context.Context, name, what string, old *docker.Config, data []byte) error {
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	ctx = context.WithoutCancel(ctx)
	if old != nil {
		if err := e.docker.RemoveConfig(ctx, old.ID); err != nil {
			return &replaceError{fmt.Errorf("removing %s stored before: %w", what, err)}
		}
	}
	if _, err := e.docker.CreateConfig(ctx, name, data); err != nil {
		return &replaceError{fmt.Errorf("storing %s: %w", what, err)}
	}
	return nil
}

// putBack makes the config hold old again after a replacement that failed, or
// be gone when old is nil, and says whether it had to make it. A config found
// under the name that holds something else is left, unless others says that
// it goes too.
func (e *Environment) putBack(ctx context.Context, name string, old []byte, others bool) (put bool, err error) {
	id, found, err := e.docker.ConfigID(ctx, name)
	switch {
	case err != nil && old == nil:
		return false, err
	case err != nil:
		// Made all the same: the swarm refuses a second one of the name.
	case found && !others:
		return false, nil
	case found:
		// One that cannot be read may be the old one, and is not risked.
		held, _, err := e.docker.Config(ctx, name)
		if err != nil {
			return false, err
		}
		if old != nil && bytes.Equal(held.Data, old) {
			return false, nil
		}
		if err := e.docker.RemoveConfig(ctx, id); err != nil {
			return false, err
		}
	}
	if old == nil {
		return false, nil
	}
	_, err = e.docker.CreateConfig(ctx, name, old)
	return err == nil, err
}
