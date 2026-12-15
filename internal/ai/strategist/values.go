package strategist

import (
	"github.com/robpatriot/nommie/internal/ai/toolkit"
	"github.com/robpatriot/nommie/internal/engine"
)

// suits is every suit, in the order cards are listed.
var suits = [...]engine.Suit{engine.Clubs, engine.Diamonds, engine.Hearts, engine.Spades}

// plainValues is how likely a card of each rank is to take a trick, whatever
// the size of the hand. A rank not listed is worth 0.
var plainValues = [...]float64{
	engine.Ten: 0.25, engine.Jack: 0.35, engine.Queen: 0.55, engine.King: 0.85, engine.Ace: 1.0,
}

// smallRoundRaise is how much each rank below the queen gains for each step
// by which a round is smaller than thirteen cards. A rank not listed gains
// nothing.
var smallRoundRaise = [...]float64{
	engine.Seven: 0.05, engine.Eight: 0.1, engine.Nine: 0.15, engine.Ten: 0.2, engine.Jack: 0.15,
}

func plainValue(r engine.Rank) float64 {
	return plainValues[r]
}

// scaledValue is plainValue raised for the lower cards in a small round,
// where the cards above them are often not dealt. No card is raised past the
// queen, so none is worth more than a card that beats it.
func scaledValue(r engine.Rank, handSize int) float64 {
	if r >= engine.Queen {
		return plainValue(r)
	}
	s := min(13/float64(handSize), 6.5) - 1
	return min(plainValue(r)+smallRoundRaise[r]*s, plainValue(engine.Queen))
}

// handValue is the sum of the scaled values of a hand's cards.
func handValue(hand toolkit.Cards, handSize int) float64 {
	var sum float64
	for _, c := range hand.List() {
		sum += scaledValue(c.Rank, handSize)
	}
	return sum
}

// highsOut is the share of a suit's ten, jack, queen, king and ace not yet
// seen, from 0 to 1.
func highsOut(t toolkit.Table, suit engine.Suit) float64 {
	highs := toolkit.HigherCards(engine.Card{Suit: suit, Rank: engine.Nine})
	return float64((t.Unseen & highs).Count()) / 5
}

// suitLength returns how many cards of a suit a hand holds.
func suitLength(hand toolkit.Cards, suit engine.Suit) int {
	return (hand & toolkit.SuitCards(suit)).Count()
}

// isTrump reports whether c is of the trump suit.
func isTrump(c engine.Card, trump engine.Trump) bool {
	suit, ok := trump.Suit()
	return ok && c.Suit == suit
}

// expectedTricks estimates the tricks a hand will take under the trump of
// t, from the facts in t, with tricksLeft tricks still to play.
func expectedTricks(hand toolkit.Cards, t toolkit.Table, handSize, tricksLeft int) float64 {
	e := highCardTricks(hand, t, handSize)
	trumpSuit, hasTrump := t.Trump.Suit()
	if !hasTrump {
		return e + noTrumpsLengthTricks(hand)
	}
	trumps := suitLength(hand, trumpSuit)
	return e + trumpTricks(hand, trumpSuit, handSize) +
		shortSuitTricks(hand, trumpSuit, trumps, handSize) +
		lengthTricks(hand, t, trumpSuit, trumps, tricksLeft)
}

// topDoubt is how much the high cards still out discount a held queen, king
// or ace; any lower card is discounted by lowDoubt.
var topDoubt = [...]float64{engine.Queen: 0.5, engine.King: 0.3, engine.Ace: 0.1}

const lowDoubt = 0.6

