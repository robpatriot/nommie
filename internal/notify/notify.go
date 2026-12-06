// Package notify tells every server process that a game has changed.
//
// An announcement holds the game's id and nothing of the game: whoever
// hears one reads the game from the database. Nothing is kept, so an
// announcement made while a process was not listening is lost to it, and no
// caller may depend on one arriving. A watcher is woken without one whenever
// the process may have missed some.
package notify

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
	"strconv"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robpatriot/nommie/internal/storage"
)

// channel is the Postgres notification channel every process listens on.
const channel = "game_changed"

const (
	// A lost connection is replaced at once, and a second failure waits.
	firstRetryDelay = 100 * time.Millisecond
	maxRetryDelay   = 5 * time.Second
)

// Postgres announces changes with the database's own LISTEN and NOTIFY, so
// several processes hear each other with nothing else to run.
//
// Who is watching what is known only to the process holding the watcher, in
// memory. Every process hears every announcement and wakes its own.
type Postgres struct {
	pool *pgxpool.Pool
	log  *slog.Logger

	mu       sync.Mutex
	watchers map[storage.GameID]map[chan struct{}]struct{}
}

// New returns a notifier on the pool's database. It hears nothing until
// Listen runs.
func New(pool *pgxpool.Pool, log *slog.Logger) *Postgres {
	return &Postgres{
		pool:     pool,
		log:      log,
		watchers: map[storage.GameID]map[chan struct{}]struct{}{},
	}
}

// GameChanged announces that the game changed, to this process and every
// other. Call it after the change has committed.
func (p *Postgres) GameChanged(ctx context.Context, id storage.GameID) error {
	_, err := p.pool.Exec(ctx, "SELECT pg_notify($1, $2)", channel, strconv.FormatInt(int64(id), 10))
	if err != nil {
		return fmt.Errorf("announcing a change to game %d: %w", id, err)
	}
	return nil
}

// WatchGame returns a channel that receives whenever the game may have
// changed, and a function that ends the watch. Several changes may arrive as
// one receive, and a receive may come with no change at all, so the watcher
// reads the game each time and decides for itself. Watch before reading the
// game: a change that commits in between then still wakes the watcher.
func (p *Postgres) WatchGame(id storage.GameID) (changed <-chan struct{}, stop func()) {
	// One slot: a watcher that has not yet read holds one wake-up, and more
	// would tell it nothing new.
	ch := make(chan struct{}, 1)
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.watchers[id] == nil {
		p.watchers[id] = map[chan struct{}]struct{}{}
	}
	p.watchers[id][ch] = struct{}{}
	return ch, func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		delete(p.watchers[id], ch)
		if len(p.watchers[id]) == 0 {
			delete(p.watchers, id)
		}
	}
}

// Listen hears announcements and wakes this process's watchers, until ctx
// ends. It holds one connection of its own, outside the pool, and replaces
// it when it is lost.
func (p *Postgres) Listen(ctx context.Context) {
	defer func() {
		if panicked := recover(); panicked != nil {
			p.log.ErrorContext(ctx, "the listener for game changes panicked",
				"panic", fmt.Sprint(panicked), "stack", string(debug.Stack()))
		}
	}()

	var delay time.Duration
	for {
		started := time.Now()
		err := p.listen(ctx)
		if ctx.Err() != nil {
			return
		}
		p.log.WarnContext(ctx, "the listener for game changes lost its connection", "error", err)
		// A connection that held for a while is replaced at once. One that
		// keeps failing is retried ever more slowly.
		if time.Since(started) > maxRetryDelay {
			delay = 0
		}
		if delay > 0 {
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}
		delay = min(max(2*delay, firstRetryDelay), maxRetryDelay)
	}
}

// listen hears announcements on one connection until it fails or ctx ends.
func (p *Postgres) listen(ctx context.Context) error {
	pooled, err := p.pool.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("connecting: %w", err)
	}
	// The connection listens for as long as it lives, so it leaves the pool
	// for good.
	conn := pooled.Hijack()
	defer func() {
		// The context has usually ended by now, and closing needs none.
		_ = conn.Close(context.WithoutCancel(ctx))
	}()

	if _, err := conn.Exec(ctx, "LISTEN "+pgx.Identifier{channel}.Sanitize()); err != nil {
		return fmt.Errorf("listening: %w", err)
	}
	// Whatever was announced while nothing listened is lost, so every
	// watcher looks again.
	p.wakeAll()

	for {
		notification, err := conn.WaitForNotification(ctx)
		if err != nil {
			return fmt.Errorf("waiting for an announcement: %w", err)
		}
		id, err := strconv.ParseInt(notification.Payload, 10, 64)
		if err != nil {
			p.log.ErrorContext(ctx, "an announcement of a game change names no game", "payload", notification.Payload)
			continue
		}
		p.wake(storage.GameID(id))
	}
}

func (p *Postgres) wake(id storage.GameID) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for ch := range p.watchers[id] {
		wake(ch)
	}
}

func (p *Postgres) wakeAll() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, watchers := range p.watchers {
		for ch := range watchers {
			wake(ch)
		}
	}
}

// wake leaves a wake-up for a watcher unless it already holds one.
func wake(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}
