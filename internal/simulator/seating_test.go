package simulator

import (
	"math"
	"reflect"
	"testing"

	"github.com/robpatriot/nommie/internal/ai"
	"github.com/robpatriot/nommie/internal/ai/reckoner"
	"github.com/robpatriot/nommie/internal/engine"
)

// Play must seat the players as the header's seating names. One Reckoner
// among random ones sits in a different seat in each game of the cycle, so a
// game played with the players in the order named would differ.
func TestPlaySeatsThePlayersAsTheSeatingNames(t *testing.T) {
	t.Parallel()
	h := mustHeader(t, 4, "reckoner:SampleDeals=0", "random", "random", "random")
	different, _ := distinct(h.Players)
	for n := range h.Games {
		var players [engine.Seats]ai.Player
		for seat, p := range h.seating(n) {
			if different[p].Kind == KindReckoner {
				players[seat] = reckoner.New(*different[p].Settings)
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

// The report credits each seat's score, win share and faults to the player
// that the seating names for the seat.
func TestReportCreditsTheSeatedPlayer(t *testing.T) {
	t.Parallel()
	h := mustHeader(t, 1, "random", "reckoner:SampleDeals=0", "reckoner:SampleDeals=0,SideLength=0.6", "reckoner:SampleDeals=0,RuffVoid=0.5")
	s, err := NewReport(h)
	if err != nil {
		t.Fatal(err)
	}
	games := []Game{
		{
			Number:  0,
			Scores:  [engine.Seats]int{10, 20, 30, 40},
			Winners: []int{2},
			Faults:  &[engine.Seats]int{1, 2, 3, 4},
		},
		{
			Number:  1,
			Scores:  [engine.Seats]int{1, 2, 3, 4},
			Winners: []int{0, 3},
		},
	}
	for _, g := range games {
		if err := s.Add(g); err != nil {
			t.Fatal(err)
		}
	}

	// Worked by hand. Four different players have 24 seatings, taken in
	// lexicographic order of the players' indexes: game 0 seats players
	// 0, 1, 2, 3 in seats 0 to 3 and game 1 seats 0, 1, 3, 2.
	if got := h.seating(0); got != (arrangement{0, 1, 2, 3}) {
		t.Fatalf("game 0 is seated %v, want [0 1 2 3]", got)
	}
	if got := h.seating(1); got != (arrangement{0, 1, 3, 2}) {
		t.Fatalf("game 1 is seated %v, want [0 1 3 2]", got)
	}
	want := []struct {
		score, faults int
		wins          float64
	}{
		{10 + 1, 1, 0.5},
		{20 + 2, 2, 0},
		{30 + 4, 3, 1 + 0.5},
		{40 + 3, 4, 0},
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
