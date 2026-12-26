package aiturns_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/robpatriot/nommie/internal/aiturns"
	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/gameservice"
	"github.com/robpatriot/nommie/internal/storage"
)

// Every test runs inside a synctest bubble, so the three seconds of an
// attempt and the waits between attempts pass at once.

const (
	attemptLimit = 3 * time.Second
)

// ---- results the fakes give ----

// moved is the change of an AI move that was made.
func moved(aiDue bool) gameservice.Change {
	return gameservice.Change{Version: 2, Events: []engine.Event{engine.BidMade{}}, AIDue: aiDue}
}

// nothing is the change of an attempt that found no AI to act.
var nothing = gameservice.Change{Version: 1}

// result is what one attempt gives.
type result struct {
	change gameservice.Change
	err    error
}

func ok(aiDue bool) result    { return result{change: moved(aiDue)} }
func failed(err error) result { return result{err: err} }
func unreachable() result     { return result{err: dropped()} }
func dropped() error          { return fmt.Errorf("making the move: %w", pgconn.ErrConnClosed) }
func refused() error {
	return fmt.Errorf("making the move: %w", &pgconn.ConnectError{Config: &pgconn.Config{}})
}
func fault() error       { return errors.New("the move could not be stored") }
func plainFault() result { return failed(fault()) }
func gone(id storage.GameID) result {
	return failed(fmt.Errorf("moving in game %d: %w", id, storage.ErrNoGame))
}

// ---- the fakes ----

type moveCall struct {
	id storage.GameID
	at time.Time
}

type fakes struct {
	mu        sync.Mutex
	moves     []moveCall
	lists     []time.Time
	announced []storage.GameID
	announceN int
	order     []string
	active    int
	maxActive int

	// onMove, onList and onNotify run before the call answers, with the
	// number of the call from 1. They may block. onMove runs as the game is
	// read and says how that attempt goes: an error fails the read, a change
	// with no events is a game with no AI to act, and any other change is
	// what storing the move then gives.
	onMove   func(ctx context.Context, id storage.GameID, n int) (gameservice.Change, error)
	onList   func(ctx context.Context, n int) ([]storage.GameID, error)
	onNotify func(ctx context.Context, id storage.GameID, n int) error
	// onStore runs before a store answers. It may block.
	onStore func(ctx context.Context, id storage.GameID)

	// changes holds what each attempt's store is to give, by the number of
	// its read, which the game as read carries as its version.
	changes map[int64]gameservice.Change
	stored  []storage.GameID

	log *recorder
}

func newFakes() *fakes { return &fakes{log: &recorder{}, changes: map[int64]gameservice.Change{}} }

func (f *fakes) logger() *slog.Logger { return slog.New(f.log) }

func (f *fakes) ReadAITurn(ctx context.Context, id storage.GameID) (gameservice.AITurn, error) {
	f.mu.Lock()
	f.moves = append(f.moves, moveCall{id, time.Now()})
	n := len(f.moves)
	f.order = append(f.order, fmt.Sprintf("move %d", id))
	f.active++
	f.maxActive = max(f.maxActive, f.active)
	hook := f.onMove
	f.mu.Unlock()
	defer func() {
		f.mu.Lock()
		f.active--
		f.mu.Unlock()
	}()
	change := nothing
	if hook != nil {
		var err error
		if change, err = hook(ctx, id, n); err != nil {
			return gameservice.AITurn{}, err
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.changes[int64(n)] = change
	return gameservice.AITurn{Game: storage.Game{ID: id, Version: int64(n)}, Due: len(change.Events) > 0}, nil
}

func (f *fakes) ChooseAIMove(turn gameservice.AITurn) (gameservice.AIMove, error) {
	return gameservice.AIMove{Game: turn.Game}, nil
}

func (f *fakes) StoreAIMove(ctx context.Context, move gameservice.AIMove, _ time.Time) (gameservice.Change, error) {
	f.mu.Lock()
	f.stored = append(f.stored, move.Game.ID)
	hook := f.onStore
	change := f.changes[move.Game.Version]
	f.mu.Unlock()
	if hook != nil {
		hook(ctx, move.Game.ID)
	}
	return change, nil
}

func (f *fakes) storedIDs() []storage.GameID {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.stored)
}

func (f *fakes) StartedWithAI(ctx context.Context) ([]storage.GameID, error) {
	f.mu.Lock()
	f.lists = append(f.lists, time.Now())
	n := len(f.lists)
	hook := f.onList
	f.mu.Unlock()
	if hook == nil {
		return nil, nil
	}
	return hook(ctx, n)
}

func (f *fakes) GameChanged(ctx context.Context, id storage.GameID, _ []engine.PlayerID, _ bool) error {
	f.mu.Lock()
	f.announceN++
	n := f.announceN
	f.order = append(f.order, fmt.Sprintf("announce %d", id))
	hook := f.onNotify
	f.mu.Unlock()
	if hook != nil {
		if err := hook(ctx, id, n); err != nil {
			return err
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.announced = append(f.announced, id)
	return nil
}

// script makes the moves answer from results in turn; once they are used up
// an attempt finds no AI to act.
func (f *fakes) script(results ...result) {
	f.onMove = func(_ context.Context, _ storage.GameID, n int) (gameservice.Change, error) {
		if n > len(results) {
			return nothing, nil
		}
		return results[n-1].change, results[n-1].err
	}
}

func (f *fakes) moveCalls() []moveCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.moves)
}

func (f *fakes) moveIDs() []storage.GameID {
	var ids []storage.GameID
	for _, c := range f.moveCalls() {
		ids = append(ids, c.id)
	}
	return ids
}

func (f *fakes) announcedIDs() []storage.GameID {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.announced)
}

