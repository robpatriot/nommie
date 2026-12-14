package ai

import (
	"fmt"
	"math"
	"reflect"
	"slices"
	"testing"

	"github.com/robpatriot/nommie/internal/engine"
)

// offered returns the choices of a list of scored options, and fails if a
// score is not a finite number or a choice is offered twice.
func offered[T comparable](t *testing.T, options []option[T]) []T {
	t.Helper()
	var out []T
	for _, o := range options {
		if math.IsNaN(o.score) || math.IsInf(o.score, 0) {
			t.Fatalf("option %v has score %v", o.choice, o.score)
		}
		if slices.Contains(out, o.choice) {
			t.Fatalf("option %v offered twice", o.choice)
		}
		out = append(out, o.choice)
	}
	return out
}

func sameSet[T comparable](a, b []T) bool {
	return len(a) == len(b) && !slices.ContainsFunc(a, func(x T) bool { return !slices.Contains(b, x) })
}

// checkOptions requires that the options of the seat to act are exactly the
// legal choices of its view.
func checkOptions(t *testing.T, p ReckonerPlayer, state engine.State) {
	t.Helper()
	seat, due := engine.ToAct(state)
	if !due {
		return
	}
	switch view := engine.ViewFor(state, engine.SeatViewer(seat)).(type) {
	case engine.BiddingView:
		var legal []int
		for _, o := range view.Options {
			if o.Reason == 0 {
				legal = append(legal, o.Tricks)
			}
		}
		if got := offered(t, p.bids(view)); !sameSet(got, legal) {
			t.Fatalf("round %d: bids offered %v, legal %v", view.Number, got, legal)
		}
	case engine.TrumpSelectionView:
		if got := offered(t, p.trumps(view)); !sameSet(got, view.Choices) {
			t.Fatalf("round %d: trumps offered %v, legal %v", view.Number, got, view.Choices)
		}
	case engine.PlayingView:
		if got := offered(t, p.plays(view)); !sameSet(got, view.Playable) {
			t.Fatalf("round %d: cards offered %v, playable %v", view.Number, got, view.Playable)
		}
	case engine.PregameView, engine.FinishedView, engine.AbandonedView:
		t.Fatalf("view %T for a seat to act", view)
	}
}

// TestReckonerPlayerOffersExactlyTheLegalChoices plays a whole game on each of
// three seeds. Every turn is taken with no fault, every option offered is
// legal and every legal choice is offered, every score is a finite number,
// and the same seed gives the same game again.
func TestReckonerPlayerOffersExactlyTheLegalChoices(t *testing.T) {
	t.Parallel()
	for _, seed := range []engine.Seed{{21}, {22}, {23}} {
		t.Run(fmt.Sprintf("seed %d", seed[0]), func(t *testing.T) {
			t.Parallel()
			player := NewReckonerPlayer(DefaultSettings())
			states := gameStates(t, seed, player)
			for _, state := range states {
				checkOptions(t, player, state)
			}
			if again := gameStates(t, seed, player); !reflect.DeepEqual(states, again) {
				t.Fatal("the same seed gave a different game")
			}
			if _, ok := states[len(states)-1].(engine.Finished); !ok {
				t.Fatalf("game ended in %T", states[len(states)-1])
			}
		})
	}
}
