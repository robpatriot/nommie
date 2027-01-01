// Package liveness holds what every stream shares about staying alive: the
// loop that decides when one looks for a change and when it ends, how long
// one may be silent, how long one of its reads may take, how many reads run
// at once, and the errors it ends with when the server is stopping or a read
// ran out of time.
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

// Permits limits how many reads the streams that share it make at once.
// Streams draw on the same pool of connections as unary calls, and one change
// may wake any number of them. With fewer permits than the pool has
// connections, some are left for calls.
//
// The limit is on reads, not on connections. The driver closes the
// connection of a query cut short in the background, and the pool counts it
// until then, but the read's permit is free at once. While the database is
// slow to answer, streams may so hold more connections than there are
// permits.
type Permits struct {
	// taken holds one entry for each read under way.
	taken chan struct{}
}

// NewPermits returns permits for n reads at once. It panics if n is below 1,
// since no read could ever run.
func NewPermits(n int) *Permits {
	if n < 1 {
		panic(fmt.Sprintf("liveness: %d permits", n))
	}
	return &Permits{taken: make(chan struct{}, n)}
}

// Read runs one read of the database, once it has one of the permits, within
// ReadTimeout for the wait and the query together. The query must use one
// connection at a time. A read that ran out of that time fails with
// ErrReadTimeout; one cut short because ctx itself ended does not. It panics
// if permits is nil: a set left out by mistake must not mean no limit.
func Read[T any](ctx context.Context, permits *Permits, query func(context.Context) (T, error)) (T, error) {
	limited, cancel := context.WithTimeout(ctx, ReadTimeout)
	defer cancel()
	value, err := permitted(limited, permits, query)
	if err != nil && ctx.Err() == nil && errors.Is(limited.Err(), context.DeadlineExceeded) &&
		(errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled)) {
		return value, fmt.Errorf("%w: %w", ErrReadTimeout, err)
	}
	return value, err
}

// permitted runs query while holding a permit. It returns ctx's error,
// without running query, if ctx ends first.
func permitted[T any](ctx context.Context, permits *Permits, query func(context.Context) (T, error)) (T, error) {
	var none T
	select {
	case permits.taken <- struct{}{}:
	case <-ctx.Done():
		return none, ctx.Err()
	}
	defer func() { <-permits.taken }()
	// With a permit free and ctx ended, select may have chosen either.
	if err := ctx.Err(); err != nil {
		return none, err
	}
	return query(ctx)
}
