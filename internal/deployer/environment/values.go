package environment

import (
	"context"
	"errors"
	"fmt"
)

// The values of a public environment are the swarm's config
// nommie-<environment>_values, so that every way of deploying reads the one
// copy through Docker. They show nothing new: the same values are in the
// backend service's settings.

func (e *Environment) valuesName() string { return e.Stack() + "_values" }

// Values reads the stored values, byte for byte.
func (e *Environment) Values(ctx context.Context) (stored []byte, found bool, err error) {
	config, found, err := e.docker.Config(ctx, e.valuesName())
	return config.Data, found, err
}

// StoreValues puts values in the place of those stored. The caller holds the
// lock.
//
// A config cannot be changed in place: the old one is removed and a new one
// made. From just before the removal, however this ends, the new values are
// stored or the old are put back.
func (e *Environment) StoreValues(ctx context.Context, values []byte) (err error) {
	old, found, err := e.docker.Config(ctx, e.valuesName())
	if err != nil {
		return fmt.Errorf("reading the values stored before: %w", err)
	}
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	// The two changes are one: a signal between them ends neither.
	ctx = context.WithoutCancel(ctx)
	stored := false
	if found {
		defer func() {
			if !stored {
				err = errors.Join(err, e.putBack(ctx, old.Data))
			}
		}()
		if err := e.docker.RemoveConfig(ctx, old.ID); err != nil {
			return fmt.Errorf("removing the values stored before: %w", err)
		}
	}
	if _, err := e.docker.CreateConfig(ctx, e.valuesName(), values); err != nil {
		return fmt.Errorf("storing the values: %w", err)
	}
	stored = true
	return nil
}

// putBack stores the old values unless some are stored, and says as an error
// what became of them.
func (e *Environment) putBack(ctx context.Context, old []byte) error {
	if _, found, err := e.docker.ConfigID(ctx, e.valuesName()); err == nil && found {
		return nil
	}
	if _, err := e.docker.CreateConfig(ctx, e.valuesName(), old); err != nil {
		return fmt.Errorf("storing the values of %s failed, and the values before could not be put back: store them again: %w", e.Name, err)
	}
	return fmt.Errorf("storing the values of %s failed: the values before are kept", e.Name)
}