// highCardTricks counts the three highest cards held in each suit, each
// discounted by how many of the suit's high cards are still out.
func highCardTricks(hand toolkit.Cards, t toolkit.Table, handSize int) float64 {
	var sum float64
	for _, suit := range suits {
		held := (hand & toolkit.SuitCards(suit)).List()
		u := highsOut(t, suit)
		for _, c := range held[max(0, len(held)-3):] {
			doubt := lowDoubt
			if c.Rank >= engine.Queen {
				doubt = topDoubt[c.Rank]
			}
			sum += scaledValue(c.Rank, handSize) * (1 - doubt*u)
		}
	}
	return sum
}

// trumpTricks counts the trumps held, the high ones as winners and the low
// ones in part, worth more in a small round.
func trumpTricks(hand toolkit.Cards, trumpSuit engine.Suit, handSize int) float64 {
	n := suitLength(hand, trumpSuit)
	if n == 0 {
		return 0
	}
	hi := float64((hand & toolkit.HigherCards(engine.Card{Suit: trumpSuit, Rank: engine.Nine})).Count())
	lo := float64(n) - hi
	var winners float64
	switch {
	case n >= 5 && hi >= 3:
		winners = hi + 0.7*lo
	case n >= 4 && hi >= 2:
		winners = hi + 0.6*lo
	case hi >= 2:
		winners = hi + 0.5*lo
	default:
		winners = 0.9*hi + 0.4*lo
	}
	return (winners + 0.2*lo) * min(13/float64(handSize), 2.5)
}

// shortSuitTricks counts the chances to trump a suit held short.
func shortSuitTricks(hand toolkit.Cards, trumpSuit engine.Suit, trumps, handSize int) float64 {
	if trumps < 2 {
		return 0
	}
	var sum float64
	for _, suit := range suits {
		if suit == trumpSuit {
			continue
		}
		switch suitLength(hand, suit) {
		case 0:
			sum += 0.55
		case 1:
			sum += 0.25
		}
	}
	return sum * clamp(float64(trumps)/float64(handSize), 0.2, 1)
}

// noTrumpsLengthTricks counts the cards of long suits that win once the
// others are gone, and the top cards that help establish them.
func noTrumpsLengthTricks(hand toolkit.Cards) float64 {
	var sum float64
	for _, suit := range suits {
		sum += 0.55 * float64(max(suitLength(hand, suit)-3, 0))
		tops := toolkit.HigherCards(engine.Card{Suit: suit, Rank: engine.Jack})
		sum += 0.15 * float64((hand & tops).Count())
	}
	return sum
}

// lengthTricks counts the long side suits, which are safer to run with more
// trumps held and late in a round, and worthless once a seat has shown out.
func lengthTricks(hand toolkit.Cards, t toolkit.Table, trumpSuit engine.Suit, trumps, tricksLeft int) float64 {
	var sum float64
	for _, suit := range suits {
		if suit == trumpSuit {
			continue
		}
		extra := max(suitLength(hand, suit)-3, 0)
		if extra == 0 || anyVoid(t, suit) {
			continue
		}
		var f float64
		switch {
		case trumps >= 5:
			f = 0.55
		case trumps == 4:
			f = 0.45
		case trumps == 3:
			f = 0.35
		default:
			f = 0.2
		}
		switch {
		case tricksLeft <= 4:
			f += 0.2
		case tricksLeft <= 6:
			f += 0.1
		}
		sum += float64(extra) * min(f, 0.8)
	}
	return sum
}

// anyVoid reports whether any seat has shown out of the suit.
func anyVoid(t toolkit.Table, suit engine.Suit) bool {
	for seat := range engine.Seats {
		if t.IsVoid(engine.Seat(seat), suit) {
			return true
		}
	}
	return false
}

// opponentsVoid returns how many of the other seats have shown out of the
// suit.
func opponentsVoid(t toolkit.Table, suit engine.Suit) int {
	n := 0
	for seat := range engine.Seats {
		if engine.Seat(seat) != t.Me && t.IsVoid(engine.Seat(seat), suit) {
			n++
		}
	}
	return n
}

func clamp(x, lo, hi float64) float64 {
	return max(lo, min(x, hi))
}
