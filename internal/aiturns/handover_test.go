package aiturns_test

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/aiturns"
	"github.com/robpatriot/nommie/internal/storage"
)

// The read that follows serves every hand-over before it.
func TestHandOversOfAGameWaitingToReadAddNothing(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		g, r := newGate(t, oneOfEach)
		play(r, 9, 5, 5, 5)
		g.want("read 9")
		g.end("read 9", answer{noAI: true})
		g.want("read 5")
		g.end("read 5", answer{noAI: true})
		g.want()
	})
}

// An attempt after which the task would have ended is followed by
// exactly one more.
func TestHandOversDuringALastAttemptGiveExactlyOneMore(t *testing.T) {
	t.Parallel()
	steps := []string{"read 1", "choose 1", "store 1", "announce 1"}
	for _, c := range []struct {
		name   string
		during int // the step in hand as the game is handed over
		last   int // the step that ends the attempt
		end    answer
	}{
		{"during a read that finds no AI", 0, 0, answer{noAI: true}},
		{"during a choice", 1, 3, answer{}},
		{"during a store", 2, 3, answer{}},
		{"during an announcement", 3, 3, answer{}},
		{"a fault of the read", 0, 0, answer{err: fault()}},
		{"a panic of the read", 0, 0, answer{panics: true}},
		{"a game gone at the read", 0, 0, answer{err: gone()}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				g, r := newGate(t, twoOfEach)
				play(r, 1)
				for i := 0; i <= c.last; i++ {
					if i == c.during {
						play(r, 1, 1, 1)
						// Never twice at once.
						g.want(steps[i])
					}
					a := answer{}
					if i == c.last {
						a = c.end
					}
					g.end(steps[i], a)
				}
				g.want("read 1")
				g.end("read 1", answer{noAI: true})
				g.want()
			})
		})
	}
}

// Once the runner stops, a hand-over is left to the next server to start.
func TestAStoppingRunnerMakesNoAttemptForAHandOver(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		g, r := newGate(t, twoOfEach)
		play(r, 1)
		play(r, 1)
		stopped := make(chan error, 1)
		go func() { stopped <- r.Stop(context.Background()) }()
		g.end("read 1", answer{noAI: true})
		g.want()
		if err := <-stopped; err != nil {
			t.Fatalf("Stop returned %v", err)
		}
		if n := g.count("read 1"); n != 1 {
			t.Errorf("the game was read %d times, want once", n)
		}
	})
}

// recovering starts Recover and returns a channel closed when it returns.
func recovering(ctx context.Context, r *aiturns.Runner) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)
		r.Recover(ctx)
	}()
	synctest.Wait()
	return done
}

func hasReturned(done <-chan struct{}) bool {
	synctest.Wait()
	select {
	case <-done:
		return true
	default:
		return false
	}
}

// A hand-over of a game that Recover is playing is served, unless Recover's
// context ends.
func TestAHandOverOfAGameRecoverIsPlaying(t *testing.T) {
	t.Parallel()
	for _, ended := range []bool{false, true} {
		t.Run(fmt.Sprint("context ended ", ended), func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				g, r := newGate(t, twoOfEach)
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				done := recovering(ctx, r)
				g.end("list", answer{ids: []storage.GameID{1}})
				play(r, 1, 1)
				g.want("read 1")
				if ended {
					cancel()
				}
				g.end("read 1", answer{noAI: true})
				if !ended {
					g.want("read 1")
					g.end("read 1", answer{noAI: true})
				}
				g.want()
				if !hasReturned(done) {
					t.Error("Recover has not returned")
				}
			})
		})
	}
}

func TestAGameHandedOverAfterItsTaskEndedIsPlayedAgain(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		g, r := newGate(t, twoOfEach)
		for _, end := range []answer{{noAI: true}, {err: fault()}, {err: gone()}} {
			play(r, 1)
			g.want("read 1")
			g.end("read 1", end)
			g.want()
		}
		play(r, 1)
		g.ok("read 1", "choose 1", "store 1", "announce 1")
		g.want()
		play(r, 1)
		g.want("read 1")
	})
}

func TestRecoverLeavesAGameBeingPlayedAndGoesOnAtOnce(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		g, r := newGate(t, twoOfEach)
		play(r, 1)
		g.ok("read 1")
		done := recovering(context.Background(), r)
		g.end("list", answer{ids: []storage.GameID{1, 2}})
		g.want("choose 1", "read 2")
		g.end("read 2", answer{noAI: true})
		if !hasReturned(done) {
			t.Error("Recover waited for the game another task was playing")
		}
		g.want("choose 1")
	})
}

