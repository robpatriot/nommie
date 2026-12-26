// Package aiturns has the moves of AI players made. Nothing calls for an
// AI's move, so something must notice that one is due: a change that leaves
// an AI to act, a person opening the game, a stream of the game that has
// been silent at an AI's turn, the server starting. Each of those hands the
// game to the Runner, which plays until a human is to act.
//
// It decides nothing about the game. The game service reads the game, has the
// AI player choose, and stores the move if the game has not changed, saying
// whether another AI is due after it. The Runner says when each of those steps
// is taken, and how many are taken at once.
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
	// databaseTimeout is how long one read or store of a game may take, and
	// one announcement: what a unary call has.
	databaseTimeout = 3 * time.Second

	// An attempt that could not reach the database is made again after a
	// wait, which doubles from retryMin to retryMax while it keeps failing.
	retryMin = 100 * time.Millisecond
	retryMax = 5 * time.Second
)

// Games makes the moves. The game service is one.
type Games interface {
	// ReadAITurn reads the game and says whether an AI player is to act.
	ReadAITurn(ctx context.Context, id storage.GameID) (gameservice.AITurn, error)
	// ChooseAIMove has the AI player choose its move. It uses no database.
	ChooseAIMove(turn gameservice.AITurn) (gameservice.AIMove, error)
	// StoreAIMove stores the move, or returns a VersionConflictError if the
	// game has changed since it was read. at is the instant of the move.
	StoreAIMove(ctx context.Context, move gameservice.AIMove, at time.Time) (gameservice.Change, error)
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

// Limits are how much a Runner does at once, over all its games.
type Limits struct {
	// Database is how many games may be using the database: being read, or
	// having a move stored and announced. Each uses one connection.
	Database int
	// Choosing is how many AI players may be choosing a move. Each keeps a
	// processor busy.
	Choosing int
}

// A Runner plays the moves of AI players.
//
// It plays a game in one task at a time. Another process may be playing the
// same game: a move is stored only at the version it was chosen from, so one
// of the two is stored and the other is dropped.
type Runner struct {
	games    Games
	notifier Notifier
	log      *slog.Logger

	// database and choosing hold one entry for each place in use. Those
	// waiting for a place get it in order of arrival, as Go serves blocked
	// senders, so games take turns step by step.
	database chan struct{}
	choosing chan struct{}

	// stopping is closed by Stop. No step is begun after it.
	stopping chan struct{}

	mu      sync.Mutex
	stopped bool
	// running counts the tasks that have not returned.
	running int
	// idle is closed once the runner has stopped and no task is running.
	idle chan struct{}
	// playing holds the games being played. Its value says that the game was
	// handed over since the task last began to read it, so that the task may
	// not end without reading it again. It saves work and settles nothing:
	// other processes have their own.
	playing map[storage.GameID]bool
}

// New returns a runner that makes moves through games, within limits, and
// announces each through notifier. It panics if a limit is below 1, since no
// move could ever be made.
func New(games Games, notifier Notifier, limits Limits, log *slog.Logger) *Runner {
	if limits.Database < 1 || limits.Choosing < 1 {
		panic(fmt.Sprintf("aiturns: limits of %+v", limits))
	}
	return &Runner{
		games:    games,
		notifier: notifier,
		log:      log,
		database: make(chan struct{}, limits.Database),
		choosing: make(chan struct{}, limits.Choosing),
		stopping: make(chan struct{}),
		idle:     make(chan struct{}),
		playing:  make(map[storage.GameID]bool),
	}
}

// Play has the AI moves due in the game made, one after another, until a
// human is to act or the game is over. It returns at once: the moves are
// made by a task of their own, which outlives ctx. Only ctx's values are
// kept, so that the moves are logged with the trace id of the call that led
// to them. A game that a task is already playing is left to it, and that task
// reads the game again before it ends.
//
// It does nothing once the runner has stopped. The game then waits for a
// server to start, or for a stream of it, open or opened later, to hand it
// over.
func (r *Runner) Play(ctx context.Context, id storage.GameID) {
	if !r.begin() {
		return
	}
	if !r.enter(id) {
		r.end()
		return
	}
	ctx = context.WithoutCancel(ctx)
	go func() {
		defer r.end()
		r.playEntered(ctx, id, nil)
	}()
}

// Recover plays every game an AI was left waiting in: a server that stops,
// or fails, between a change and the AI move that follows it leaves the
// game where it was, and nothing else would move it unless someone was
// watching it or opened it. Call it once, when the server starts. It returns when every such game
// has been attempted, or when ctx ends or the runner stops.
//
// The games are played one at a time, so that a start with many of them
// waiting leaves places for the games people are playing. One that a task is
// already playing is left to it.
func (r *Runner) Recover(ctx context.Context) {
	if !r.begin() {
		return
	}
	defer r.end()
	defer r.recovered(ctx, "recovering the games left at an AI's turn")

	// A step begun is finished even if ctx ends meanwhile; ctx is looked at
	// between steps.
	work := context.WithoutCancel(ctx)
	ids, ok := r.waiting(work, ctx.Done())
	if !ok {
		return
	}
	for _, id := range ids {
		if ctx.Err() != nil {
			return
		}
		if r.enter(id) {
			r.playEntered(work, id, ctx.Done())
		}
	}
}

// Stop has the runner begin no further step, and waits for those in hand. A
// move being stored is stored and announced; one being chosen is dropped, and
// the next server to start chooses it again. It returns an error if ctx ends first.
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

// enter begins the playing of a game. It reports false if a task is already
// playing it, which will then read it again before it ends.
func (r *Runner) enter(id storage.GameID) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, found := r.playing[id]; found {
		r.playing[id] = true
		return false
	}
	r.playing[id] = false
	return true
}

