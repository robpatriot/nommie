package reckoner

import (
	"math/rand/v2"
	"testing"

	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/ai/toolkit"
	"github.com/robpatriot/nommie/internal/engine"
)

// fataler is what checkDeal needs of a test, plain or generated.
type fataler interface {
	Helper()
	Fatalf(format string, args ...any)
}

// checkDeal fails unless hands is a deal consistent with everything tb says
// for certain.
func checkDeal(t fataler, tb toolkit.Table, hands [engine.Seats]toolkit.Cards) {
	t.Helper()
	if hands[tb.Me] != 0 {
		t.Fatalf("the seat's own entry holds %v", hands[tb.Me].List())
	}
	var dealt toolkit.Cards
	for seat, hand := range hands {
		if hand&dealt != 0 {
			t.Fatalf("seat %d is dealt a card another seat has", seat)
		}
		dealt |= hand
		if engine.Seat(seat) == tb.Me {
			continue
		}
		if got := hand.Count(); got != tb.Held[seat] {
			t.Fatalf("seat %d is dealt %d cards, holds %d", seat, got, tb.Held[seat])
		}
		for _, c := range hand.List() {
			if tb.IsVoid(engine.Seat(seat), c.Suit) {
				t.Fatalf("seat %d is dealt %v, a suit it has shown out of", seat, c)
			}
		}
	}
	if seen := dealt &^ tb.Unseen; seen != 0 {
		t.Fatalf("cards seen are dealt: %v", seen.List())
	}
	if got := (tb.Unseen &^ dealt).Count(); got != tb.Undealt {
		t.Fatalf("%d unseen cards are left undealt, want %d", got, tb.Undealt)
	}
}

// position draws what a seat may know in a round: a real deal, some of each
// hand played, and the voids that the hands left allow. With tight set,
// every void the hands allow is marked, and hands are short, which makes a
// card-by-card deal likely to reach a dead end.
func position(t *rapid.T) toolkit.Table {
	size := rapid.IntRange(1, toolkit.SuitSize).Draw(t, "size")
	tight := rapid.Bool().Draw(t, "tight")
	deck := rapid.Permutation(everyCard()).Draw(t, "deck")
	me := engine.Seat(rapid.IntRange(0, engine.Seats-1).Draw(t, "me"))

	tb := toolkit.Table{Me: me, Unseen: toolkit.Deck, Undealt: engine.DeckSize - engine.Seats*size}
	var hands [engine.Seats]toolkit.Cards
	for seat := range engine.Seats {
		low := 0
		if tight {
			low = max(0, size-3)
		}
		played := rapid.IntRange(low, size).Draw(t, "played")
		hand := deck[seat*size : (seat+1)*size]
		for _, c := range hand[:played] {
			tb.Unseen &^= toolkit.Of(c)
		}
		hands[seat] = toolkit.Of(hand[played:]...)
		tb.Held[seat] = size - played
	}
	tb.Unseen &^= hands[me]
	for seat, hand := range hands {
		for s := range toolkit.Suits {
			suit := engine.Clubs + engine.Suit(s)
			if hand.CountIn(suit) == 0 && (tight || rapid.Bool().Draw(t, "void")) {
				tb.Void[seat][s] = true
			}
		}
	}
	return tb
}

// Criterion 3: every deal, and every deal by suit counts (the fallback), is
// consistent with what the seat knows for certain.
func TestDealKeepsToWhatTheSeatKnows(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		tb := position(t)
		rng := rand.New(rand.NewPCG(rapid.Uint64().Draw(t, "seed"), 0))
		for range 20 {
			checkDeal(t, tb, deal(tb, rng))
			checkDeal(t, tb, dealBySuit(tb, rng))
		}
	})
}

// Criterion 3, a position built so that a card-by-card deal often reaches a
// dead end: three seats each void in a different suit, holding one card each,
// with one unseen card of each of those suits and nothing left undealt.
func TestDealKeepsToVoidsWhereADealCanFail(t *testing.T) {
	t.Parallel()
	clubs, diamonds, hearts := toolkit.SuitCards(engine.Clubs), toolkit.SuitCards(engine.Diamonds), toolkit.SuitCards(engine.Hearts)
	unseen := clubs&-clubs | diamonds&-diamonds | hearts&-hearts
	tb := toolkit.Table{Me: 0, Unseen: unseen, Held: [engine.Seats]int{1, 1, 1, 1}}
	tb.Void[1][0] = true // clubs
	tb.Void[2][engine.Diamonds-engine.Clubs] = true
	tb.Void[3][engine.Hearts-engine.Clubs] = true
	rng := rand.New(rand.NewPCG(1, 2))
	for range 1000 {
		checkDeal(t, tb, deal(tb, rng))
	}
}
