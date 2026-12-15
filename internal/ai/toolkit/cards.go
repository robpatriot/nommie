// Package toolkit holds what every AI player shares: the facts a seat knows
// for certain about a round, and the set of cards they are kept in.
//
// Nothing here values a card, gives a chance or chooses: that is each
// player's own judgement, kept in its own package. A fact, or a calculation
// that judges nothing, enters this package when a second player needs it.
package toolkit

import (
	"math/bits"

	"github.com/robpatriot/nommie/internal/engine"
)

// Suits is how many suits the deck has, and SuitSize how many cards each.
const (
	Suits    = 4
	SuitSize = 13
)

// Cards is a set of cards, one bit for each card of the deck.
type Cards uint64

// Deck is every card.
const Deck Cards = 1<<engine.DeckSize - 1

// Of returns the set of the cards given.
func Of(list ...engine.Card) Cards {
	var set Cards
	for _, c := range list {
		set |= 1 << (uint(c.Suit-engine.Clubs)*SuitSize + uint(c.Rank-engine.Two))
	}
	return set
}

// SuitCards returns every card of a suit.
func SuitCards(suit engine.Suit) Cards {
	return (1<<SuitSize - 1) << (uint(suit-engine.Clubs) * SuitSize)
}

// HigherCards returns the cards of c's suit that rank above it.
func HigherCards(c engine.Card) Cards {
	upTo := Of(c)<<1 - 1
	return SuitCards(c.Suit) &^ upTo
}

// Count returns how many cards the set holds.
func (s Cards) Count() int {
	return bits.OnesCount64(uint64(s))
}

// CountIn returns how many cards of a suit the set holds.
func (s Cards) CountIn(suit engine.Suit) int {
	return (s & SuitCards(suit)).Count()
}

// List returns the cards of the set, by suit and then from the lowest rank
// up.
func (s Cards) List() []engine.Card {
	list := make([]engine.Card, 0, s.Count())
	for s != 0 {
		i := bits.TrailingZeros64(uint64(s))
		list = append(list, engine.Card{
			Suit: engine.Clubs + engine.Suit(i/SuitSize),
			Rank: engine.Two + engine.Rank(i%SuitSize),
		})
		s &= s - 1
	}
	return list
}

// IsTrump reports whether c is of the trump suit. No card is a trump under
// no trumps.
func IsTrump(c engine.Card, trump engine.Trump) bool {
	suit, ok := trump.Suit()
	return ok && c.Suit == suit
}

// Winning returns the card winning a trick so far, from its plays in the
// order played. There must be at least one.
func Winning(plays []engine.Card, trump engine.Trump) engine.Card {
	winning := plays[0]
	for _, c := range plays[1:] {
		if engine.Beats(c, winning, trump) {
			winning = c
		}
	}
	return winning
}
