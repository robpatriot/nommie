package ai

import (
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
func checkOptions(t *testing.T, p RulePlayer, state engine.State) {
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

func TestSureWinners(t *testing.T) {
	t.Parallel()
	card := func(r engine.Rank, s engine.Suit) engine.Card { return engine.Card{Rank: r, Suit: s} }
	set := func(list ...engine.Card) cards { return cardsOf(list) }

	for _, tc := range []struct {
		name  string
		trump engine.Trump
		hand  cards
		gone  cards // played in earlier tricks: neither unseen nor in the trick
		trick cards
		want  int
	}{
		{"no trump suit", engine.NoTrumps,
			set(card(engine.Ace, engine.Spades), card(engine.Ace, engine.Hearts)), 0, 0, 0},
		{"held ace of trumps", engine.TrumpSpades,
			set(card(engine.Ace, engine.Spades)), 0, 0, 1},
		{"king under an unseen ace", engine.TrumpSpades,
			set(card(engine.King, engine.Spades)), 0, 0, 0},
		{"king once the ace is played", engine.TrumpSpades,
			set(card(engine.King, engine.Spades)), set(card(engine.Ace, engine.Spades)), 0, 1},
		{"non-trump aces do not count", engine.TrumpSpades,
			set(card(engine.Ace, engine.Hearts), card(engine.Ace, engine.Clubs)), 0, 0, 0},
		{"ace in the trick, K Q 2 held", engine.TrumpSpades,
			set(card(engine.King, engine.Spades), card(engine.Queen, engine.Spades), card(engine.Two, engine.Spades)),
			0, set(card(engine.Ace, engine.Spades)), 0},
		{"ace gone earlier, K Q held", engine.TrumpSpades,
			set(card(engine.King, engine.Spades), card(engine.Queen, engine.Spades)),
			set(card(engine.Ace, engine.Spades)), 0, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tb := tableAtDeal(0, tc.hand, 5, tc.trump)
			tb.unseen &^= tc.gone | tc.trick
			if got := tb.sureWinners(tc.hand, tc.trick); got != tc.want {
				t.Fatalf("sureWinners = %d, want %d", got, tc.want)
			}
		})
	}
}

// TestRulePlayerOffersExactlyTheLegalChoices plays a whole game with each
// setting variant. Every turn is taken with no fault, every option offered is
// legal and every legal choice is offered, every score is a finite number,
// and the same seed gives the same game again.
func TestRulePlayerOffersExactlyTheLegalChoices(t *testing.T) {
	t.Parallel()
	seeds := []engine.Seed{{21}, {22}, {23}}
	for i, variant := range settingsVariants() {
		seed := seeds[i%len(seeds)]
		t.Run(variant.name, func(t *testing.T) {
			t.Parallel()
			player := NewRulePlayer(variant.set)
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
