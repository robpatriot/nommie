// Package aiturns has the moves of AI players made. Nothing calls for an
// AI's move, so something must notice that one is due: a change that leaves
// an AI to act, a person opening the game, a stream of the game that has
// been silent at an AI's turn, the server starting. Each of those hands the
// game to the Runner, which plays until a human is to act.
//
// It decides nothing about the game. The game service makes each move, in a
// transaction of its own, and says whether another AI is due after it.
package aiturns

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync"
	"time"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/gameservice"
	"github.com/robpatriot/nommie/internal/storage"
)

const (
	// attemptTimeout is how long one attempt at a move may take, and one
	// announcement of it: what a unary call has.
	attemptTimeout = 3 * time.Second

	// An attempt that could not reach the database is made again after a
	// wait, which doubles from retryMin to retryMax while it keeps failing.
	retryMin = 100 * time.Millisecond
	retryMax = 5 * time.Second
)

// Games makes the moves. The game service is one.
type Games interface {
	// AIMove makes the move of the AI player whose turn it is, and changes
	// nothing if none is to act. at is the instant of the move.
	AIMove(ctx context.Context, id storage.GameID, at time.Time) (gameservice.Change, error)
	// StartedWithAI lists the games in which an AI's move may be due.
	StartedWithAI(ctx context.Context) ([]storage.GameID, error)
}

// A Notifier carries the news that a game changed to every server process.
type Notifier interface {
	// GameChanged announces a change that has committed. waited names the
	// people the game was waiting on before the change or is waiting on
	// after it, and lobby says whether it may have altered the lobby's lists.
	GameChanged(ctx context.Context, id storage.GameID, waited []engine.PlayerID, lobby bool) error
}

// A Runner plays the moves of AI players.
//
// It keeps no record of the games it is playing. Two tasks on one game, in
// this process or in two, are harmless: each move is made under the game's
// lock from the state then loaded, so the second finds the first one's move
// made and makes the next, or none.
type Runner struct {
	games    Games
	notifier Notifier
	log      *slog.Logger

	// stopping is closed by Stop. No move is begun after it.
	stopping chan struct{}

	mu      sync.Mutex
	stopped bool
	// running counts the tasks that have not returned.
	running int
	// idle is closed once the runner has stopped and no task is running.
	idle chan struct{}
}

// New returns a runner that makes moves through games and announces each
// through notifier.
func New(games Games, notifier Notifier, log *slog.Logger) *Runner {
	return &Runner{
		games:    games,
		notifier: notifier,
		log:      log,
		stopping: make(chan struct{}),
		idle:     make(chan struct{}),
	}
}

// Play has the AI moves due in the game made, one after another, until a
// human is to act or the game is over. It returns at once: the moves are
// made by a task of their own, which outlives ctx. Only ctx's values are
// kept, so that the moves are logged with the trace id of the call that led
// to them.
//
// It does nothing once the runner has stopped. The game then waits for a
// server to start, or for a stream of it, open or opened later, to hand it
// over.
func (r *Runner) Play(ctx context.Context, id storage.GameID) {
	if !r.begin() {
		return
	}
	ctx = context.WithoutCancel(ctx)
	go func() {
		defer r.end()
		r.play(ctx, id, nil)
	}()
}

// Recover plays every game an AI was left waiting in: a server that stops,
// or fails, between a change and the AI move that follows it leaves the
// game where it was, and nothing else would move it unless someone was
// watching it or opened it. Call it once, when the server starts. It returns when every such game
// has been attempted, or when ctx ends or the runner stops.
//
// The games are played one at a time, so that a start with many of them
// waiting does not take every connection from the calls of people playing.
func (r *Runner) Recover(ctx context.Context) {
	if !r.begin() {
		return
	}
	defer r.end()
	defer r.recovered(ctx, "recovering the games left at an AI's turn")

	// A move begun is finished even if ctx ends meanwhile; ctx is looked at
	// between moves.
	work := context.WithoutCancel(ctx)
	ids, ok := r.waiting(work, ctx.Done())
	if !ok {
		return
	}
	for _, id := range ids {
		if ctx.Err() != nil {
			return
		}
		r.play(work, id, ctx.Done())
	}
}

// Stop has the runner begin no further move, and waits for the moves in
// hand to be finished and announced. It returns an error if ctx ends first.
func (r *Runner) Stop(ctx context.Context) error {
	r.mu.Lock()
	if !r.stopped {
		r.stopped = true
		close(r.stopping)
		if r.running == 0 {
			close(r.idle)
		}
	}
	r.mu.Unlock()

	// Looked at first: with nothing in hand there is nothing to wait for,
	// even if ctx has already ended.
	select {
	case <-r.idle:
		return nil
	default:
	}
	select {
	case <-r.idle:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("waiting for the AI moves in hand: %w", ctx.Err())
	}
}