func (f *fakes) calls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.order)
}

func (f *fakes) listCalls() []time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.lists)
}

func (f *fakes) peak() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.maxActive
}

// recorder is a log handler that keeps what it is given.
type recorder struct {
	mu      sync.Mutex
	records []slog.Record
}

func (r *recorder) Enabled(context.Context, slog.Level) bool { return true }
func (r *recorder) Handle(_ context.Context, rec slog.Record) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.records = append(r.records, rec)
	return nil
}
func (r *recorder) WithAttrs([]slog.Attr) slog.Handler { return r }
func (r *recorder) WithGroup(string) slog.Handler      { return r }

// count is the number of records at exactly level.
func (r *recorder) count(level slog.Level) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, rec := range r.records {
		if rec.Level == level {
			n++
		}
	}
	return n
}

// atLeast is the number of records at level or above.
func (r *recorder) atLeast(level slog.Level) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, rec := range r.records {
		if rec.Level >= level {
			n++
		}
	}
	return n
}

// ---- helpers ----

// twoOfEach is the limits of a test whose subject they are not.
var twoOfEach = aiturns.Limits{Database: 2, Choosing: 2}

func newRunner(f *fakes) *aiturns.Runner { return aiturns.New(f, f, twoOfEach, f.logger()) }

// finish stops the runner, which every test does so that no task outlives
// its bubble.
func finish(t *testing.T, r *aiturns.Runner) {
	t.Helper()
	if err := r.Stop(context.Background()); err != nil {
		t.Fatalf("Stop returned %v", err)
	}
}

// gaps are the times between consecutive calls.
func gaps(calls []moveCall) []time.Duration {
	var out []time.Duration
	for i := 1; i < len(calls); i++ {
		out = append(out, calls[i].at.Sub(calls[i-1].at))
	}
	return out
}

func equalDurations(t *testing.T, got, want []time.Duration) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Fatalf("the gaps between attempts were %v, want %v", got, want)
	}
}

// ---- playing a game ----

func TestPlayReturnsAtOnceAndTheMoveIsMadeByATaskOfItsOwn(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newFakes()
		gate := make(chan struct{})
		f.onMove = func(context.Context, storage.GameID, int) (gameservice.Change, error) {
			<-gate
			return moved(false), nil
		}
		r := newRunner(f)
		r.Play(context.Background(), 7)
		// Play has returned while the move is still being made.
		synctest.Wait()
		if got := f.moveIDs(); !slices.Equal(got, []storage.GameID{7}) {
			t.Fatalf("the moves attempted were %v, want one in game 7", got)
		}
		if got := f.announcedIDs(); len(got) != 0 {
			t.Fatalf("announced %v before the move was made", got)
		}
		close(gate)
		synctest.Wait()
		finish(t, r)
	})
}

func TestAMoveThatLeavesNoAIDueIsAnnouncedOnceAndTheTaskStops(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newFakes()
		f.script(ok(false))
		r := newRunner(f)
		r.Play(context.Background(), 7)
		synctest.Wait()
		time.Sleep(time.Hour)
		synctest.Wait()
		if got := f.moveIDs(); !slices.Equal(got, []storage.GameID{7}) {
			t.Fatalf("the moves attempted were %v, want one", got)
		}
		if got := f.announcedIDs(); !slices.Equal(got, []storage.GameID{7}) {
			t.Fatalf("announced %v, want game 7 once", got)
		}
		finish(t, r)
	})
}

func TestMovesFollowWhileAnotherAIIsDueEachAnnouncedBeforeTheNext(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newFakes()
		f.script(ok(true), ok(true), ok(true), ok(false), ok(false))
		r := newRunner(f)
		r.Play(context.Background(), 3)
		synctest.Wait()
		want := []string{
			"move 3", "announce 3",
			"move 3", "announce 3",
			"move 3", "announce 3",
			"move 3", "announce 3",
		}
		if got := f.calls(); !slices.Equal(got, want) {
			t.Fatalf("the calls were %v, want %v", got, want)
		}
		finish(t, r)
	})
}

