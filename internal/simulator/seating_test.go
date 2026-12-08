package simulator

import (
	"math"
	"reflect"
	"testing"

	"github.com/robpatriot/nommie/internal/ai"
	"github.com/robpatriot/nommie/internal/engine"
)

// Play must seat the players as the header's seating names. One rule player
// among random ones sits in a different seat in each game of the cycle, so a
// game played with the players in the order named would differ.
func TestPlaySeatsThePlayersAsTheSeatingNames(t *testing.T) {
	t.Parallel()
	h := mustHeader(t, 4, "rule", "random", "random", "random")
	different, _ := distinct(h.Players)
	for n := range h.Games {
		var players [engine.Seats]ai.Player
		for seat, p := range h.seating(n) {
			if different[p].Kind == KindRule {
				players[seat] = ai.NewRulePlayer(*different[p].Settings)
			}
		}
		want, err := play(gameSeed(h.Seed, n), players)
		if err != nil {
			t.Fatal(err)
		}
		want.Number = n
		got, err := Play(h, n)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("game %d: Play gives %+v, the seating %v gives %+v", n, got, h.seating(n), want)
		}
	}
}

// The summary credits each seat's score, win share and faults to the player
// that the seating names for the seat.
func TestSummaryCreditsTheSeatedPlayer(t *testing.T) {
	t.Parallel()
	h := mustHeader(t, 1, "random", "rule", "rule:ReadBids=false", "rule:RuffVoid=0.5")
	s := newSummary(h)
	s.add(arrangement{2, 0, 3, 1}, Game{
		Scores:  [engine.Seats]int{10, 20, 30, 40},
		Winners: []int{2},
		Faults:  &[engine.Seats]int{1, 2, 3, 4},
	})
	s.add(arrangement{1, 3, 0, 2}, Game{
		Scores:  [engine.Seats]int{1, 2, 3, 4},
		Winners: []int{0, 3},
	})

	// Worked by hand: game one seats players 2, 0, 3, 1 in seats 0 to 3;
	// game two seats 1, 3, 0, 2.
	want := []struct {
		score, faults int
		wins          float64
	}{
		{20 + 3, 2, 0},
		{40 + 1, 4, 0.5},
		{10 + 4, 1, 0.5},
		{30 + 2, 3, 1},
	}
	for i, w := range want {
		got := s.Standings[i]
		if got.Seats != 2 || got.Score != w.score || got.Faults != w.faults || math.Abs(got.Wins-w.wins) > 1e-9 {
			t.Errorf("player %d: %+v, want 2 seats, score %d, faults %d, wins %v", i, got, w.score, w.faults, w.wins)
		}
		if !got.Player.same(h.Players[i]) {
			t.Errorf("standing %d is for %+v, want %+v", i, got.Player, h.Players[i])
		}
	}
	if s.Games != 2 {
		t.Errorf("Games = %d, want 2", s.Games)
	}
}
