package aiturns_test

import (
	"context"
	"fmt"
	"log/slog"
	"testing"
	"testing/synctest"
	"time"

	"github.com/robpatriot/nommie/internal/gameservice"
)

func stale() error {
	return fmt.Errorf("storing the move: %w", gameservice.VersionConflictError{Sent: 2, Current: 3})
}

// Criterion 14.
func TestAStaleChoiceIsReadAgainAtOnceWithNothingLoggedOrAnnounced(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		g, r := newGate(t, twoOfEach)
		play(r, 1)
		start := time.Now()
		for range 5 {
			g.ok("read 1", "choose 1")
			g.end("store 1", answer{err: stale()})
			g.want("read 1")
		}
		if took := time.Since(start); took != 0 {
			t.Errorf("the reads followed after %v, want at once", took)
		}
		if n := g.log.atLeast(slog.LevelDebug); n != 0 {
			t.Errorf("%d records logged, want none", n)
		}
		if n := g.count("announce 1"); n != 0 {
			t.Errorf("%d announcements, want none", n)
		}
		g.ok("read 1", "choose 1", "store 1", "announce 1")
		g.want()
	})
}

// waitsThen requires no read to begin until d has passed, and one to begin then.
func waitsThen(t *testing.T, g *gate, d time.Duration) {
	t.Helper()
	g.want()
	time.Sleep(d - time.Millisecond)
	g.want()
	time.Sleep(time.Millisecond)
	g.want("read 1")
}

// Criterion 15: reads that succeed between failed stores neither reset the
// wait nor earn another warning; only a stored move does.
func TestOnlyAStoredMoveResetsTheWaitAndTheWarning(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		g, r := newGate(t, twoOfEach)
		play(r, 1)
		for _, wait := range []time.Duration{100, 200, 400, 800} {
			g.ok("read 1", "choose 1")
			g.end("store 1", answer{err: dropped()})
			waitsThen(t, g, wait*time.Millisecond)
		}
		// A stale choice stores nothing, and so resets nothing.
		g.ok("read 1", "choose 1")
		g.end("store 1", answer{err: stale()})
		g.want("read 1")
		g.ok("read 1", "choose 1")
		g.end("store 1", answer{err: dropped()})
		waitsThen(t, g, 1600*time.Millisecond)
		if n := g.log.count(slog.LevelWarn); n != 1 {
			t.Fatalf("%d warnings for failures with no move stored between them, want 1", n)
		}

		g.ok("read 1", "choose 1")
		g.end("store 1", answer{aiDue: true})
		g.ok("announce 1")
		g.end("read 1", answer{err: dropped()})
		waitsThen(t, g, 100*time.Millisecond)
		g.ok("read 1", "choose 1")
		g.end("store 1", answer{err: dropped()})
		waitsThen(t, g, 200*time.Millisecond)
		if n := g.log.count(slog.LevelWarn); n != 2 {
			t.Errorf("%d warnings, want 2: one for each run of failures", n)
		}
		if n := g.log.atLeast(slog.LevelError); n != 0 {
			t.Errorf("%d errors, want none", n)
		}
		if n := g.count("announce 1"); n != 1 {
			t.Errorf("%d announcements, want 1", n)
		}
	})
}

// Criterion 15: a task that plays on for a hand-over, after an attempt that
// stored nothing and would have ended it, keeps its wait and its warning.
func TestAHandOverThatKeepsTheTaskOnDoesNotResetTheWaitOrTheWarning(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		end  answer
	}{
		{"a read that finds no AI due", answer{noAI: true}},
		{"a fault", answer{err: fault()}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				g, r := newGate(t, twoOfEach)
				play(r, 1)
				for _, wait := range []time.Duration{100, 200, 400} {
					g.end("read 1", answer{err: dropped()})
					waitsThen(t, g, wait*time.Millisecond)
				}
				play(r, 1)
				g.end("read 1", c.end)
				g.want("read 1")
				g.end("read 1", answer{err: dropped()})
				waitsThen(t, g, 800*time.Millisecond)
				if n := g.log.count(slog.LevelWarn); n != 1 {
					t.Fatalf("%d warnings for failures with no move stored between them, want 1", n)
				}

				g.ok("read 1", "choose 1")
				g.end("store 1", answer{aiDue: true})
				g.ok("announce 1")
				g.end("read 1", answer{err: dropped()})
				waitsThen(t, g, 100*time.Millisecond)
				if n := g.log.count(slog.LevelWarn); n != 2 {
					t.Errorf("%d warnings, want 2: one for each run of failures", n)
				}
			})
		})
	}
}

// Criterion 15: a store that runs out of its three seconds is followed by the
// wait and a new attempt from its read.
func TestAStoreThatRunsOutOfTimeIsAttemptedAgainFromItsRead(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		g, r := newGate(t, twoOfEach)
		play(r, 1)
		g.ok("read 1", "choose 1")
		c := g.find("store 1")
		<-c.ctx.Done()
		g.end("store 1", answer{err: fmt.Errorf("storing: %w", c.ctx.Err())})
		waitsThen(t, g, 100*time.Millisecond)
		if n := g.log.atLeast(slog.LevelError); n != 0 {
			t.Errorf("%d errors, want none", n)
		}
	})
}

// A choice or a store that fails for another reason than an outage is a fault.
func TestAFaultInTheChoiceOrTheStoreIsLoggedAndEndsTheTask(t *testing.T) {
	t.Parallel()
	for _, failing := range []string{"choose 1", "store 1"} {
		t.Run(failing, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				g, r := newGate(t, twoOfEach)
				r.Play(context.Background(), 1)
				g.ok("read 1")
				if failing == "store 1" {
					g.ok("choose 1")
				}
				g.end(failing, answer{err: fault()})
				time.Sleep(time.Hour)
				g.want()
				if n := g.log.count(slog.LevelError); n != 1 {
					t.Errorf("%d errors logged, want 1", n)
				}
				if failing == "choose 1" && g.count("store 1") != 0 {
					t.Error("a move that was not chosen was stored")
				}
				if n := g.count("announce 1"); n != 0 {
					t.Errorf("%d announcements, want none", n)
				}
			})
		})
	}
}
