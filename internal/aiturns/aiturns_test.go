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

const attemptLimit = 3 * time.Second

// twoOfEach is the limits of a test whose subject they are not.
var twoOfEach = aiturns.Limits{Database: 2, Choosing: 2}

// moved is the change of an AI move that was made.
func moved(aiDue bool) gameservice.Change {
	return gameservice.Change{
		Version: 2, Events: []engine.Event{engine.BidMade{}}, AIDue: aiDue,
		Waited: []engine.PlayerID{4, 9}, Lobby: true,
	}
}

func dropped() error { return fmt.Errorf("making the move: %w", pgconn.ErrConnClosed) }
func fault() error   { return errors.New("the move could not be stored") }
func gone() error    { return fmt.Errorf("reading: %w", storage.ErrNoGame) }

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

// ---- playing a game ----

// An AI's move changes whom the game waits on as a person's does, and no call's
// handler is there to say so.
func TestMovesFollowWhileAnAIIsDueEachAnnouncedBeforeTheNext(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		g, r := newGate(t, twoOfEach)
		start := time.Now()
		play(r, 1)
		for _, aiDue := range []bool{true, true, false} {
			g.ok("read 1", "choose 1")
			g.end("store 1", answer{aiDue: aiDue})
			g.want("announce 1")
			if c := g.find("announce 1"); !slices.Equal(c.waited, []engine.PlayerID{4, 9}) || !c.lobby {
				t.Errorf("announced waiting on %v, the lobby %v; want the move's own", c.waited, c.lobby)
			}
			g.ok("announce 1")
		}
		if took := time.Since(start); took != 0 {
			t.Errorf("the moves took %v, want no pause", took)
		}
		time.Sleep(time.Hour)
		g.want()
	})
}

type ctxKey struct{}

// The task outlives the call that handed over the game, but keeps its values,
// so that its log lines carry the trace id.
func TestTheTaskOutlivesTheCallAndKeepsItsValues(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		g, r := newGate(t, twoOfEach)
		ctx, cancel := context.WithCancel(context.WithValue(context.Background(), ctxKey{}, "trace"))
		r.Play(ctx, 1)
		g.want("read 1")
		cancel()
		for _, name := range []string{"read 1", "choose 1", "store 1", "announce 1"} {
			if c := g.find(name); c.kind != choosing && (c.ctx.Err() != nil || c.ctx.Value(ctxKey{}) != "trace") {
				t.Errorf("%s has the error %v and the value %v; want none, and the call's", name, c.ctx.Err(), c.ctx.Value(ctxKey{}))
			}
			g.ok(name)
		}
	})
}

// Waiting cures none of these, and the next game is played all the same.
func TestWhatEndsATask(t *testing.T) {
	t.Parallel()
	steps := []string{"read 1", "choose 1", "store 1"}
	for _, c := range []struct {
		name   string
		at     int // the step that fails
		err    error
		errors int
	}{
		{"a game deleted meanwhile", 0, gone(), 0},
		{"a fault of the read", 0, fault(), 1},
		{"a fault of the choice", 1, fault(), 1},
		{"a fault of the store", 2, fault(), 1},
		// It did not come from the three seconds of the read.
		{"a context error of another cause", 0, fmt.Errorf("reading: %w", context.DeadlineExceeded), 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				g, r := newGate(t, twoOfEach)
				play(r, 1)
				g.ok(steps[:c.at]...)
				g.end(steps[c.at], answer{err: c.err})
				time.Sleep(time.Hour)
				g.want()
				if n := g.log.atLeast(slog.LevelWarn); n != c.errors || g.log.count(slog.LevelError) != c.errors {
					t.Errorf("%d warnings and errors logged, want %d errors alone", n, c.errors)
				}
				play(r, 2)
				g.want("read 2")
			})
		})
	}
}

// ---- when the database cannot be reached ----