// No timer: the moves follow one another at once.
func TestAIMovesFollowWithNoPause(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newFakes()
		f.script(ok(true), ok(true), ok(false))
		r := newRunner(f)
		start := time.Now()
		r.Play(context.Background(), 3)
		synctest.Wait()
		if got := f.moveCalls(); len(got) != 3 {
			t.Fatalf("%d moves attempted, want 3", len(got))
		}
		if took := time.Since(start); took != 0 {
			t.Fatalf("the moves took %v, want no pause", took)
		}
		finish(t, r)
	})
}

// A human is to act, the game is over, or another process made the move. The
// task stops, having stored and announced nothing.
func TestAReadThatFindsNoAIToActEndsTheTaskWithNothingStoredOrAnnounced(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newFakes()
		f.script(result{change: nothing}, ok(false))
		r := newRunner(f)
		r.Play(context.Background(), 3)
		synctest.Wait()
		time.Sleep(time.Hour)
		synctest.Wait()
		if got := f.moveIDs(); len(got) != 1 {
			t.Fatalf("%d moves attempted, want 1", len(got))
		}
		if got := f.storedIDs(); len(got) != 0 {
			t.Fatalf("stored moves in %v, want none", got)
		}
		if got := f.announcedIDs(); len(got) != 0 {
			t.Fatalf("announced %v, want nothing", got)
		}
		finish(t, r)
	})
}

func TestAGameDeletedMeanwhileEndsItsTaskQuietly(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newFakes()
		f.script(ok(true), gone(3), ok(false))
		r := newRunner(f)
		r.Play(context.Background(), 3)
		synctest.Wait()
		time.Sleep(time.Hour)
		synctest.Wait()
		if got := f.moveIDs(); len(got) != 2 {
			t.Fatalf("%d moves attempted, want 2", len(got))
		}
		if n := f.log.atLeast(slog.LevelWarn); n != 0 {
			t.Fatalf("%d warnings or errors logged, want none", n)
		}
		finish(t, r)
	})
}

type ctxKey struct{}

// The task outlives the call that handed over the game, but keeps its values,
// so that its log lines carry the trace id.
func TestTheTaskOutlivesTheCallAndKeepsItsValues(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newFakes()
		gate := make(chan struct{})
		var mu sync.Mutex
		var values []any
		var errs []error
		f.onMove = func(ctx context.Context, _ storage.GameID, n int) (gameservice.Change, error) {
			mu.Lock()
			values = append(values, ctx.Value(ctxKey{}))
			errs = append(errs, ctx.Err())
			mu.Unlock()
			if n == 1 {
				<-gate
				return moved(true), nil
			}
			return moved(false), nil
		}
		ctx, cancel := context.WithCancel(context.WithValue(context.Background(), ctxKey{}, "trace"))
		r := newRunner(f)
		r.Play(ctx, 3)
		synctest.Wait()
		cancel()
		close(gate)
		synctest.Wait()
		mu.Lock()
		defer mu.Unlock()
		if len(values) != 2 {
			t.Fatalf("%d moves attempted after the call ended, want 2", len(values))
		}
		for i := range values {
			if values[i] != "trace" {
				t.Errorf("move %d saw the value %v, want the call's", i+1, values[i])
			}
			if errs[i] != nil {
				t.Errorf("move %d ran with the ended context of the call: %v", i+1, errs[i])
			}
		}
		finish(t, r)
	})
}

func TestTheGameHandedOverIsTheGameMovedAndAnnounced(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newFakes()
		f.script(ok(false), ok(false))
		r := newRunner(f)
		r.Play(context.Background(), 11)
		r.Play(context.Background(), 12)
		synctest.Wait()
		moves := f.moveIDs()
		slices.Sort(moves)
		if !slices.Equal(moves, []storage.GameID{11, 12}) {
			t.Fatalf("moves in %v, want 11 and 12", moves)
		}
		ann := f.announcedIDs()
		slices.Sort(ann)
		if !slices.Equal(ann, []storage.GameID{11, 12}) {
			t.Fatalf("announced %v, want 11 and 12", ann)
		}
		finish(t, r)
	})
}

// ---- when an attempt fails ----

