package aiturns_test

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/robpatriot/nommie/internal/aiturns"
	"github.com/robpatriot/nommie/internal/storage"
)

var oneOfEach = aiturns.Limits{Database: 1, Choosing: 1}

// stopping calls Stop and returns a channel that receives its result.
func stopping(r *aiturns.Runner) <-chan error {
	stopped := make(chan error, 1)
	go func() { stopped <- r.Stop(context.Background()) }()
	synctest.Wait()
	return stopped
}

func requireStopped(t *testing.T, stopped <-chan error) {
	t.Helper()
	synctest.Wait()
	select {
	case err := <-stopped:
		if err != nil {
			t.Fatalf("Stop returned %v", err)
		}
	default:
		t.Fatal("Stop has not returned")
	}
}

func requireStillStopping(t *testing.T, stopped <-chan error) {
	t.Helper()
	synctest.Wait()
	select {
	case err := <-stopped:
		t.Fatalf("Stop returned %v with a step in hand", err)
	default:
	}
}

// Criterion 21: a choice in hand is waited for and its move is dropped.
func TestAChoiceInHandIsWaitedForAndDroppedByStop(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		g, r := newGate(t, twoOfEach)
		play(r, 1)
		g.ok("read 1")
		stopped := stopping(r)
		time.Sleep(time.Hour)
		requireStillStopping(t, stopped)
		g.ok("choose 1")
		g.want()
		requireStopped(t, stopped)
		if n := g.count("store 1"); n != 0 {
			t.Errorf("%d stores after Stop, want none", n)
		}
	})
}

// Criterion 21: a read in hand is not followed by a choice.
func TestNoChoiceBeginsAfterStop(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		g, r := newGate(t, twoOfEach)
		play(r, 1)
		stopped := stopping(r)
		requireStillStopping(t, stopped)
		g.ok("read 1")
		g.want()
		requireStopped(t, stopped)
		if n := g.count("choose 1"); n != 0 {
			t.Errorf("%d choices after Stop, want none", n)
		}
	})
}

// Criterion 21: a task waiting for a place gives up. A place coming free and
// the stop can be ready together, so each case is tried many times.
func TestATaskWaitingForAPlaceGivesUpWhenTheRunnerStops(t *testing.T) {
	t.Parallel()
	for range 30 {
		synctest.Test(t, func(t *testing.T) {
			g, r := newGate(t, oneOfEach)
			play(r, 1)
			g.ok("read 1")
			play(r, 2)
			g.ok("read 2") // waits for a choosing place
			play(r, 3)     // read 3 is in hand
			play(r, 4)     // waits for a database place
			g.want("choose 1", "read 3")
			stopped := stopping(r)
			g.ok("read 3")
			g.ok("choose 1")
			g.want()
			requireStopped(t, stopped)
			for _, name := range []string{"read 4", "choose 2", "choose 3", "store 1"} {
				if n := g.count(name); n != 0 {
					t.Fatalf("%q began after Stop", name)
				}
			}
		})
	}
}

// Criterion 22.
func TestRecoverBeginsNoFurtherStepOnceItsContextEnds(t *testing.T) {
	t.Parallel()
	steps := []string{"read 1", "choose 1", "store 1", "announce 1"}
	for _, c := range []struct {
		name string
		at   int // the step in hand as the context ends; -1 for the list
		last int // the step after which Recover returns
	}{
		{"the list", -1, -1},
		{"a read", 0, 0},
		{"a choice", 1, 1},
		{"a store", 2, 3},
		{"an announcement", 3, 3},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				g, r := newGate(t, twoOfEach)
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				done := recovering(ctx, r)
				list := answer{ids: []storage.GameID{1, 2}}
				if c.at < 0 {
					cancel()
					if hasReturned(done) {
						t.Fatal("Recover returned with its list read in hand")
					}
					g.end("list", list)
				} else {
					g.end("list", list)
					for i := 0; i <= c.last; i++ {
						if i == c.at {
							cancel()
						}
						if i >= c.at && hasReturned(done) {
							t.Fatalf("Recover returned before %q ended", steps[i])
						}
						// Another AI is due, and still no further step begins.
						g.end(steps[i], answer{aiDue: true})
					}
				}
				g.want()
				if !hasReturned(done) {
					t.Fatal("Recover has not returned")
				}
				for i := c.last + 1; i < len(steps); i++ {
					if g.count(steps[i]) != 0 {
						t.Errorf("%q began after the context ended", steps[i])
					}
				}
				if g.count("read 2") != 0 {
					t.Error("the next game was read after the context ended")
				}
			})
		})
	}
}

// Criterion 22: waiting for a place, Recover returns at once.
func TestRecoverWaitingForAPlaceReturnsAtOnceWhenItsContextEnds(t *testing.T) {
	t.Parallel()
	for _, waitingFor := range []string{"the list", "a read", "a choice", "a store"} {
		t.Run(waitingFor, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				g, r := newGate(t, oneOfEach)
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				var done <-chan struct{}
				list := answer{ids: []storage.GameID{2}}
				var held []string
				switch waitingFor {
				case "the list":
					play(r, 1)
					done = recovering(ctx, r)
					held = []string{"read 1"}
				case "a read":
					done = recovering(ctx, r)
					play(r, 1) // waits behind the list
					g.end("list", list)
					held = []string{"read 1"}
				case "a choice":
					play(r, 1)
					g.ok("read 1")
					done = recovering(ctx, r)
					g.end("list", list)
					g.ok("read 2")
					held = []string{"choose 1"}
				case "a store":
					done = recovering(ctx, r)
					g.end("list", list)
					g.ok("read 2")
					play(r, 1) // read 1 takes the database
					g.ok("choose 2")
					held = []string{"read 1"}
				}
				g.want(held...)
				if hasReturned(done) {
					t.Fatal("Recover returned before its context ended")
				}
				cancel()
				if !hasReturned(done) {
					t.Fatal("Recover did not return while waiting for a place")
				}
				g.want(held...)
				if g.count("store 2") != 0 {
					t.Error("a step began after the context ended")
				}
			})
		})
	}
}