func TestAnOutageIsWaitedOutHoweverLongItLasts(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		g, r := newGate(t, twoOfEach)
		play(r, 1)
		for _, wait := range []time.Duration{100, 200, 400, 800, 1600, 3200, 5000, 5000, 5000} {
			g.end("read 1", answer{err: dropped()})
			waitsThen(t, g, "read 1", wait*time.Millisecond)
		}
		g.ok("read 1", "choose 1", "store 1", "announce 1")
		g.want()
		if n := g.log.atLeast(slog.LevelWarn); n != 1 {
			t.Errorf("%d warnings and errors logged, want 1 for the whole outage", n)
		}
	})
}

func TestACallThatRunsOutOfItsThreeSecondsIsMadeAgain(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, again string }{{"read 1", "read 1"}, {"store 1", "read 1"}, {"list", "list"}} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				g, r := newGate(t, twoOfEach)
				if c.name == "list" {
					recovering(context.Background(), r)
				} else {
					play(r, 1)
				}
				if c.name == "store 1" {
					g.ok("read 1", "choose 1")
				}
				slow := g.find(c.name)
				requireThreeSeconds(t, slow)
				<-slow.ctx.Done()
				g.end(c.name, answer{err: fmt.Errorf("asking: %w", slow.ctx.Err())})
				waitsThen(t, g, c.again, 100*time.Millisecond)
				if n := g.log.count(slog.LevelError); n != 0 {
					t.Errorf("%d errors logged, want none", n)
				}
			})
		})
	}
}

// The move has been stored: a stream learns of it by itself.
func TestAnAnnouncementThatFailsIsLoggedAndTheTaskGoesOn(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		g, r := newGate(t, twoOfEach)
		play(r, 1)
		g.ok("read 1", "choose 1")
		g.end("store 1", answer{aiDue: true})
		slow := g.find("announce 1")
		requireThreeSeconds(t, slow)
		<-slow.ctx.Done()
		g.end("announce 1", answer{err: slow.ctx.Err()})
		g.want("read 1")
		if n := g.log.count(slog.LevelWarn); n != 1 {
			t.Errorf("%d warnings logged, want 1", n)
		}
	})
}

// ---- the start-up list ----

// However one game ends, the next is played.
func TestRecoverPlaysEveryListedGameOneAtATime(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		g, r := newGate(t, twoOfEach)
		done := recovering(context.Background(), r)
		g.end("list", answer{ids: []storage.GameID{1, 2, 3, 4, 5}})
		g.want("read 1")
		g.ok("read 1", "choose 1")
		g.end("store 1", answer{aiDue: true})
		g.ok("announce 1")
		for i, end := range []answer{{noAI: true}, {err: fault()}, {err: gone()}, {panics: true}, {noAI: true}} {
			name := fmt.Sprintf("read %d", i+1)
			g.want(name)
			if hasReturned(done) {
				t.Fatalf("Recover returned before %q ended", name)
			}
			g.end(name, end)
		}
		g.want()
		if !hasReturned(done) {
			t.Error("Recover has not returned")
		}
	})
}

func TestTheListIsReadAgainAfterAnOutage(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		g, r := newGate(t, twoOfEach)
		recovering(context.Background(), r)
		for _, wait := range []time.Duration{100, 200, 400, 800, 1600, 3200, 5000, 5000} {
			g.end("list", answer{err: dropped()})
			waitsThen(t, g, "list", wait*time.Millisecond)
		}
		g.end("list", answer{ids: []storage.GameID{9}})
		g.want("read 9")
		if n := g.log.atLeast(slog.LevelWarn); n != 1 {
			t.Errorf("%d warnings and errors logged, want 1", n)
		}
	})
}

func TestTheListIsGivenUpAfterAFault(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		g, r := newGate(t, twoOfEach)
		done := recovering(context.Background(), r)
		g.end("list", answer{err: fault()})
		if !hasReturned(done) {
			t.Error("Recover has not returned")
		}
		if n := g.log.count(slog.LevelError); n != 1 {
			t.Errorf("%d errors logged, want 1", n)
		}
	})
}
