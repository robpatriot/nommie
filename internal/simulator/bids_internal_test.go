package simulator

import (
	"context"
	"io"
	"reflect"
	"testing"

	"github.com/robpatriot/nommie/internal/ai"
	"github.com/robpatriot/nommie/internal/engine"
)

// replayedBids plays a game to its end apart from the simulator's game loop
// and reads each seat's bids from the completed rounds of the finished
// state. Position and the chooser of trump are worked out from the rules,
// which the simulator itself never does: bidding begins left of the dealer
// and ends with the dealer, and the highest bid chooses trump, the earliest
// bidder among those tied.
func replayedBids(t *testing.T, seed engine.Seed, players [engine.Seats]ai.Player) []bidSample {
	t.Helper()
	var seats [engine.Seats]engine.Occupant
	for seat := range seats {
		seats[seat] = engine.AI{Personality: ai.Random, Difficulty: ai.Strong}
	}
	start, _, err := engine.StartWithoutPregame(seed, seats)
	if err != nil {
		t.Fatal(err)
	}
	var state engine.State = start
	for {
		if _, over := state.(engine.Finished); over {
			break
		}
		turn, err := ai.TakeTurnWith(state, players)
		if err != nil {
			t.Fatal(err)
		}
		state = turn.State
	}
	finished := state.(engine.Finished)
	if len(finished.Completed) != engine.Rounds {
		t.Fatalf("%d completed rounds, want %d", len(finished.Completed), engine.Rounds)
	}

	var samples []bidSample
	for i, round := range finished.Completed {
		hand, err := engine.HandSize(i + 1)
		if err != nil {
			t.Fatal(err)
		}
		var position [engine.Seats]int
		chooser := -1
		for place := 1; place <= engine.Seats; place++ {
			seat := (int(round.Dealer) + place) % engine.Seats
			position[seat] = place
			if chooser < 0 || round.Bids[seat] > round.Bids[chooser] {
				chooser = seat
			}
		}
		for seat := range engine.Seats {
			samples = append(samples, bidSample{
				seat:     engine.Seat(seat),
				hand:     hand,
				position: position[seat],
				chose:    seat == chooser,
				trump:    round.Trump != engine.NoTrumps,
				bid:      round.Bids[seat],
				tricks:   round.Tricks[seat],
			})
		}
	}
	return samples
}

// The table of a run equals a count made from the engine's finished games.
func TestBidTableEqualsACountFromTheEngine(t *testing.T) {
	t.Parallel()
	h := mustHeader(t, 6, "reckoner:SampleDeals=0", "random", "reckoner:SampleDeals=0", "random")
	_, bids, _, err := Run(context.Background(), h, io.Discard, 2)
	if err != nil {
		t.Fatal(err)
	}

	// Counted without the table's own adding, so that a sample credited to
	// the wrong player shows.
	want := make(map[BidCell]int)
	different, _ := distinct(h.Players)
	for number := range h.Games {
		seating := h.seating(number)
		var players [engine.Seats]ai.Player
		for seat, player := range seating {
			if players[seat], err = different[player].seated(); err != nil {
				t.Fatal(err)
			}
		}
		for _, s := range replayedBids(t, gameSeed(h.Seed, number), players) {
			want[BidCell{Player: seating[s.seat], Hand: s.hand, Position: s.position, Chose: s.chose, Trump: s.trump, Bid: s.bid, Tricks: s.tricks}]++
		}
	}
	got := make(map[BidCell]int)
	for _, cell := range bids.Cells() {
		count := cell.Count
		cell.Count = 0
		got[cell] = count
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("table of the run:\n%+v\ncount from the engine:\n%+v", got, want)
	}
}
