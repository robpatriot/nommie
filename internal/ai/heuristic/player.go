// Package heuristic is Heuristic, a simple AI player. It bids from the shape
// of its hand and not its high cards, leads the lowest card of its longest
// suit, and when following tries to take the trick only while it still needs
// tricks, otherwise playing its lowest card.
//
// Its numbers are judgements, not measurements of this game. They are kept
// as they are so that the player stays the one it is; a change to any of
// them makes a different player, which is measured and versioned as one.
package heuristic

import (
	"math"
	"math/rand/v2"

	"github.com/robpatriot/nommie/internal/ai/toolkit"
	"github.com/robpatriot/nommie/internal/engine"
)

const (
	// perLongest and perSuitHeld are what each card of the longest suit and
	// each suit held add to the tricks a hand is expected to take.
	perLongest  = 0.4
	perSuitHeld = 0.45
	// capShare is the largest share of the hand the estimate may reach.
	capShare = 0.6
	// caution scales the estimate down, to bid a little under it.
	caution = 0.9

	// noTrumpsFrom is the smallest hand that may choose no trumps, and only
	// when every suit holds between balancedLow and balancedHigh cards.
	noTrumpsFrom = 9
	balancedLow  = 2
	balancedHigh = 5

	// ruffAfter is how many cards must have been played to a trick before a
	// seat that needs tricks and holds none of the suit led plays a trump
	// that cannot win it.
	ruffAfter = 2
)

// Player is Heuristic. Its zero value is ready to use. It draws from the
// generator only to choose among equally long suits when it leads.
type Player struct{}

// Bid bids the allowed number nearest to an estimate made from the length of
// its longest suit and how many suits it holds; the lower of two equally
// near.
func (Player) Bid(view engine.BiddingView, _ *rand.Rand) int {
	hand := toolkit.Of(view.Hand...)
	held := 0
	for suit := engine.Clubs; suit <= engine.Spades; suit++ {
		if hand.CountIn(suit) > 0 {
			held++
		}
	}
	longest, _ := longestSuits(hand)
	est := caution * min(perLongest*float64(longest)+perSuitHeld*float64(held), capShare*float64(view.HandSize))
	chosen, distance := -1, math.Inf(1)
	for _, o := range view.Options {
		if o.Reason != 0 {
			continue
		}
		if d := math.Abs(float64(o.Tricks) - est); d < distance || (d == distance && o.Tricks < chosen) {
			chosen, distance = o.Tricks, d
		}
	}
	return chosen
}

// ChooseTrump chooses no trumps for a large hand with no long or short suit,
// and otherwise its longest suit, the first of equals.
func (Player) ChooseTrump(view engine.TrumpSelectionView, _ *rand.Rand) engine.Trump {
	hand := toolkit.Of(view.Hand...)
	if view.HandSize >= noTrumpsFrom {
		balanced := true
		for suit := engine.Clubs; suit <= engine.Spades; suit++ {
			if n := hand.CountIn(suit); n < balancedLow || n > balancedHigh {
				balanced = false
			}
		}
		if balanced {
			return engine.NoTrumps
		}
	}
	_, suits := longestSuits(hand)
	return engine.TrumpClubs + engine.Trump(suits[0]-engine.Clubs)
}

// PlayCard leads the lowest card of its longest suit, drawing among equally
// long ones. Following, it takes the trick as cheaply as it can while it
// needs tricks, and otherwise plays its lowest card.
func (Player) PlayCard(view engine.PlayingView, rng *rand.Rand) engine.Card {
	playable := toolkit.Of(view.Playable...)
	if len(view.Plays) == 0 {
		_, suits := longestSuits(toolkit.Of(view.Hand...))
		suit := suits[0]
		if len(suits) > 1 {
			suit = suits[rng.IntN(len(suits))]
		}
		return (playable & toolkit.SuitCards(suit)).List()[0]
	}

	cards := playable.List()
	// The playable cards are all of the suit led when the seat holds it.
	holdsLed := cards[0].Suit == view.Plays[0].Suit
	me, _ := view.Viewer.Seat()
	if view.TricksWon[me] < view.Bids[me] {
		winning := toolkit.Winning(view.Plays, view.Trump)
		for _, c := range cards {
			if engine.Beats(c, winning, view.Trump) {
				return c
			}
		}
		// A trump that cannot win, played anyway once others have played.
		if trumpSuit, ok := view.Trump.Suit(); ok && !holdsLed && len(view.Plays) >= ruffAfter {
			if trumps := playable & toolkit.SuitCards(trumpSuit); trumps != 0 {
				return trumps.List()[0]
			}
		}
	}
	if holdsLed {
		return cards[0]
	}
	return lowestDiscard(cards, view.Trump)
}

// lowestDiscard returns the lowest-ranked card that is not a trump, the first
// of equal ranks in suit order, or the lowest trump when every card is one.
// cards are in the order of toolkit.Cards.List.
func lowestDiscard(cards []engine.Card, trump engine.Trump) engine.Card {
	var low *engine.Card
	for i, c := range cards {
		if !toolkit.IsTrump(c, trump) && (low == nil || c.Rank < low.Rank) {
			low = &cards[i]
		}
	}
	if low != nil {
		return *low
	}
	return cards[0]
}

// longestSuits returns how many cards a set holds of the suit it holds most
// of, and the suits it holds that many of, in suit order.
func longestSuits(set toolkit.Cards) (int, []engine.Suit) {
	longest := 0
	var suits []engine.Suit
	for suit := engine.Clubs; suit <= engine.Spades; suit++ {
		switch n := set.CountIn(suit); {
		case n > longest:
			longest, suits = n, []engine.Suit{suit}
		case n == longest && n > 0:
			suits = append(suits, suit)
		}
	}
	return longest, suits
}