func TestAnAttemptHasThreeSecondsAndIsThenMadeAgain(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newFakes()
		var endedAfter time.Duration
		f.onMove = func(ctx context.Context, _ storage.GameID, n int) (gameservice.Change, error) {
			if n == 1 {
				begun := time.Now()
				<-ctx.Done()
				endedAfter = time.Since(begun)
				return gameservice.Change{}, fmt.Errorf("making the move: %w", ctx.Err())
			}
			return moved(false), nil
		}
		r := newRunner(f)
		r.Play(context.Background(), 3)
		synctest.Wait()
		time.Sleep(time.Minute)
		synctest.Wait()
		if endedAfter != attemptLimit {
			t.Errorf("the attempt's context ended after %v, want %v", endedAfter, attemptLimit)
		}
		calls := f.moveCalls()
		if len(calls) != 2 {
			t.Fatalf("%d attempts, want the one that ran out and one more", len(calls))
		}
		equalDurations(t, gaps(calls), []time.Duration{attemptLimit + 100*time.Millisecond})
		if got := f.announcedIDs(); len(got) != 1 {
			t.Fatalf("announced %v, want the second attempt's move", got)
		}
		if n := f.log.count(slog.LevelError); n != 0 {
			t.Errorf("%d errors logged for a time-out, want a retry and no fault", n)
		}
		finish(t, r)
	})
}

// A context error that did not come from the attempt's own three seconds is
// not a case of running out of time.
func TestAnOtherwiseUnexplainedContextErrorIsAFault(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newFakes()
		f.script(failed(fmt.Errorf("moving: %w", context.DeadlineExceeded)), ok(false))
		r := newRunner(f)
		r.Play(context.Background(), 3)
		synctest.Wait()
		time.Sleep(time.Hour)
		synctest.Wait()
		if got := f.moveIDs(); len(got) != 1 {
			t.Fatalf("%d attempts, want 1", len(got))
		}
		if n := f.log.count(slog.LevelError); n != 1 {
			t.Fatalf("%d errors logged, want 1", n)
		}
		finish(t, r)
	})
}

func TestTheWaitDoublesFromAHundredMillisecondsToFiveSeconds(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newFakes()
		results := make([]result, 0, 10)
		for range 9 {
			results = append(results, unreachable())
		}
		results = append(results, ok(false))
		f.script(results...)
		r := newRunner(f)
		r.Play(context.Background(), 3)
		time.Sleep(time.Minute)
		synctest.Wait()
		calls := f.moveCalls()
		if len(calls) != 10 {
			t.Fatalf("%d attempts, want 10", len(calls))
		}
		equalDurations(t, gaps(calls), []time.Duration{
			100 * time.Millisecond,
			200 * time.Millisecond,
			400 * time.Millisecond,
			800 * time.Millisecond,
			1600 * time.Millisecond,
			3200 * time.Millisecond,
			5 * time.Second,
			5 * time.Second,
			5 * time.Second,
		})
		if got := f.announcedIDs(); len(got) != 1 {
			t.Fatalf("announced %v, want the move once it was made", got)
		}
		finish(t, r)
	})
}

func TestASuccessPutsTheWaitBackToAHundredMilliseconds(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newFakes()
		f.script(
			unreachable(), unreachable(), unreachable(),
			ok(true),
			unreachable(),
			ok(false),
		)
		r := newRunner(f)
		r.Play(context.Background(), 3)
		time.Sleep(time.Minute)
		synctest.Wait()
		calls := f.moveCalls()
		if len(calls) != 6 {
			t.Fatalf("%d attempts, want 6", len(calls))
		}
		equalDurations(t, gaps(calls), []time.Duration{
			100 * time.Millisecond,
			200 * time.Millisecond,
			400 * time.Millisecond,
			0,
			100 * time.Millisecond,
		})
		finish(t, r)
	})
}

func TestEveryKindOfUnreachableDatabaseIsRetried(t *testing.T) {
	t.Parallel()
	for name, err := range map[string]error{
		"the connection was lost":    dropped(),
		"the connection was refused": refused(),
		"the server was shut down": fmt.Errorf("moving: %w",
			&pgconn.PgError{Severity: "FATAL", SeverityUnlocalized: "FATAL", Code: "57P01"}),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				f := newFakes()
				f.script(failed(err), ok(false))
				r := newRunner(f)
				r.Play(context.Background(), 3)
				synctest.Wait()
				time.Sleep(time.Minute)
				synctest.Wait()
				if got := f.moveIDs(); len(got) != 2 {
					t.Fatalf("%d attempts, want 2", len(got))
				}
				if n := f.log.count(slog.LevelError); n != 0 {
					t.Fatalf("%d errors logged, want none", n)
				}
				finish(t, r)
			})
		})
	}
}

func TestOnlyTheFirstFailureOfARunIsLoggedAsAWarning(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newFakes()
		f.script(unreachable(), unreachable(), unreachable(), unreachable(), unreachable(), ok(false))
		r := newRunner(f)
		r.Play(context.Background(), 3)
		time.Sleep(time.Minute)
		synctest.Wait()
		if n := f.log.count(slog.LevelWarn); n != 1 {
			t.Fatalf("%d warnings logged for five failures, want 1", n)
		}
		if n := f.log.count(slog.LevelError); n != 0 {
			t.Fatalf("%d errors logged, want none", n)
		}
		finish(t, r)
	})
}