// begin counts a task in. It reports false once the runner has stopped,
// when no task may start.
func (r *Runner) begin() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.stopped {
		return false
	}
	r.running++
	return true
}

func (r *Runner) end() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.running--
	if r.stopped && r.running == 0 {
		close(r.idle)
	}
}

// recovered logs a panic in a task and lets the task end. Without it a
// fault while playing one game would end the process.
func (r *Runner) recovered(ctx context.Context, doing string, attrs ...any) {
	if p := recover(); p != nil {
		attrs = append(attrs, "panic", fmt.Sprint(p), "stack", string(debug.Stack()))
		r.log.ErrorContext(ctx, "a panic while "+doing, attrs...)
	}
}

// play makes the AI moves due in one game until none is, the runner stops
// or quit is closed.
func (r *Runner) play(ctx context.Context, id storage.GameID, quit <-chan struct{}) {
	defer r.recovered(ctx, "playing the AI moves of a game", "game", int64(id))

	wait := retryMin
	for {
		select {
		case <-r.stopping:
			return
		case <-quit:
			return
		default:
		}

		change, err := attempt(ctx, func(ctx context.Context) (gameservice.Change, error) {
			return r.games.AIMove(ctx, id, time.Now())
		})
		switch {
		case err == nil:
		case errors.Is(err, storage.ErrNoGame):
			// Deleted since the move fell due.
			return
		case unreachable(err):
			if wait == retryMin {
				r.log.WarnContext(ctx, "an AI move could not reach the database and will be tried again",
					"game", int64(id), "error", err)
			}
			if !r.sleep(wait, quit) {
				return
			}
			wait = min(2*wait, retryMax)
			continue
		default:
			// A fault, which waiting does not cure. The game stays where it
			// is until a stream of it hands it over again or a server
			// starts.
			r.log.ErrorContext(ctx, "an AI move failed", "game", int64(id), "error", err)
			return
		}
		wait = retryMin

		if len(change.Events) == 0 {
			// No AI was to act: another task made the move, or a human is
			// due.
			return
		}
		r.announce(ctx, id, change.Waited, change.Lobby)
		if !change.AIDue {
			return
		}
	}
}

// waiting returns the games an AI's move may be due in, trying again while
// the database cannot be reached. It reports false if it gave up.
func (r *Runner) waiting(ctx context.Context, quit <-chan struct{}) ([]storage.GameID, bool) {
	wait := retryMin
	for {
		select {
		case <-r.stopping:
			return nil, false
		case <-quit:
			return nil, false
		default:
		}

		ids, err := attempt(ctx, r.games.StartedWithAI)
		switch {
		case err == nil:
			return ids, true
		case unreachable(err):
			if wait == retryMin {
				r.log.WarnContext(ctx, "listing the games left at an AI's turn could not reach the database and will be tried again",
					"error", err)
			}
			if !r.sleep(wait, quit) {
				return nil, false
			}
			wait = min(2*wait, retryMax)
		default:
			r.log.ErrorContext(ctx, "listing the games left at an AI's turn failed", "error", err)
			return nil, false
		}
	}
}

// announce tells every server that the game changed. The move has
// committed, so a failure here fails nothing: a stream learns of the change
// when it checks the game after ten seconds in which it sent nothing.
func (r *Runner) announce(ctx context.Context, id storage.GameID, waited []engine.PlayerID, lobby bool) {
	ctx, cancel := context.WithTimeout(ctx, attemptTimeout)
	defer cancel()
	if err := r.notifier.GameChanged(ctx, id, waited, lobby); err != nil {
		r.log.WarnContext(ctx, "an AI move was not announced", "game", int64(id), "error", err)
	}
}

// sleep waits for d. It reports false if the runner stopped or quit was
// closed first.
func (r *Runner) sleep(d time.Duration, quit <-chan struct{}) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-r.stopping:
		return false
	case <-quit:
		return false
	}
}

// errTimeout marks an attempt that ran out of its time.
var errTimeout = errors.New("the attempt took too long")

// attempt runs one use of the database within attemptTimeout.
func attempt[T any](ctx context.Context, use func(context.Context) (T, error)) (T, error) {
	limited, cancel := context.WithTimeout(ctx, attemptTimeout)
	defer cancel()
	value, err := use(limited)
	if err != nil && errors.Is(limited.Err(), context.DeadlineExceeded) &&
		(errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled)) {
		return value, fmt.Errorf("%w: %w", errTimeout, err)
	}
	return value, err
}

// unreachable reports whether an attempt failed because the database could
// not be used, which passes: it refused or dropped the connection, or did
// not answer in time.
func unreachable(err error) bool {
	return errors.Is(err, errTimeout) || storage.Unreachable(err)
}
