// Package notify tells every server process that a game or a person's
// account has changed.
//
// An announcement of a game's change names the game, the people whose list
// of waiting games the change may have altered and whether it may have
// altered the lobby's lists. One of an account's change names the person and
// whether it may have altered the lobby's lists, and no game. Neither holds
// anything of what changed: whoever hears one reads what it needs from the
// database. Nothing is kept, so an
// announcement made while a process was not listening is lost to it, and no
// caller may depend on one arriving. A watcher is woken without one whenever
// the process may have missed some.
package notify

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robpatriot/nommie/internal/engine"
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

	mu    sync.Mutex
	games watchers[storage.GameID]
	users watchers[engine.PlayerID]
	lobby map[chan struct{}]struct{}
}

// watchers holds the channels to wake for each thing watched.
type watchers[K comparable] map[K]map[chan struct{}]struct{}

// announcement is what one NOTIFY carries. One that names no game is of a
// change to the accounts of the users it names.
type announcement struct {
	Game  storage.GameID    `json:"game,omitempty"`
	Users []engine.PlayerID `json:"users,omitempty"`
	Lobby bool              `json:"lobby,omitempty"`
}

// New returns a notifier on the pool's database. It hears nothing until
// Listen runs.
func New(pool *pgxpool.Pool, log *slog.Logger) *Postgres {
	return &Postgres{
		pool:  pool,
		log:   log,
		games: watchers[storage.GameID]{},
		users: watchers[engine.PlayerID]{},
		lobby: map[chan struct{}]struct{}{},
	}
}

// GameChanged announces that the game changed, to this process and every
// other. waited names the people the game was waiting on before the change
// or is waiting on after it, and lobby says whether the change may have
// altered the lobby's lists. Call it after the change has committed.
func (p *Postgres) GameChanged(ctx context.Context, id storage.GameID, waited []engine.PlayerID, lobby bool) error {
	payload, err := json.Marshal(announcement{Game: id, Users: waited, Lobby: lobby})
	if err != nil {
		return fmt.Errorf("announcing a change to game %d: %w", id, err)
	}
	if _, err := p.pool.Exec(ctx, "SELECT pg_notify($1, $2)", channel, string(payload)); err != nil {
		return fmt.Errorf("announcing a change to game %d: %w", id, err)
	}
	return nil
}

// UserChanged announces that the user's account changed, to this process
// and every other. lobby says whether the change may have altered the
// lobby's lists. Call it after the change has committed.
func (p *Postgres) UserChanged(ctx context.Context, id engine.PlayerID, lobby bool) error {
	payload, err := json.Marshal(announcement{Users: []engine.PlayerID{id}, Lobby: lobby})
	if err != nil {
		return fmt.Errorf("announcing a change to user %d: %w", id, err)
	}
	if _, err := p.pool.Exec(ctx, "SELECT pg_notify($1, $2)", channel, string(payload)); err != nil {
		return fmt.Errorf("announcing a change to user %d: %w", id, err)
	}
	return nil
}

// WatchGame returns a channel that receives whenever the game may have
// changed, and a function that ends the watch. Several changes may arrive as
// one receive, and a receive may come with no change at all, so the watcher
// reads the game each time and decides for itself. Watch before reading the
// game: a change that commits in between then still wakes the watcher.
func (p *Postgres) WatchGame(id storage.GameID) (changed <-chan struct{}, stop func()) {
	return watch(p, p.games, id)
}

// WatchUser returns a channel that receives whenever the games waiting on
// the user or the user's account may have changed, and a function that ends
// the watch. It wakes as WatchGame's does: perhaps once for several changes,
// perhaps for none, so the watcher reads the list and the account each time.
// Watch before reading them.
func (p *Postgres) WatchUser(id engine.PlayerID) (changed <-chan struct{}, stop func()) {
	return watch(p, p.users, id)
}

// WatchLobby returns a channel that receives whenever the lobby's lists may
// have changed, and a function that ends the watch. It wakes as WatchGame's
// does: perhaps once for several changes, perhaps for none.
func (p *Postgres) WatchLobby() (changed <-chan struct{}, stop func()) {
	ch := make(chan struct{}, 1)
	p.mu.Lock()
	defer p.mu.Unlock()
	p.lobby[ch] = struct{}{}
	return ch, func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		delete(p.lobby, ch)
	}
}

func watch[K comparable](p *Postgres, watching watchers[K], key K) (<-chan struct{}, func()) {
	// One slot: a watcher that has not yet read holds one wake-up, and more
	// would tell it nothing new.
	ch := make(chan struct{}, 1)
	p.mu.Lock()
	defer p.mu.Unlock()
	if watching[key] == nil {
		watching[key] = map[chan struct{}]struct{}{}
	}
	watching[key][ch] = struct{}{}
	return ch, func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		delete(watching[key], ch)
		if len(watching[key]) == 0 {
			delete(watching, key)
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
		var heard announcement
		if err := json.Unmarshal([]byte(notification.Payload), &heard); err != nil ||
			(heard.Game == 0 && len(heard.Users) == 0 && !heard.Lobby) {
			p.log.ErrorContext(ctx, "an announcement names nothing that changed", "payload", notification.Payload)
			continue
		}
		p.wake(heard)
	}
}

func (p *Postgres) wake(heard announcement) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for ch := range p.games[heard.Game] {
		wake(ch)
	}
	for _, user := range heard.Users {
		for ch := range p.users[user] {
			wake(ch)
		}
	}
	if heard.Lobby {
		for ch := range p.lobby {
			wake(ch)
		}
	}
}

func (p *Postgres) wakeAll() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, watching := range p.games {
		for ch := range watching {
			wake(ch)
		}
	}
	for _, watching := range p.users {
		for ch := range watching {
			wake(ch)
		}
	}
	for ch := range p.lobby {
		wake(ch)
	}
}

// wake leaves a wake-up for a watcher unless it already holds one.
func wake(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}