// reading notes that the game is about to be read. The read will see whatever
// led to the hand-overs so far.
func (r *Runner) reading(id storage.GameID) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.playing[id] = false
}

// leave ends the playing of a game. It reports false if the game was handed
// over since it was last read, and must be played on. Looking and leaving are
// one step under the lock, so no hand-over falls between them.
func (r *Runner) leave(id storage.GameID) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.playing[id] {
		r.playing[id] = false
		return false
	}
	delete(r.playing, id)
	return true
}

// playEntered plays a game that enter let in, and leaves it.
func (r *Runner) playEntered(ctx context.Context, id storage.GameID, quit <-chan struct{}) {
	// Kept here, so that a hand-over that has the task play on does not cut
	// the wait of an outage short.
	wait := retryMin
	for {
		r.play(ctx, id, quit, &wait)
		if r.leave(id) {
			return
		}
	}
}

// play makes the AI moves due in one game until none is, the runner stops
// or quit is closed. wait is how long to wait after the next failure to reach
// the database.
func (r *Runner) play(ctx context.Context, id storage.GameID, quit <-chan struct{}, wait *time.Duration) {
	defer r.recovered(ctx, "playing the AI moves of a game", "game", int64(id))

	for {
		change, err := r.attempt(ctx, id, quit)
		var stale gameservice.VersionConflictError
		switch {
		case err == nil:
		case errors.Is(err, errGivenUp):
			return
		case errors.Is(err, storage.ErrNoGame):
			// Deleted since the move fell due.
			return
		case errors.As(err, &stale):
			// The game changed while the move was chosen: someone left or came
			// back, or another process made the move.
			continue
		case unreachable(err):
			// The wait is put back only by a move stored, so it also grows
			// while the game can be read and not written.
			if *wait == retryMin {
				r.log.WarnContext(ctx, "an AI move could not reach the database and will be tried again",
					"game", int64(id), "error", err)
			}
			if !r.sleep(*wait, quit) {
				return
			}
			*wait = min(2**wait, retryMax)
			continue
		default:
			// A fault, which waiting does not cure. The game stays where it
			// is until a stream of it hands it over again or a server
			// starts.
			r.log.ErrorContext(ctx, "an AI move failed", "game", int64(id), "error", err)
			return
		}
		if len(change.Events) > 0 {
			*wait = retryMin
		}
		if !change.AIDue {
			return
		}
	}
}