func TestARetryingTaskKeepsTryingUntilTheServerStops(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newFakes()
		f.onMove = func(context.Context, storage.GameID, int) (gameservice.Change, error) {
			return gameservice.Change{}, dropped()
		}
		r := newRunner(f)
		r.Play(context.Background(), 3)
		time.Sleep(time.Hour)
		synctest.Wait()
		before := len(f.moveCalls())
		// From the cap on, one attempt every five seconds: 720 in an hour,
		// less the few spent climbing to it.
		if before < 700 || before > 730 {
			t.Fatalf("%d attempts in an hour, want about 720", before)
		}
		finish(t, r)
		synctest.Wait()
		time.Sleep(time.Hour)
		synctest.Wait()
		if after := len(f.moveCalls()); after != before {
			t.Fatalf("%d attempts after the stop", after-before)
		}
		if n := f.log.count(slog.LevelError); n != 0 {
			t.Fatalf("%d errors logged, want none", n)
		}
	})
}

func TestAFaultIsLoggedOnceAndEndsTheTaskWithNoFurtherAttempt(t *testing.T) {
	t.Parallel()
	for name, res := range map[string]result{
		"a plain error": plainFault(),
		"an error the database returned for a statement": failed(fmt.Errorf("moving: %w",
			&pgconn.PgError{Severity: "ERROR", SeverityUnlocalized: "ERROR", Code: "23505"})),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				f := newFakes()
				f.script(res, ok(false))
				r := newRunner(f)
				r.Play(context.Background(), 3)
				synctest.Wait()
				time.Sleep(time.Hour)
				synctest.Wait()
				if got := f.moveIDs(); len(got) != 1 {
					t.Fatalf("%d attempts, want 1", len(got))
				}
				if n := f.log.count(slog.LevelError); n != 1 {
					t.Fatalf("%d errors logged, want 1", n)
				}
				if got := f.announcedIDs(); len(got) != 0 {
					t.Fatalf("announced %v after a fault", got)
				}
				finish(t, r)
			})
		})
	}
}

// A fault ends one task and nothing else: the next game handed over is played.
func TestAFaultInOneGameDoesNotStopTheRunner(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newFakes()
		f.onMove = func(_ context.Context, id storage.GameID, _ int) (gameservice.Change, error) {
			if id == 1 {
				return gameservice.Change{}, fault()
			}
			return moved(false), nil
		}
		r := newRunner(f)
		r.Play(context.Background(), 1)
		synctest.Wait()
		r.Play(context.Background(), 2)
		synctest.Wait()
		if got := f.announcedIDs(); !slices.Equal(got, []storage.GameID{2}) {
			t.Fatalf("announced %v, want game 2", got)
		}
		finish(t, r)
	})
}

func TestAnAnnouncementHasThreeSecondsAndItsFailureFailsNothing(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newFakes()
		f.script(ok(true), ok(false))
		var endedAfter time.Duration
		f.onNotify = func(ctx context.Context, _ storage.GameID, n int) error {
			if n == 1 {
				begun := time.Now()
				<-ctx.Done()
				endedAfter = time.Since(begun)
				return ctx.Err()
			}
			return nil
		}
		r := newRunner(f)
		r.Play(context.Background(), 3)
		time.Sleep(time.Minute)
		synctest.Wait()
		if endedAfter != attemptLimit {
			t.Errorf("the announcement's context ended after %v, want %v", endedAfter, attemptLimit)
		}
		if got := f.moveIDs(); len(got) != 2 {
			t.Fatalf("%d moves attempted, want the task to go on to the next", len(got))
		}
		if got := f.announcedIDs(); len(got) != 1 {
			t.Fatalf("%d announcements succeeded, want the second", len(got))
		}
		finish(t, r)
	})
}

func TestAFailedAnnouncementIsLoggedAndTheTaskGoesOn(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newFakes()
		f.script(ok(true), ok(true), ok(false))
		f.onNotify = func(context.Context, storage.GameID, int) error { return errors.New("the channel is down") }
		r := newRunner(f)
		r.Play(context.Background(), 3)
		synctest.Wait()
		time.Sleep(time.Hour)
		synctest.Wait()
		if got := f.moveIDs(); len(got) != 3 {
			t.Fatalf("%d moves attempted, want 3", len(got))
		}
		if n := f.log.atLeast(slog.LevelWarn); n < 3 {
			t.Fatalf("%d failures logged for three failed announcements, want each logged", n)
		}
		finish(t, r)
	})
}

// ---- stopping ----

func TestStopWithNothingRunningReturnsAtOnce(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		r := newRunner(newFakes())
		start := time.Now()
		if err := r.Stop(context.Background()); err != nil {
			t.Fatalf("Stop returned %v", err)
		}
		if err := r.Stop(context.Background()); err != nil {
			t.Fatalf("a second Stop returned %v", err)
		}
		if took := time.Since(start); took != 0 {
			t.Fatalf("Stop took %v", took)
		}
	})
}