// A task runs outside any call, where nothing else would catch a
// panic and it would end the process.
func TestAfterAPanicTheGameIsPlayedAndThePlaceIsFree(t *testing.T) {
	t.Parallel()
	steps := []string{"read 1", "choose 1", "store 1", "announce 1"}
	for i, panicking := range steps {
		t.Run(panicking, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				g, r := newGate(t, oneOfEach)
				play(r, 1)
				g.ok(steps[:i]...)
				g.end(panicking, answer{panics: true})
				g.want()
				if n := g.log.count(slog.LevelError); n != 1 {
					t.Errorf("%d errors logged, want the panic", n)
				}
				play(r, 1)
				g.ok(steps...)
				g.want()
			})
		})
	}
	t.Run("list", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			g, r := newGate(t, oneOfEach)
			done := recovering(context.Background(), r)
			g.end("list", answer{panics: true})
			if !hasReturned(done) {
				t.Fatal("Recover has not returned")
			}
			if n := g.log.count(slog.LevelError); n != 1 {
				t.Errorf("%d errors logged, want the panic", n)
			}
			play(r, 1)
			g.ok(steps...)
			g.want()
		})
	})
}

// Over any interleaving of hand-overs, steps that end in any way, and a stop:
// a game is never attempted twice at once; unless
// the runner stops, the last read of a game begins after its last hand-over;
// and after a stop no read, choice or store begins.
func TestNoHandOverIsLostAndNoGameIsAttemptedTwiceAtOnce(t *testing.T) {
	t.Parallel()
	type action struct{ what, which, how int }
	rapid.Check(t, func(rt *rapid.T) {
		limits := aiturns.Limits{
			Database: rapid.IntRange(1, 5).Draw(rt, "database"),
			Choosing: rapid.IntRange(1, 5).Draw(rt, "choosing"),
		}
		actions := rapid.SliceOfN(rapid.Custom(func(rt *rapid.T) action {
			return action{
				what:  rapid.IntRange(0, 9).Draw(rt, "what"),
				which: rapid.IntRange(0, 99).Draw(rt, "which"),
				how:   rapid.IntRange(0, 7).Draw(rt, "how"),
			}
		}), 1, 80).Draw(rt, "actions")
		stops := rapid.Bool().Draw(rt, "stop at the end")

		var wrong []string
		synctest.Test(t, func(t *testing.T) {
			g, r := newGate(t, limits)
			handedOver := map[storage.GameID]int{}
			check := func() {
				seen := map[storage.GameID]bool{}
				synctest.Wait()
				g.mu.Lock()
				defer g.mu.Unlock()
				for _, c := range g.pending {
					if seen[c.id] {
						wrong = append(wrong, fmt.Sprintf("game %d had two calls in hand at once", c.id))
					}
					seen[c.id] = true
				}
			}
			answerOf := func(how int) answer {
				switch how {
				case 0:
					return answer{aiDue: true}
				case 1:
					return answer{noAI: true}
				case 2:
					return answer{err: dropped()}
				case 3:
					return answer{err: fault()}
				case 4:
					return answer{err: stale()}
				}
				return answer{}
			}
			for _, a := range actions {
				switch {
				case a.what < 4:
					id := storage.GameID(a.which%4 + 1)
					// Marked before the call, so that a read begun by this
					// very hand-over counts as after it.
					handedOver[id] = g.mark()
					play(r, id)
				case a.what < 9:
					if names := g.inHand(); len(names) > 0 {
						g.end(names[a.which%len(names)], answerOf(a.how))
					}
				default:
					time.Sleep(time.Duration(a.which+1) * 10 * time.Millisecond)
				}
				check()
			}
			if stops {
				mark := g.mark()
				stopped := make(chan error, 1)
				go func() { stopped <- r.Stop(context.Background()) }()
				for names := g.inHand(); len(names) > 0; names = g.inHand() {
					g.end(names[0], answer{aiDue: true})
				}
				time.Sleep(time.Minute)
				if begun := g.begunAfter(mark, reading, choosing, storing); len(begun) != 0 {
					wrong = append(wrong, fmt.Sprintf("begun after Stop: %v", begun))
				}
				if err := <-stopped; err != nil {
					wrong = append(wrong, fmt.Sprintf("Stop returned %v", err))
				}
				return
			}
			for range 200 {
				time.Sleep(10 * time.Second)
				names := g.inHand()
				if len(names) == 0 {
					break
				}
				for _, n := range names {
					g.end(n, answer{noAI: true})
				}
				check()
			}
			for id, mark := range handedOver {
				if !slices.Contains(g.begunAfter(mark, reading), fmt.Sprintf("read %d", id)) {
					wrong = append(wrong, fmt.Sprintf("game %d was not read after its last hand-over", id))
				}
			}
		})
		if len(wrong) > 0 {
			rt.Fatalf("%v", wrong)
		}
	})
}
