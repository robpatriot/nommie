package toolkit

import "github.com/robpatriot/nommie/internal/engine"

// Table is what a seat knows for certain about a round: its own cards, the
// cards nobody has shown yet, and which seats have shown that they hold none
// of a suit. Nothing in it is a guess.
//
// The cards not yet seen are in the other seats' hands or were never dealt:
// most of the deck stays undealt in a small round, so a card not seen is by
// no means a card in play.
type Table struct {
	Me    engine.Seat
	Trump engine.Trump
	// Unseen is every card that is neither in the seat's own hand nor
	// played.
	Unseen Cards
	// Void marks a seat that failed to follow a suit, indexed by seat and
	// then by suit counted from clubs.
	Void [engine.Seats][Suits]bool
	// Held is how many cards each seat still holds, and Undealt how many
	// were never dealt.
	Held    [engine.Seats]int
	Undealt int
}

// AtDeal returns what a seat knows before a card is played, if trump were to
// be the given choice.
func AtDeal(me engine.Seat, hand Cards, handSize int, trump engine.Trump) Table {
	t := Table{
		Me:      me,
		Trump:   trump,
		Unseen:  Deck &^ hand,
		Undealt: engine.DeckSize - engine.Seats*handSize,
	}
	for seat := range t.Held {
		t.Held[seat] = handSize
	}
	return t
}

// InPlay returns what the viewing seat knows from the tricks played so far.
func InPlay(view engine.PlayingView, me engine.Seat) Table {
	t := Table{
		Me:      me,
		Trump:   view.Trump,
		Unseen:  Deck &^ Of(view.Hand...),
		Held:    view.CardsHeld,
		Undealt: engine.DeckSize - engine.Seats*view.HandSize,
	}
	for _, trick := range view.Tricks {
		led := trick.Cards[trick.Leader].Suit
		for seat, c := range trick.Cards {
			t.saw(engine.Seat(seat), c, led)
		}
	}
	seat := view.Leader
	for _, c := range view.Plays {
		t.saw(seat, c, view.Plays[0].Suit)
		seat = seat.Next()
	}
	return t
}

// saw records a card played by seat to a trick led in the suit led.
func (t *Table) saw(seat engine.Seat, c engine.Card, led engine.Suit) {
	t.Unseen &^= Of(c)
	if c.Suit != led {
		t.Void[seat][led-engine.Clubs] = true
	}
}

// IsVoid reports whether seat has shown that it holds none of the suit.
func (t Table) IsVoid(seat engine.Seat, suit engine.Suit) bool {
	return t.Void[seat][suit-engine.Clubs]
}

// OpponentsVoid returns how many seats other than Me have shown that they
// hold none of the suit.
func (t Table) OpponentsVoid(suit engine.Suit) int {
	n := 0
	for seat := range engine.Seats {
		if engine.Seat(seat) != t.Me && t.IsVoid(engine.Seat(seat), suit) {
			n++
		}
	}
	return n
}

// UnseenIn returns how many cards of a suit have not been seen.
func (t Table) UnseenIn(suit engine.Suit) int {
	return (t.Unseen & SuitCards(suit)).Count()
}

// UnseenAbove returns how many cards that would beat c in its own suit have
// not been seen. When it is 0, c is the highest of its suit left.
func (t Table) UnseenAbove(c engine.Card) int {
	return (t.Unseen & HigherCards(c)).Count()
}
