package simulator

import (
	"math/rand/v2"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/robpatriot/nommie/internal/ai"
	"github.com/robpatriot/nommie/internal/ai/reckoner"
	"github.com/robpatriot/nommie/internal/engine"
)

// sleeper plays as Reckoner does, sleeping a millisecond before each
// move. Inside a synctest bubble the clock moves only while every goroutine
// sleeps, so each decision takes exactly the sleep.
type sleeper struct {
	ai.Player
}

func (s sleeper) Bid(view engine.BiddingView, rng *rand.Rand) int {
	time.Sleep(time.Millisecond)
	return s.Player.Bid(view, rng)
}

func (s sleeper) ChooseTrump(view engine.TrumpSelectionView, rng *rand.Rand) engine.Trump {
	time.Sleep(time.Millisecond)
	return s.Player.ChooseTrump(view, rng)
}

func (s sleeper) PlayCard(view engine.PlayingView, rng *rand.Rand) engine.Card {
	time.Sleep(time.Millisecond)
	return s.Player.PlayCard(view, rng)
}

func sleepers() [engine.Seats]ai.Player {
	var players [engine.Seats]ai.Player
	for seat := range players {
		players[seat] = sleeper{reckoner.New(reckoner.DefaultSettings())}
	}
	return players
}

// checkSleptTimes checks that every seat decided at least once and took a
// millisecond for each decision.
func checkSleptTimes(t *testing.T, times [engine.Seats]spent) {
	t.Helper()
	for seat, s := range times {
		if s.decisions == 0 {
			t.Errorf("seat %d made no decisions", seat)
		}
		if want := time.Duration(s.decisions) * time.Millisecond; s.total != want {
			t.Errorf("seat %d took %v over %d decisions, want %v", seat, s.total, s.decisions, want)
		}
		if s.longest != time.Millisecond {
			t.Errorf("seat %d took %v at longest, want 1ms", seat, s.longest)
		}
	}
}

func TestDecisionTimesAreTheTimeEachTurnTook(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		_, _, times, err := timedPlay(engine.Seed{3}, sleepers())
		if err != nil {
			t.Fatal(err)
		}
		checkSleptTimes(t, times)
	})
}

func TestDecisionTimesOfGamesPlayedAtOnce(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		const games = 4
		var (
			played sync.WaitGroup
			times  [games][engine.Seats]spent
			errs   [games]error
		)
		for g := range games {
			played.Go(func() {
				_, _, times[g], errs[g] = timedPlay(engine.Seed{byte(g)}, sleepers())
			})
		}
		played.Wait()
		for g := range games {
			if errs[g] != nil {
				t.Fatalf("game %d: %v", g, errs[g])
			}
			checkSleptTimes(t, times[g])
		}
	})
}

// The time each seat spent is credited to the player seated there.
func TestTimingCreditsTheSeatedPlayer(t *testing.T) {
	t.Parallel()
	h := mustHeader(t, 4, "reckoner", "random", "random", "random")
	timing := newTiming(h)
	seating := h.seating(1)
	var times [engine.Seats]spent
	for seat := range times {
		times[seat] = spent{decisions: seat + 1, total: time.Duration(seat+1) * time.Second, longest: time.Duration(seat+1) * time.Second}
	}
	timing.add(seating, times)

	var want [2]PlayerTiming
	for seat, player := range seating {
		want[player].Decisions += seat + 1
		want[player].Total += time.Duration(seat+1) * time.Second
		want[player].Longest = max(want[player].Longest, time.Duration(seat+1)*time.Second)
	}
	for i, got := range timing.Players {
		if got.Decisions != want[i].Decisions || got.Total != want[i].Total || got.Longest != want[i].Longest {
			t.Errorf("player %d: %+v, want %+v", i, got, want[i])
		}
	}
}