func TestPlayAfterStopDoesNothing(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newFakes()
		f.script(ok(false))
		r := newRunner(f)
		finish(t, r)
		r.Play(context.Background(), 3)
		synctest.Wait()
		time.Sleep(time.Minute)
		synctest.Wait()
		if got := f.moveIDs(); len(got) != 0 {
			t.Fatalf("moves attempted in %v after the stop", got)
		}
		if got := f.announcedIDs(); len(got) != 0 {
			t.Fatalf("announced %v after the stop", got)
		}
	})
}

func TestRecoverAfterStopDoesNothing(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newFakes()
		f.onList = func(context.Context, int) ([]storage.GameID, error) { return []storage.GameID{1}, nil }
		r := newRunner(f)
		finish(t, r)
		r.Recover(context.Background())
		if got := f.moveIDs(); len(got) != 0 {
			t.Fatalf("moves attempted in %v after the stop", got)
		}
	})
}

// A store in hand is finished and announced, and Stop returns only after that;
// no further move is begun.
func TestAStoreInHandIsFinishedAndAnnouncedBeforeStopReturnsAndNoMoreIsBegun(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newFakes()
		moveGate := make(chan struct{})
		announceGate := make(chan struct{})
		f.script(ok(true), ok(true))
		f.onStore = func(context.Context, storage.GameID) { <-moveGate }
		f.onNotify = func(context.Context, storage.GameID, int) error {
			<-announceGate
			return nil
		}
		r := newRunner(f)
		r.Play(context.Background(), 3)
		synctest.Wait()

		stopped := make(chan error, 1)
		go func() { stopped <- r.Stop(context.Background()) }()
		synctest.Wait()
		select {
		case err := <-stopped:
			t.Fatalf("Stop returned %v while a move was in hand", err)
		default:
		}

		close(moveGate)
		synctest.Wait()
		select {
		case err := <-stopped:
			t.Fatalf("Stop returned %v before the move was announced", err)
		default:
		}
		if got := f.calls(); !slices.Equal(got, []string{"move 3", "announce 3"}) {
			t.Fatalf("the calls were %v, want the move and its announcement", got)
		}

		close(announceGate)
		synctest.Wait()
		select {
		case err := <-stopped:
			if err != nil {
				t.Fatalf("Stop returned %v", err)
			}
		default:
			t.Fatal("Stop did not return once the move was announced")
		}
		if got := f.announcedIDs(); !slices.Equal(got, []storage.GameID{3}) {
			t.Fatalf("announced %v, want the move in hand", got)
		}
		if got := f.moveIDs(); len(got) != 1 {
			t.Fatalf("%d moves begun, want none after the stop", len(got)-1)
		}
	})
}

func TestATaskWaitingToTryAgainGivesUpAtOnce(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newFakes()
		f.onMove = func(context.Context, storage.GameID, int) (gameservice.Change, error) {
			return gameservice.Change{}, dropped()
		}
		r := newRunner(f)
		r.Play(context.Background(), 3)
		// Wait until the task is in a long wait.
		time.Sleep(20 * time.Second)
		synctest.Wait()
		before := len(f.moveCalls())
		start := time.Now()
		if err := r.Stop(context.Background()); err != nil {
			t.Fatalf("Stop returned %v", err)
		}
		if took := time.Since(start); took != 0 {
			t.Fatalf("Stop waited %v for a task that was only waiting", took)
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		if after := len(f.moveCalls()); after != before {
			t.Fatalf("%d attempts after the stop", after-before)
		}
	})
}

func TestStopReturnsAnErrorWhenItsContextEndsFirst(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newFakes()
		gate := make(chan struct{})
		// A move that does not answer to its context.
		f.onMove = func(context.Context, storage.GameID, int) (gameservice.Change, error) {
			<-gate
			return moved(false), nil
		}
		r := newRunner(f)
		r.Play(context.Background(), 3)
		synctest.Wait()

		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		start := time.Now()
		err := r.Stop(ctx)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("Stop returned %v, want the context's error", err)
		}
		if took := time.Since(start); took != 10*time.Second {
			t.Fatalf("Stop returned after %v, want 10s", took)
		}

		close(gate)
		synctest.Wait()
		if err := r.Stop(context.Background()); err != nil {
			t.Fatalf("a later Stop returned %v once the move was done", err)
		}
	})
}

