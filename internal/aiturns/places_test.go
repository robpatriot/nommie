package aiturns_test

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/aiturns"
	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/gameservice"
	"github.com/robpatriot/nommie/internal/storage"
)

// busy is a game service and a notifier that count the places in use, each
// call taking a drawn time.
type busy struct {
	mu         sync.Mutex
	delays     []time.Duration
	next       int
	database   int
	maxDB      int
	choosing   int
	maxChoose  int
	left       map[storage.GameID]int // moves the AI players still have to make
	moves      map[storage.GameID]int // moves stored
	recoverIDs []storage.GameID
}

func (b *busy) take() {
	b.mu.Lock()
	d := b.delays[b.next%len(b.delays)]
	b.next++
	b.mu.Unlock()
	time.Sleep(d)
}

func (b *busy) use(now, most *int, by int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	*now += by
	*most = max(*most, *now)
}

func (b *busy) ReadAITurn(_ context.Context, id storage.GameID) (gameservice.AITurn, error) {
	b.use(&b.database, &b.maxDB, 1)
	defer b.use(&b.database, &b.maxDB, -1)
	b.take()
	b.mu.Lock()
	defer b.mu.Unlock()
	return gameservice.AITurn{Game: storage.Game{ID: id}, Due: b.left[id] > 0}, nil
}

func (b *busy) ChooseAIMove(turn gameservice.AITurn) (gameservice.AIMove, error) {
	b.use(&b.choosing, &b.maxChoose, 1)
	defer b.use(&b.choosing, &b.maxChoose, -1)
	b.take()
	return gameservice.AIMove{Game: turn.Game}, nil
}

// StoreAIMove's place is held until the announcement ends.
func (b *busy) StoreAIMove(_ context.Context, move gameservice.AIMove, _ time.Time) (gameservice.Change, error) {
	b.use(&b.database, &b.maxDB, 1)
	b.take()
	b.mu.Lock()
	defer b.mu.Unlock()
	b.left[move.Game.ID]--
	b.moves[move.Game.ID]++
	return moved(b.left[move.Game.ID] > 0), nil
}

func (b *busy) GameChanged(context.Context, storage.GameID, []engine.PlayerID, bool) error {
	defer b.use(&b.database, &b.maxDB, -1)
	b.take()
	return nil
}

func (b *busy) StartedWithAI(context.Context) ([]storage.GameID, error) {
	b.use(&b.database, &b.maxDB, 1)
	defer b.use(&b.database, &b.maxDB, -1)
	b.take()
	return b.recoverIDs, nil
}

// Criterion 6.
func TestNoMorePlacesAreInUseThanTheLimitsAndEveryGameIsPlayed(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(rt *rapid.T) {
		limits := aiturns.Limits{
			Database: rapid.IntRange(1, 3).Draw(rt, "database"),
			Choosing: rapid.IntRange(1, 3).Draw(rt, "choosing"),
		}
		moves := rapid.SliceOfN(rapid.IntRange(1, 3), 1, 12).Draw(rt, "moves of each game")
		recovered := rapid.IntRange(0, len(moves)).Draw(rt, "games recovered")
		b := &busy{left: map[storage.GameID]int{}, moves: map[storage.GameID]int{}}
		for _, ms := range rapid.SliceOfN(rapid.IntRange(1, 50), 1, 30).Draw(rt, "delays") {
			b.delays = append(b.delays, time.Duration(ms)*time.Millisecond)
		}
		for i, n := range moves {
			b.left[storage.GameID(i+1)] = n
			if i < recovered {
				b.recoverIDs = append(b.recoverIDs, storage.GameID(i+1))
			}
		}
		synctest.Test(t, func(t *testing.T) {
			r := aiturns.New(b, b, limits, slog.New(slog.DiscardHandler))
			var recovering sync.WaitGroup
			recovering.Go(func() { r.Recover(context.Background()) })
			for i := recovered; i < len(moves); i++ {
				r.Play(context.Background(), storage.GameID(i+1))
			}
			time.Sleep(time.Hour)
			synctest.Wait()
			recovering.Wait()
			if err := r.Stop(context.Background()); err != nil {
				t.Errorf("Stop returned %v", err)
			}
		})
		if b.maxDB > limits.Database {
			rt.Fatalf("%d database places were in use at once, want at most %d", b.maxDB, limits.Database)
		}
		if b.maxChoose > limits.Choosing {
			rt.Fatalf("%d choosing places were in use at once, want at most %d", b.maxChoose, limits.Choosing)
		}
		for i, n := range moves {
			if got := b.moves[storage.GameID(i+1)]; got != n {
				rt.Fatalf("game %d had %d moves stored, want %d", i+1, got, n)
			}
		}
	})
}

