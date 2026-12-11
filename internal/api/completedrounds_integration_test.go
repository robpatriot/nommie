//go:build integration

package api_test

import (
	"testing"
	"time"

	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
	"github.com/robpatriot/nommie/internal/storage"
	"github.com/robpatriot/nommie/internal/storage/storagetest"
)

// handSizes is the number of cards dealt to each seat in each round, from the
// rules of the game.
var handSizes = []int32{
	13, 12, 11, 10, 9, 8, 7, 6, 5, 4, 3,
	2, 2, 2, 2,
	3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13,
}

// expectedChooser works out who chose the trump of a round from its dealer and
// bids: the highest bid wins, and among equal highest bids the one who bid
// earliest, bidding starting left of the dealer. Seats are numbered from 1.
func expectedChooser(dealer nommiev1.Seat, bids []int32) nommiev1.Seat {
	best := nommiev1.Seat(0)
	var bestBid int32 = -1
	for k := range 4 {
		seat := (int(dealer)-1+1+k)%4 + 1
		if bids[seat-1] > bestBid {
			best, bestBid = nommiev1.Seat(seat), bids[seat-1]
		}
	}
	return best
}

// checkCompletedRounds checks the three facts every completed round of the
// snapshot states against that round's own dealer, bids and tricks.
func checkCompletedRounds(t *testing.T, snap *nommiev1.GameSnapshot, wantRounds int) {
	t.Helper()
	completed := progressOf(snap).GetCompleted()
	if len(completed) != wantRounds {
		t.Fatalf("the snapshot holds %d completed rounds, want %d", len(completed), wantRounds)
	}
	for i, r := range completed {
		n := i + 1
		if want := handSizes[i]; r.GetHandSize() != want {
			t.Errorf("round %d: hand_size %d, want %d", n, r.GetHandSize(), want)
		}
		if len(r.GetBids()) != 4 || len(r.GetTricks()) != 4 || len(r.GetMade()) != 4 {
			t.Fatalf("round %d: %d bids, %d tricks, %d made, want four of each",
				n, len(r.GetBids()), len(r.GetTricks()), len(r.GetMade()))
		}
		var won int32
		for _, tr := range r.GetTricks() {
			won += tr
		}
		if won != handSizes[i] {
			t.Errorf("round %d: %d tricks won in all, want %d", n, won, handSizes[i])
		}
		if want := expectedChooser(r.GetDealer(), r.GetBids()); r.GetTrumpChooser() != want {
			t.Errorf("round %d: trump_chooser %v, want %v (dealer %v, bids %v)",
				n, r.GetTrumpChooser(), want, r.GetDealer(), r.GetBids())
		}
		for s := range 4 {
			if want := r.GetTricks()[s] == r.GetBids()[s]; r.GetMade()[s] != want {
				t.Errorf("round %d seat %d: made %t, bid %d and won %d",
					n, s+1, r.GetMade()[s], r.GetBids()[s], r.GetTricks()[s])
			}
		}
	}
}

// A completed round states its hand size, who chose the trump and whether each
// seat made its bid, and a game read back from the database agrees with the
// round's own dealer, bids and tricks.
func TestCompletedRoundsStateTheirHandSizeChooserAndMadeBids(t *testing.T) {
	t.Parallel()
	at := time.Date(2023, 5, 1, 9, 30, 0, 0, time.UTC)

	t.Run("after the first round", func(t *testing.T) {
		t.Parallel()
		e := newGameEnv(t)
		tb := e.startedTable("Hana", "Gus", "Ivy", "Jo")
		storagetest.Advance(t, e.acc.pool, storage.GameID(tb.id), at, storagetest.RoundBegun(2))

		snap := tb.seats[0].game(tb.id)
		checkCompletedRounds(t, snap, 1)
		if got := progressOf(snap).GetCompleted()[0].GetHandSize(); got != 13 {
			t.Errorf("the first completed round has hand_size %d, want 13", got)
		}
	})

	t.Run("after several rounds", func(t *testing.T) {
		t.Parallel()
		e := newGameEnv(t)
		tb := e.startedTable("Hana", "Gus", "Ivy", "Jo")
		storagetest.Advance(t, e.acc.pool, storage.GameID(tb.id), at, storagetest.RoundBegun(6))

		checkCompletedRounds(t, tb.seats[0].game(tb.id), 5)
	})

	t.Run("a finished game", func(t *testing.T) {
		t.Parallel()
		e := newGameEnv(t)
		tb := e.startedTable("Hana", "Gus", "Ivy", "Jo")
		storagetest.Advance(t, e.acc.pool, storage.GameID(tb.id), at, storagetest.Finished)

		snap := tb.seats[0].game(tb.id)
		if snap.GetFinished() == nil {
			t.Fatalf("the game is in phase %v, want finished", phaseOf(snap))
		}
		checkCompletedRounds(t, snap, len(handSizes))
	})
}
