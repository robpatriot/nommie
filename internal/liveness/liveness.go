// Package liveness holds what every stream shares about staying alive: how
// long one may be silent, how long one of its reads may take, and the errors
// it ends with when the server is stopping or a read ran out of time.
package liveness

import (
	"context"
	"errors"
	"fmt"
	"time"
)

const (
	// HeartbeatInterval is how long a stream stays silent. It bounds two
	// things: how long a page shows something whose change was never
	// announced to this server, and, a few times over, how long a page takes
	// to notice a connection that died without a word.
	HeartbeatInterval = 10 * time.Second

	// ReadTimeout is how long one read of the database may take: what a
	// unary call has. A stream has no limit of its own, so without this a
	// database that stopped answering would hold the stream, and a
	// connection, for good.
	ReadTimeout = 3 * time.Second
)

// ErrStopping is returned for a stream opened once the server has begun to
// stop.
var ErrStopping = errors.New("the server is stopping")

// ErrReadTimeout is returned when a read of the database ran out of its
// time.
var ErrReadTimeout = errors.New("a stream's read took too long")

// Read runs one read of the database within ReadTimeout. A read that ran
// out of that time fails with ErrReadTimeout; one cut short because ctx
// itself ended does not.
func Read[T any](ctx context.Context, query func(context.Context) (T, error)) (T, error) {
	limited, cancel := context.WithTimeout(ctx, ReadTimeout)
	defer cancel()
	value, err := query(limited)
	if err != nil && ctx.Err() == nil && errors.Is(limited.Err(), context.DeadlineExceeded) &&
		(errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled)) {
		return value, fmt.Errorf("%w: %w", ErrReadTimeout, err)
	}
	return value, err
}
