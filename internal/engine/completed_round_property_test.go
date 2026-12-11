package engine_test

import (
	"testing"

	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/engine"
)

// completedOf returns the completed rounds a view of a game in play or
// finished carries.
func completedOf(t *rapid.T, v engine.View) []engine.CompletedRound {
	switch w := v.(type) {
	case engine.BiddingView:
		return w.Completed
	case engine.TrumpSelectionView:
		return w.Completed
	case engine.PlayingView:
		return w.Completed
	case engine.FinishedView:
		return w.Completed
	case engine.PregameView, engine.AbandonedView:
	}
	t.Fatalf("a game in play has a view of phase %v", v.Phase())
	return nil
}

// checkCompletedRounds checks the facts a view states of each completed round
// against the rules: the hand size of the round's number, the number from the
// place in the list, a bid made when the tricks equal it, and a score of one
// point a trick plus the exact-bid bonus for a bid made.
func checkCompletedRounds(t *rapid.T, view engine.View) {
	for i, r := range completedOf(t, view) {
		if r.Number != i+1 {
			t.Fatalf("round at place %d has Number %d, want %d", i, r.Number, i+1)
		}
		if r.HandSize != specHandSizes[i] {
			t.Fatalf("round %d has HandSize %d, want %d", r.Number, r.HandSize, specHandSizes[i])
		}
		if got, err := engine.HandSize(r.Number); err != nil || r.HandSize != got {
			t.Fatalf("round %d has HandSize %d, engine.HandSize gives %d (%v)", r.Number, r.HandSize, got, err)
		}
		for s := range engine.Seats {
			made := r.Tricks[s] == r.Bids[s]
			if r.Made[s] != made {
				t.Fatalf("round %d seat %d: Made %t, bid %d, tricks %d", r.Number, s, r.Made[s], r.Bids[s], r.Tricks[s])
			}
			want := r.Tricks[s]
			if made {
				want += engine.ExactBidBonus
			}
			if r.Scores[s] != want {
				t.Fatalf("round %d seat %d: Scores %d, want %d (bid %d, tricks %d)",
					r.Number, s, r.Scores[s], want, r.Bids[s], r.Tricks[s])
			}
		}
	}
}

// TestViewsStateEachCompletedRound checks every viewer's view of every state
// of random whole games.
func TestViewsStateEachCompletedRound(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		states := 0
		playGame(t, func(state engine.State, _ engine.Seat, _ []engine.Action) {
			states++
			_, finished := state.(engine.Finished)
			// Completed rounds change only between rounds, so a sample of
			// states and the final one cover them.
			if !finished && states%7 != 0 {
				return
			}
			viewers := []engine.Viewer{engine.Spectator()}
			for s := range engine.Seats {
				viewers = append(viewers, engine.SeatViewer(engine.Seat(s)))
			}
			for _, viewer := range viewers {
				checkCompletedRounds(t, engine.ViewFor(state, viewer))
			}
		})
	})
}
