package aiturns_test

import (
	"context"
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

func TestAnAnnouncementHoldsItsDatabasePlaceAndAChoiceNeedsNone(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		g, r := newGate(t, oneOfEach)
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

func TestAChoiceUnderWayDoesNotHoldUpReadsAndStores(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		g, r := newGate(t, oneOfEach)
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

// A place goes to the game that has waited longest, and one with
// another move due goes to the back, so none is left waiting for ever.
func TestAGameWithAnotherMoveDueWaitsBehindThoseAlreadyWaiting(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		g, r := newGate(t, oneOfEach)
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

func TestWaitingForAPlaceIsNoFailureAndTakesNothingFromTheThreeSeconds(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		g, r := newGate(t, oneOfEach)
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

func TestAGameWaitingToTryAgainHoldsNoPlace(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		g, r := newGate(t, oneOfEach)
		play(r, 1)
		g.ok("read 1", "choose 1")
		g.end("store 1", answer{err: dropped()})
		play(r, 2)
		// No time has passed: game 1 is still waiting.
		g.ok("read 2", "choose 2")
		g.want("store 2")
	})
}

// No move could ever be made.
func TestNewPanicsIfALimitIsBelowOne(t *testing.T) {
	t.Parallel()
	for _, limits := range []aiturns.Limits{{Database: 0, Choosing: 1}, {Database: 1, Choosing: 0}} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("New with %+v did not panic", limits)
				}
			}()
			aiturns.New(nil, nil, limits, slog.New(slog.DiscardHandler))
		}()
	}
}
