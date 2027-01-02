package aiturns_test

import (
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

// waitsThen requires no call to begin until d has passed, and the one named to
// begin then.
func waitsThen(t *testing.T, g *gate, name string, d time.Duration) {
	t.Helper()
	g.want()
	time.Sleep(d - time.Millisecond)
	g.want()
	time.Sleep(time.Millisecond)
	g.want(name)
}

// Reads that succeed between failed stores neither reset the
// wait nor earn another warning; only a stored move does.
func TestOnlyAStoredMoveResetsTheWaitAndTheWarning(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		g, r := newGate(t, twoOfEach)
		play(r, 1)
		for _, wait := range []time.Duration{100, 200, 400, 800} {
			g.ok("read 1", "choose 1")
			g.end("store 1", answer{err: dropped()})
			waitsThen(t, g, "read 1", wait*time.Millisecond)
		}
		// A stale choice stores nothing, and so resets nothing.
		g.ok("read 1", "choose 1")
		g.end("store 1", answer{err: stale()})
		g.want("read 1")
		g.ok("read 1", "choose 1")
		g.end("store 1", answer{err: dropped()})
		waitsThen(t, g, "read 1", 1600*time.Millisecond)
		if n := g.log.count(slog.LevelWarn); n != 1 {
			t.Fatalf("%d warnings for failures with no move stored between them, want 1", n)
		}

		g.ok("read 1", "choose 1")
		g.end("store 1", answer{aiDue: true})
		g.ok("announce 1")
		g.end("read 1", answer{err: dropped()})
		waitsThen(t, g, "read 1", 100*time.Millisecond)
		g.ok("read 1", "choose 1")
		g.end("store 1", answer{err: dropped()})
		waitsThen(t, g, "read 1", 200*time.Millisecond)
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

// A task that plays on for a hand-over, after an attempt that
// stored nothing and would have ended it, keeps its wait and its warning.
func TestAHandOverThatKeepsTheTaskOnDoesNotResetTheWaitOrTheWarning(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		g, r := newGate(t, twoOfEach)
		play(r, 1)
		g.end("read 1", answer{err: dropped()})
		waitsThen(t, g, "read 1", 100*time.Millisecond)
		play(r, 1)
		g.end("read 1", answer{noAI: true})
		g.want("read 1")
		g.end("read 1", answer{err: dropped()})
		waitsThen(t, g, "read 1", 200*time.Millisecond)
		if n := g.log.count(slog.LevelWarn); n != 1 {
			t.Errorf("%d warnings for failures with no move stored between them, want 1", n)
		}
	})
}