func play(r *aiturns.Runner, ids ...storage.GameID) {
	for _, id := range ids {
		r.Play(context.Background(), id)
		// The game is waiting before the next is handed over.
		synctest.Wait()
	}
}

// Criterion 7.
func TestAnAnnouncementHoldsItsDatabasePlaceAndAChoiceNeedsNone(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		g, r := newGate(t, aiturns.Limits{Database: 1, Choosing: 1})
		play(r, 1)
		g.ok("read 1")
		play(r, 2, 3)
		g.ok("read 2", "read 3")
		g.want("choose 1")
		g.ok("choose 1")
		g.want("store 1", "choose 2")
		g.ok("store 1")
		g.want("announce 1", "choose 2")
		play(r, 4)
		g.ok("choose 2")
		// A choice has begun during the announcement; neither game 2's store
		// nor game 4's read has.
		g.want("announce 1", "choose 3")
		g.ok("announce 1")
		// Game 4 began to wait for the database before game 2 did.
		g.want("read 4", "choose 3")
		g.end("read 4", answer{noAI: true})
		g.want("store 2", "choose 3")
	})
}

// Criterion 8.
func TestAChoiceUnderWayDoesNotHoldUpReadsAndStores(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		g, r := newGate(t, aiturns.Limits{Database: 1, Choosing: 1})
		play(r, 1)
		g.ok("read 1")
		play(r, 2, 3)
		g.want("choose 1", "read 2")
		// Game 1 has chosen and waits for the database behind game 3.
		g.ok("choose 1")
		g.want("read 2")
		g.ok("read 2")
		g.want("choose 2", "read 3")
		g.end("read 3", answer{noAI: true})
		g.want("choose 2", "store 1")
		g.ok("store 1", "announce 1")
		play(r, 4)
		g.want("choose 2", "read 4")
	})
}

// Criterion 9, the database places.
func TestDatabasePlacesAreGivenInOrderOfArrival(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		g, r := newGate(t, aiturns.Limits{Database: 1, Choosing: 1})
		ids := []storage.GameID{9, 5, 2, 8, 1, 7, 3}
		play(r, ids...)
		for _, id := range ids {
			name := fmt.Sprintf("read %d", id)
			g.want(name)
			g.end(name, answer{noAI: true})
		}
		g.want()
	})
}

// Criterion 9, the choosing places.
func TestChoosingPlacesAreGivenInOrderOfArrival(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		g, r := newGate(t, aiturns.Limits{Database: 10, Choosing: 1})
		ids := []storage.GameID{9, 5, 2, 8, 1, 7, 3}
		play(r, ids...)
		// The reads end in another order than the hand-overs, and it is the
		// wait for a choosing place that sets the order.
		order := []storage.GameID{2, 9, 7, 1, 3, 5, 8}
		for _, id := range order {
			g.ok(fmt.Sprintf("read %d", id))
		}
		for i, id := range order {
			name := fmt.Sprintf("choose %d", id)
			g.want(name)
			g.end(name, answer{err: fault()})
			if i == len(order)-1 {
				g.want()
			}
		}
	})
}

// Criterion 9: a game with another move due goes to the back.
func TestAGameWithAnotherMoveDueWaitsBehindThoseAlreadyWaiting(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		g, r := newGate(t, aiturns.Limits{Database: 1, Choosing: 1})
		play(r, 7)
		g.ok("read 7", "choose 7")
		play(r, 3, 4)
		g.want("store 7")
		g.end("store 7", answer{aiDue: true})
		g.ok("announce 7")
		for _, name := range []string{"read 3", "read 4", "read 7"} {
			g.want(name)
			g.end(name, answer{noAI: true})
		}
	})
}

