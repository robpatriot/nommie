// Package engine holds every rule of the game. It is pure: it reads no clock,
// generates no randomness and performs no I/O, so the same inputs always give
// the same result. The specification is docs/game-rules.md.
package engine

import "fmt"

// Suit is one of the four card suits. The zero value is not a suit, so an
// unset Suit cannot be mistaken for a real one.
type Suit uint8

const (
	Clubs Suit = iota + 1
	Diamonds
	Hearts
	Spades
)

// Rank is a card's rank, from Two (2) up to Ace (14). A higher Rank beats a
// lower one of the same suit. The zero value is not a rank.
type Rank uint8

const (
	Two Rank = iota + 2
	Three
	Four
	Five
	Six
	Seven
	Eight
	Nine
	Ten
	Jack
	Queen
	King
	Ace
)

// DeckSize is the number of cards in the deck.
const DeckSize = 52

// The text form of a card is its rank letter followed by its suit letter, for
// example "QS". Stored games use it, so these tables can never change.
const (
	rankLetters = "23456789TJQKA"
	suitLetters = "CDHS"
)

// Card is one playing card. The zero value is not a card.
type Card struct {
	Rank Rank
	Suit Suit
}

// Valid reports whether c is one of the 52 cards.
func (c Card) Valid() bool {
	return c.Rank >= Two && c.Rank <= Ace && c.Suit >= Clubs && c.Suit <= Spades
}

// String returns the text form of c, or a description that ParseCard rejects
// if c is not a card.
func (c Card) String() string {
	if !c.Valid() {
		return fmt.Sprintf("invalid card (rank %d, suit %d)", c.Rank, c.Suit)
	}
	return string([]byte{rankLetters[c.Rank-Two], suitLetters[c.Suit-Clubs]})
}

// ParseCard reads the text form of a card. Anything else is an error: a card
// that cannot be read is never treated as absent.
func ParseCard(s string) (Card, error) {
	if len(s) != 2 {
		return Card{}, fmt.Errorf("parsing card %q: want a rank letter and a suit letter", s)
	}
	rank, ok := indexByte(rankLetters, s[0])
	if !ok {
		return Card{}, fmt.Errorf("parsing card %q: unknown rank", s)
	}
	suit, ok := indexByte(suitLetters, s[1])
	if !ok {
		return Card{}, fmt.Errorf("parsing card %q: unknown suit", s)
	}
	return Card{Rank: Two + Rank(rank), Suit: Clubs + Suit(suit)}, nil
}

func indexByte(letters string, b byte) (uint8, bool) {
	for i := range len(letters) {
		if letters[i] == b {
			return uint8(i), true
		}
	}
	return 0, false
}

// newDeck returns the 52 cards in a fixed order: clubs, diamonds, hearts,
// spades, each from Two up to Ace. The shuffle starts from this order, so it
// is part of the permanent deal format.
func newDeck() [DeckSize]Card {
	var deck [DeckSize]Card
	i := 0
	for suit := Clubs; suit <= Spades; suit++ {
		for rank := Two; rank <= Ace; rank++ {
			deck[i] = Card{Rank: rank, Suit: suit}
			i++
		}
	}
	return deck
}