func TestStopWithAnEndedContextReturnsAnErrorWhileAMoveIsInHand(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newFakes()
		gate := make(chan struct{})
		f.onMove = func(context.Context, storage.GameID, int) (gameservice.Change, error) {
			<-gate
			return moved(false), nil
		}
		r := newRunner(f)
		r.Play(context.Background(), 3)
		synctest.Wait()
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if err := r.Stop(ctx); !errors.Is(err, context.Canceled) {
			t.Fatalf("Stop returned %v, want the context's error", err)
		}
		close(gate)
		synctest.Wait()
		finish(t, r)
	})
}

// ---- the start-up list ----

func TestRecoverPlaysEachListedGameOneAtATime(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newFakes()
		f.onList = func(context.Context, int) ([]storage.GameID, error) {
			return []storage.GameID{1, 2, 3}, nil
		}
		perGame := map[storage.GameID]int{}
		f.onMove = func(_ context.Context, id storage.GameID, _ int) (gameservice.Change, error) {
			// Each move takes a moment, so that games played together would
			// overlap.
			time.Sleep(time.Second)
			f.mu.Lock()
			perGame[id]++
			n := perGame[id]
			f.mu.Unlock()
			if id == 1 && n == 1 {
				return moved(true), nil
			}
			return moved(false), nil
		}
		r := newRunner(f)
		r.Recover(context.Background())
		// Recover has returned: every game was attempted.
		want := []string{
			"move 1", "announce 1", "move 1", "announce 1",
			"move 2", "announce 2",
			"move 3", "announce 3",
		}
		if got := f.calls(); !slices.Equal(got, want) {
			t.Fatalf("the calls were %v, want %v", got, want)
		}
		if p := f.peak(); p != 1 {
			t.Fatalf("%d attempts at once, want games played one at a time", p)
		}
		finish(t, r)
	})
}

// The list names the games in which a move may be due; each is attempted and
// the attempt finds out.
func TestRecoverAttemptsEveryListedGameEvenWhenNoneChanges(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newFakes()
		f.onList = func(context.Context, int) ([]storage.GameID, error) {
			return []storage.GameID{4, 5, 6}, nil
		}
		r := newRunner(f)
		r.Recover(context.Background())
		if got := f.moveIDs(); !slices.Equal(got, []storage.GameID{4, 5, 6}) {
			t.Fatalf("attempts in %v, want 4, 5 and 6", got)
		}
		if got := f.announcedIDs(); len(got) != 0 {
			t.Fatalf("announced %v, want nothing", got)
		}
		finish(t, r)
	})
}

func TestRecoverWithNoGamesListedReturns(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newFakes()
		r := newRunner(f)
		r.Recover(context.Background())
		if got := f.moveIDs(); len(got) != 0 {
			t.Fatalf("attempts in %v, want none", got)
		}
		if got := len(f.listCalls()); got != 1 {
			t.Fatalf("the list was read %d times, want once", got)
		}
		finish(t, r)
	})
}

func TestARecoveredGameDeletedMeanwhileDoesNotStopTheRest(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newFakes()
		f.onList = func(context.Context, int) ([]storage.GameID, error) {
			return []storage.GameID{1, 2}, nil
		}
		f.onMove = func(_ context.Context, id storage.GameID, _ int) (gameservice.Change, error) {
			if id == 1 {
				return gameservice.Change{}, fmt.Errorf("moving: %w", storage.ErrNoGame)
			}
			return moved(false), nil
		}
		r := newRunner(f)
		r.Recover(context.Background())
		if got := f.announcedIDs(); !slices.Equal(got, []storage.GameID{2}) {
			t.Fatalf("announced %v, want game 2", got)
		}
		if n := f.log.atLeast(slog.LevelWarn); n != 0 {
			t.Fatalf("%d warnings or errors logged, want none", n)
		}
		finish(t, r)
	})
}

func TestTheListIsReadAgainAfterAnOutage(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newFakes()
		f.onList = func(_ context.Context, n int) ([]storage.GameID, error) {
			if n <= 3 {
				return nil, dropped()
			}
			return []storage.GameID{9}, nil
		}
		f.script(ok(false))
		r := newRunner(f)
		r.Recover(context.Background())
		lists := f.listCalls()
		if len(lists) != 4 {
			t.Fatalf("the list was read %d times, want 4", len(lists))
		}
		var got []time.Duration
		for i := 1; i < len(lists); i++ {
			got = append(got, lists[i].Sub(lists[i-1]))
		}
		equalDurations(t, got, []time.Duration{100 * time.Millisecond, 200 * time.Millisecond, 400 * time.Millisecond})
		if ids := f.moveIDs(); !slices.Equal(ids, []storage.GameID{9}) {
			t.Fatalf("attempts in %v, want game 9", ids)
		}
		if n := f.log.count(slog.LevelWarn); n != 1 {
			t.Fatalf("%d warnings logged, want 1", n)
		}
		if n := f.log.count(slog.LevelError); n != 0 {
			t.Fatalf("%d errors logged, want none", n)
		}
		finish(t, r)
	})
}

