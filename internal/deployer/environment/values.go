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
// lock. From just before the old are removed, however this ends, the new
// values are stored or the old are put back.
func (e *Environment) StoreValues(ctx context.Context, values []byte) error {
	old, found, err := e.docker.Config(ctx, e.valuesName())
	if err != nil {
		return fmt.Errorf("reading the values stored before: %w", err)
	}
	if !found {
		return e.replace(ctx, e.valuesName(), "the values", nil, values)
	}
	err = e.replace(ctx, e.valuesName(), "the values", &old, values)
	var failed *replaceError
	if !errors.As(err, &failed) {
		return err
	}
	// Values found there were stored although Docker reported a failure, or
	// never removed: either will do.
	put, putErr := e.putBack(context.WithoutCancel(ctx), e.valuesName(), old.Data, false)
	switch {
	case putErr != nil:
		return errors.Join(err, fmt.Errorf("storing the values of %s failed, and the values before could not be put back: store them again: %w", e.Name, putErr))
	case put:
		return errors.Join(err, fmt.Errorf("storing the values of %s failed: the values before are kept", e.Name))
	}
	return err
}
