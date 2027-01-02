package aiturns_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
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

// A choice in hand is waited for and its move is dropped.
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

// A task waiting for a place gives up. A place coming free and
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
						// A step begun is finished, and is not cut short.
						if c := g.find(steps[i]); c.kind != choosing && c.ctx.Err() != nil {
							t.Errorf("%q was told to end: %v", steps[i], c.ctx.Err())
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

// Waiting for a place, or to ask the database again, Recover
// returns at once.
func TestRecoverThatIsWaitingReturnsAtOnceWhenItsContextEnds(t *testing.T) {
	t.Parallel()
	for _, outage := range []bool{false, true} {
		t.Run(fmt.Sprint("for the database to return ", outage), func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				g, r := newGate(t, oneOfEach)
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				if !outage {
					play(r, 1)
				}
				done := recovering(ctx, r)
				if outage {
					g.end("list", answer{err: dropped()})
				}
				if hasReturned(done) {
					t.Fatal("Recover returned before its context ended")
				}
				cancel()
				if !hasReturned(done) {
					t.Fatal("Recover did not return while waiting")
				}
				if n := g.count("list"); outage != (n == 1) {
					t.Errorf("the list was read %d times", n)
				}
			})
		})
	}
}

// A move being stored is finished and announced before Stop returns, whoever
// plays the game, and no other is begun.
func TestAStoreInHandIsFinishedAndAnnouncedBeforeStopReturns(t *testing.T) {
	t.Parallel()
	for _, recovered := range []bool{false, true} {
		t.Run(fmt.Sprint("recovered ", recovered), func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				g, r := newGate(t, twoOfEach)
				if recovered {
					recovering(context.Background(), r)
					g.end("list", answer{ids: []storage.GameID{1, 2}})
				} else {
					play(r, 1)
				}
				g.ok("read 1", "choose 1")
				stopped := stopping(r)
				requireStillStopping(t, stopped)
				if err := g.find("store 1").ctx.Err(); err != nil {
					t.Errorf("the store was told to end: %v", err)
				}
				g.end("store 1", answer{aiDue: true})
				g.want("announce 1")
				requireStillStopping(t, stopped)
				g.ok("announce 1")
				g.want()
				requireStopped(t, stopped)
			})
		})
	}
}

func TestATaskWaitingToTryAgainGivesUpWhenTheRunnerStops(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		g, r := newGate(t, twoOfEach)
		play(r, 1)
		g.end("read 1", answer{err: dropped()})
		requireStopped(t, stopping(r))
		time.Sleep(time.Minute)
		g.want()
	})
}

func TestNothingBeginsOnceTheRunnerHasStopped(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		g, r := newGate(t, twoOfEach)
		requireStopped(t, stopping(r))
		play(r, 1)
		if !hasReturned(recovering(context.Background(), r)) {
			t.Error("Recover has not returned")
		}
		g.want()
	})
}

func TestStopReturnsAnErrorWhenItsContextEndsWithAStepInHand(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		g, r := newGate(t, twoOfEach)
		play(r, 1)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := r.Stop(ctx); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("Stop returned %v, want the context's error", err)
		}
		g.ok("read 1")
		requireStopped(t, stopping(r))
	})
}

// With nothing in hand there is nothing to wait for, so a stop succeeds
// even when its time has already run out.
func TestStopWithAnEndedContextSucceedsWhenNothingIsInHand(t *testing.T) {
	t.Parallel()
	ended, cancel := context.WithCancel(t.Context())
	cancel()
	// Go chooses at random between two ready cases, so one try proves little.
	for range 50 {
		runner := aiturns.New(nil, nil, twoOfEach, slog.New(slog.DiscardHandler))
		if err := runner.Stop(ended); err != nil {
			t.Fatalf("stopping with nothing in hand: %v", err)
		}
	}
}