func TestAListReadHasThreeSecondsAndIsThenReadAgain(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newFakes()
		var endedAfter time.Duration
		f.onList = func(ctx context.Context, n int) ([]storage.GameID, error) {
			if n == 1 {
				begun := time.Now()
				<-ctx.Done()
				endedAfter = time.Since(begun)
				return nil, fmt.Errorf("listing: %w", ctx.Err())
			}
			return []storage.GameID{9}, nil
		}
		r := newRunner(f)
		r.Recover(context.Background())
		if endedAfter != attemptLimit {
			t.Errorf("the read's context ended after %v, want %v", endedAfter, attemptLimit)
		}
		lists := f.listCalls()
		if len(lists) != 2 || lists[1].Sub(lists[0]) != attemptLimit+100*time.Millisecond {
			t.Fatalf("the list was read at %v, want a second read 100ms after the first ran out", lists)
		}
		if ids := f.moveIDs(); !slices.Equal(ids, []storage.GameID{9}) {
			t.Fatalf("attempts in %v, want game 9", ids)
		}
		finish(t, r)
	})
}

func TestTheListIsGivenUpAfterAFault(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newFakes()
		f.onList = func(context.Context, int) ([]storage.GameID, error) { return nil, fault() }
		r := newRunner(f)
		r.Recover(context.Background())
		time.Sleep(time.Hour)
		synctest.Wait()
		if got := len(f.listCalls()); got != 1 {
			t.Fatalf("the list was read %d times, want once", got)
		}
		if got := f.moveIDs(); len(got) != 0 {
			t.Fatalf("attempts in %v after a fault, want none", got)
		}
		if n := f.log.count(slog.LevelError); n != 1 {
			t.Fatalf("%d errors logged, want 1", n)
		}
		finish(t, r)
	})
}

func TestRecoverReturnsWhenItsContextEndsWhileWaitingToReadAgain(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newFakes()
		f.onList = func(context.Context, int) ([]storage.GameID, error) { return nil, dropped() }
		r := newRunner(f)
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() {
			r.Recover(ctx)
			close(done)
		}()
		time.Sleep(30 * time.Second)
		synctest.Wait()
		select {
		case <-done:
			t.Fatal("Recover returned while the database was down")
		default:
		}
		cancel()
		synctest.Wait()
		select {
		case <-done:
		default:
			t.Fatal("Recover did not return when its context ended")
		}
		before := len(f.listCalls())
		time.Sleep(time.Minute)
		synctest.Wait()
		if after := len(f.listCalls()); after != before {
			t.Fatalf("the list was read %d more times after the context ended", after-before)
		}
		finish(t, r)
	})
}

func TestRecoverReturnsWhenItsContextEndsBetweenGames(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newFakes()
		f.onList = func(context.Context, int) ([]storage.GameID, error) {
			return []storage.GameID{1, 2, 3}, nil
		}
		ctx, cancel := context.WithCancel(context.Background())
		f.onMove = func(context.Context, storage.GameID, int) (gameservice.Change, error) {
			return moved(false), nil
		}
		// The context ends during the first game's last step.
		f.onStore = func(_ context.Context, id storage.GameID) {
			if id == 1 {
				cancel()
			}
		}
		r := newRunner(f)
		r.Recover(ctx)
		if got := f.moveIDs(); !slices.Equal(got, []storage.GameID{1}) {
			t.Fatalf("attempts in %v, want only the game in hand", got)
		}
		finish(t, r)
	})
}

func TestStopEndsARecoveryBetweenGames(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newFakes()
		f.onList = func(context.Context, int) ([]storage.GameID, error) {
			return []storage.GameID{1, 2, 3}, nil
		}
		gate := make(chan struct{})
		f.onMove = func(context.Context, storage.GameID, int) (gameservice.Change, error) {
			return moved(false), nil
		}
		f.onStore = func(context.Context, storage.GameID) { <-gate }
		r := newRunner(f)
		recovered := make(chan struct{})
		go func() {
			r.Recover(context.Background())
			close(recovered)
		}()
		synctest.Wait()

		stopped := make(chan error, 1)
		go func() { stopped <- r.Stop(context.Background()) }()
		synctest.Wait()
		select {
		case err := <-stopped:
			t.Fatalf("Stop returned %v while a move was in hand", err)
		default:
		}
		close(gate)
		synctest.Wait()
		if err := <-stopped; err != nil {
			t.Fatalf("Stop returned %v", err)
		}
		<-recovered
		if got := f.moveIDs(); !slices.Equal(got, []storage.GameID{1}) {
			t.Fatalf("attempts in %v, want only the game in hand", got)
		}
		if got := f.announcedIDs(); !slices.Equal(got, []storage.GameID{1}) {
			t.Fatalf("announced %v, want the move in hand", got)
		}
	})
}
