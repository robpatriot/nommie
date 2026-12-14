package reckoner

import (
	"github.com/robpatriot/nommie/internal/ai/toolkit"
	"github.com/robpatriot/nommie/internal/engine"
)

// table is the facts a seat knows, with Reckoner's chances as methods.
type table struct{ toolkit.Table }

// opponentCards returns how many cards are held by the opponents who may
// still hold the suit.
func (t table) opponentCards(suit engine.Suit) int {
	n := 0
	for seat, held := range t.Held {
		if engine.Seat(seat) != t.Me && !t.IsVoid(engine.Seat(seat), suit) {
			n += held
		}
	}
	return n
}

// pool returns how many places an unseen card of the suit may be: the hands
// of the opponents who may still hold the suit, and the undealt cards.
//
// The chances below treat those places as equally likely. That is exact
// until a seat shows out of a suit. After that it is close but not exact: a
// seat known to hold none of one suit holds more of the others than its
// number of cards alone suggests.
func (t table) pool(suit engine.Suit) int {
	return t.Undealt + t.opponentCards(suit)
}

// voidChance returns the chance that seat holds no card of the suit.
func (t table) voidChance(seat engine.Seat, suit engine.Suit) float64 {
	if t.IsVoid(seat, suit) {
		return 1
	}
	return holdsNone(t.pool(suit), t.UnseenIn(suit), t.Held[seat])
}

// holdsAbove returns the chance that seat holds a card that beats c in its
// own suit.
func (t table) holdsAbove(seat engine.Seat, c engine.Card) float64 {
	if t.IsVoid(seat, c.Suit) {
		return 0
	}
	return 1 - holdsNone(t.pool(c.Suit), t.UnseenAbove(c), t.Held[seat])
}

// holdsTrump returns the chance that seat holds a trump.
func (t table) holdsTrump(seat engine.Seat) float64 {
	trumpSuit, hasTrump := t.Trump.Suit()
	if !hasTrump || t.IsVoid(seat, trumpSuit) {
		return 0
	}
	return 1 - holdsNone(t.pool(trumpSuit), t.UnseenIn(trumpSuit), t.Held[seat])
}

// canBeat returns the chance that seat, yet to play to a trick led in the
// suit led, holds a card it would be allowed to play that beats best, the
// card winning so far.
func (t table) canBeat(seat engine.Seat, best engine.Card, led engine.Suit) float64 {
	if t.Held[seat] == 0 {
		return 0
	}
	trumpSuit, hasTrump := t.Trump.Suit()
	if hasTrump && best.Suit == trumpSuit {
		if led == trumpSuit {
			return t.holdsAbove(seat, best)
		}
		// Only a seat with none of the suit led may play a higher trump.
		return t.voidChance(seat, led) * t.holdsAbove(seat, best)
	}
	chance := t.holdsAbove(seat, best)
	if hasTrump {
		chance += t.voidChance(seat, led) * t.holdsTrump(seat)
	}
	return min(chance, 1)
}

// unruffed returns the chance that no opponent is able to trump the given
// round of a side suit, counted from 1 among the rounds still to be played:
// an opponent can if it holds fewer cards of the suit than the round's number
// and holds a trump.
func (t table) unruffed(suit engine.Suit, round int) float64 {
	chance := 1.0
	pool, unseen := t.pool(suit), t.UnseenIn(suit)
	for seat, held := range t.Held {
		s := engine.Seat(seat)
		if s == t.Me {
			continue
		}
		short := 1.0
		if !t.IsVoid(s, suit) {
			short = holdsAtMost(round-1, pool, unseen, held)
		}
		chance *= 1 - short*t.holdsTrump(s)
	}
	return chance
}

// allShorterThan returns the chance that every opponent holds at most length
// cards of the suit, so that a card led after that many rounds of it meets
// none.
func (t table) allShorterThan(suit engine.Suit, length int) float64 {
	chance := 1.0
	pool, unseen := t.pool(suit), t.UnseenIn(suit)
	for seat, held := range t.Held {
		if s := engine.Seat(seat); s != t.Me && !t.IsVoid(s, suit) {
			chance *= holdsAtMost(length, pool, unseen, held)
		}
	}
	return chance
}