// Criterion 10.
func TestAGameWaitingToTryAgainHoldsNoPlace(t *testing.T) {
	t.Parallel()
	for _, failing := range []string{"read 1", "store 1"} {
		t.Run(failing, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				g, r := newGate(t, aiturns.Limits{Database: 1, Choosing: 1})
				play(r, 1)
				if failing == "store 1" {
					g.ok("read 1", "choose 1")
				}
				g.end(failing, answer{err: dropped()})
				g.want()
				play(r, 2)
				g.ok("read 2")
				// No time has passed: game 1 is still waiting.
				g.want("choose 2")
				g.ok("choose 2")
				g.want("store 2")
			})
		})
	}
}

// requireThreeSeconds requires the call to have three whole seconds left, which
// in a bubble is exact.
func requireThreeSeconds(t *testing.T, c *call) {
	t.Helper()
	deadline, ok := c.ctx.Deadline()
	if !ok {
		t.Fatalf("%v has no time limit", c)
	}
	if left := time.Until(deadline); left != attemptLimit || c.ctx.Err() != nil {
		t.Errorf("%v has %v left (%v), want %v", c, left, c.ctx.Err(), attemptLimit)
	}
}

// Criterion 11.
func TestWaitingForAPlaceIsNoFailureAndTakesNothingFromTheThreeSeconds(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		g, r := newGate(t, aiturns.Limits{Database: 1, Choosing: 1})
		play(r, 1)
		g.ok("read 1")
		play(r, 2, 3)

		// Game 3 waits for the database behind game 2's read.
		time.Sleep(10 * time.Second)
		g.want("choose 1", "read 2")
		g.ok("read 2")
		g.want("choose 1", "read 3")
		requireThreeSeconds(t, g.find("read 3"))

		// A choice has no time limit, and game 2 waits an hour for its place.
		time.Sleep(time.Hour)
		g.ok("choose 1")
		g.want("choose 2", "read 3")

		// Game 1's store waits for the database.
		time.Sleep(10 * time.Second)
		g.end("read 3", answer{noAI: true})
		g.want("choose 2", "store 1")
		requireThreeSeconds(t, g.find("store 1"))

		// So does the announcement, however long the store held the place.
		time.Sleep(2 * time.Second)
		g.ok("store 1")
		requireThreeSeconds(t, g.find("announce 1"))
		g.ok("announce 1")

		if n := g.log.atLeast(slog.LevelDebug); n != 0 {
			t.Errorf("%d records logged, want none", n)
		}
	})
}

// Criterion 12.
func TestRecoverTakesPlacesAsAnyOtherGameDoes(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		g, r := newGate(t, aiturns.Limits{Database: 1, Choosing: 1})
		play(r, 1)
		done := make(chan struct{})
		go func() {
			defer close(done)
			r.Recover(context.Background())
		}()
		// The list waits for the database.
		g.want("read 1")
		g.ok("read 1")
		g.want("choose 1", "list")
		// And holds it.
		play(r, 2)
		g.want("choose 1", "list")
		g.end("list", answer{ids: []storage.GameID{5}})
		g.want("choose 1", "read 2")
		g.ok("read 2")
		g.want("choose 1", "read 5")
		// The recovered game waits for the choosing place behind game 2.
		g.ok("read 5")
		g.want("choose 1")
		g.ok("choose 1")
		g.want("choose 2", "store 1")
		g.ok("choose 2")
		g.want("choose 5", "store 1")
		g.ok("choose 5")
		g.ok("store 1", "announce 1", "store 2", "announce 2")
		g.want("store 5")
		g.ok("store 5", "announce 5")
		g.want()
		select {
		case <-done:
		default:
			t.Error("Recover has not returned")
		}
	})
}

// Criterion 13.
func TestNewPanicsIfALimitIsBelowOne(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(rt *rapid.T) {
		limits := aiturns.Limits{
			Database: rapid.IntRange(-3, 3).Draw(rt, "database"),
			Choosing: rapid.IntRange(-3, 3).Draw(rt, "choosing"),
		}
		panicked := func() (p bool) {
			defer func() { p = recover() != nil }()
			aiturns.New(panicking{}, silent{}, limits, slog.New(slog.DiscardHandler))
			return false
		}()
		if want := limits.Database < 1 || limits.Choosing < 1; panicked != want {
			rt.Fatalf("New with %+v panicked: %v, want %v", limits, panicked, want)
		}
	})
}