// attempt reads the game, has the AI player to act choose its move, and
// stores and announces it. It returns no change if no AI is to act, and
// errGivenUp if the runner stopped or quit was closed between two steps.
func (r *Runner) attempt(ctx context.Context, id storage.GameID, quit <-chan struct{}) (gameservice.Change, error) {
	turn, err := step(r, r.database, quit, func() (gameservice.AITurn, error) {
		r.reading(id)
		return limited(ctx, func(ctx context.Context) (gameservice.AITurn, error) {
			return r.games.ReadAITurn(ctx, id)
		})
	})
	if err != nil || !turn.Due {
		return gameservice.Change{}, err
	}
	move, err := step(r, r.choosing, quit, func() (gameservice.AIMove, error) {
		return r.games.ChooseAIMove(turn)
	})
	if err != nil {
		return gameservice.Change{}, err
	}
	return step(r, r.database, quit, func() (gameservice.Change, error) {
		change, err := limited(ctx, func(ctx context.Context) (gameservice.Change, error) {
			return r.games.StoreAIMove(ctx, move, time.Now())
		})
		if err == nil {
			// Announced before the place is given back: it uses a connection.
			r.announce(ctx, id, change.Waited, change.Lobby)
		}
		return change, err
	})
}

// errGivenUp is returned for a step not begun, because the runner stopped or
// the task's quit was closed.
var errGivenUp = errors.New("the task gave up")

// step runs use while holding one of places. The wait for a place has no
// limit of its own and counts towards none: every step ends, so a place comes
// free, and a long queue is not an outage.
func step[T any](r *Runner, places chan struct{}, quit <-chan struct{}, use func() (T, error)) (T, error) {
	var none T
	select {
	case places <- struct{}{}:
	case <-r.stopping:
		return none, errGivenUp
	case <-quit:
		return none, errGivenUp
	}
	defer func() { <-places }()
	// With a place free and the task told to end, select may have chosen
	// either.
	select {
	case <-r.stopping:
		return none, errGivenUp
	case <-quit:
		return none, errGivenUp
	default:
	}
	return use()
}

// waiting returns the games an AI's move may be due in, trying again while
// the database cannot be reached. It reports false if it gave up.
func (r *Runner) waiting(ctx context.Context, quit <-chan struct{}) ([]storage.GameID, bool) {
	wait := retryMin
	for {
		ids, err := step(r, r.database, quit, func() ([]storage.GameID, error) {
			return limited(ctx, r.games.StartedWithAI)
		})
		switch {
		case err == nil:
			return ids, true
		case errors.Is(err, errGivenUp):
			return nil, false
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
	ctx, cancel := context.WithTimeout(ctx, databaseTimeout)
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

// errTimeout marks a use of the database that ran out of its time.
var errTimeout = errors.New("the database took too long")

// limited runs one use of the database within databaseTimeout.
func limited[T any](ctx context.Context, use func(context.Context) (T, error)) (T, error) {
	limited, cancel := context.WithTimeout(ctx, databaseTimeout)
	defer cancel()
	value, err := use(limited)
	if err != nil && errors.Is(limited.Err(), context.DeadlineExceeded) &&
		(errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled)) {
		return value, fmt.Errorf("%w: %w", errTimeout, err)
	}
	return value, err
}

// unreachable reports whether a step failed because the database could
// not be used, which passes: it refused or dropped the connection, or did
// not answer in time.
func unreachable(err error) bool {
	return errors.Is(err, errTimeout) || storage.Unreachable(err)
}
