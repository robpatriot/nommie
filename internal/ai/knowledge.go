package ai

import (
	"math/bits"

	"github.com/robpatriot/nommie/internal/engine"
)

const (
	suits    = 4
	suitSize = 13
)

// cards is a set of cards, one bit for each card of the deck.
type cards uint64

// deck is every card.
const deck cards = 1<<engine.DeckSize - 1

func cardBit(c engine.Card) cards {
	return 1 << (uint(c.Suit-engine.Clubs)*suitSize + uint(c.Rank-engine.Two))
}

func cardsOf(list []engine.Card) cards {
	var set cards
	for _, c := range list {
		set |= cardBit(c)
	}
	return set
}

// suitCards returns every card of a suit.
func suitCards(suit engine.Suit) cards {
	return (1<<suitSize - 1) << (uint(suit-engine.Clubs) * suitSize)
}

// higherCards returns the cards of c's suit that rank above it.
func higherCards(c engine.Card) cards {
	upTo := cardBit(c)<<1 - 1
	return suitCards(c.Suit) &^ upTo
}

func (s cards) count() int {
	return bits.OnesCount64(uint64(s))
}

// list returns the cards of the set, by suit and then from the lowest rank
// up.
func (s cards) list() []engine.Card {
	list := make([]engine.Card, 0, s.count())
	for s != 0 {
		i := bits.TrailingZeros64(uint64(s))
		list = append(list, engine.Card{
			Suit: engine.Clubs + engine.Suit(i/suitSize),
			Rank: engine.Two + engine.Rank(i%suitSize),
		})
		s &= s - 1
	}
	return list
}

// table is what a seat knows for certain about a round: its own cards, the
// cards nobody has shown yet, and which seats have shown that they hold none
// of a suit. Nothing in it is a guess.
//
// The cards not yet seen are in the other seats' hands or were never dealt:
// most of the deck stays undealt in a small round, so a card not seen is by
// no means a card in play.
type table struct {
	me    engine.Seat
	trump engine.Trump
	// unseen is every card that is neither in the seat's own hand nor
	// played.
	unseen cards
	// void marks a seat that failed to follow a suit, indexed by seat and
	// then by suit counted from clubs.
	void [engine.Seats][suits]bool
	// held is how many cards each seat still holds, and undealt how many
	// were never dealt.
	held    [engine.Seats]int
	undealt int
}

// tableAtDeal returns what a seat knows before a card is played, if trump
// were to be the given choice.
func tableAtDeal(me engine.Seat, hand cards, handSize int, trump engine.Trump) table {
	t := table{
		me:      me,
		trump:   trump,
		unseen:  deck &^ hand,
		undealt: engine.DeckSize - engine.Seats*handSize,
	}
	for seat := range t.held {
		t.held[seat] = handSize
	}
	return t
}

// tableInPlay returns what the viewing seat knows from the tricks played so
// far.
func tableInPlay(view engine.PlayingView, me engine.Seat) table {
	t := table{
		me:      me,
		trump:   view.Trump,
		unseen:  deck &^ cardsOf(view.Hand),
		held:    view.CardsHeld,
		undealt: engine.DeckSize - engine.Seats*view.HandSize,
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
func (t *table) saw(seat engine.Seat, c engine.Card, led engine.Suit) {
	t.unseen &^= cardBit(c)
	if c.Suit != led {
		t.void[seat][led-engine.Clubs] = true
	}
}

func (t table) isVoid(seat engine.Seat, suit engine.Suit) bool {
	return t.void[seat][suit-engine.Clubs]
}

// unseenIn returns how many cards of a suit have not been seen.
func (t table) unseenIn(suit engine.Suit) int {
	return (t.unseen & suitCards(suit)).count()
}

// unseenAbove returns how many cards that would beat c in its own suit have
// not been seen. When it is 0, c is the highest of its suit left.
func (t table) unseenAbove(c engine.Card) int {
	return (t.unseen & higherCards(c)).count()
}

// opponentCards returns how many cards are held by the opponents who may
// still hold the suit.
func (t table) opponentCards(suit engine.Suit) int {
	n := 0
	for seat, held := range t.held {
		if engine.Seat(seat) != t.me && !t.isVoid(engine.Seat(seat), suit) {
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
	return t.undealt + t.opponentCards(suit)
}

// voidChance returns the chance that seat holds no card of the suit.
func (t table) voidChance(seat engine.Seat, suit engine.Suit) float64 {
	if t.isVoid(seat, suit) {
		return 1
	}
	return holdsNone(t.pool(suit), t.unseenIn(suit), t.held[seat])
}

// holdsAbove returns the chance that seat holds a card that beats c in its
// own suit.
func (t table) holdsAbove(seat engine.Seat, c engine.Card) float64 {
	if t.isVoid(seat, c.Suit) {
		return 0
	}
	return 1 - holdsNone(t.pool(c.Suit), t.unseenAbove(c), t.held[seat])
}

// holdsTrump returns the chance that seat holds a trump.
func (t table) holdsTrump(seat engine.Seat) float64 {
	trumpSuit, hasTrump := t.trump.Suit()
	if !hasTrump || t.isVoid(seat, trumpSuit) {
		return 0
	}
	return 1 - holdsNone(t.pool(trumpSuit), t.unseenIn(trumpSuit), t.held[seat])
}

// canBeat returns the chance that seat, yet to play to a trick led in the
// suit led, holds a card it would be allowed to play that beats best, the
// card winning so far.
func (t table) canBeat(seat engine.Seat, best engine.Card, led engine.Suit) float64 {
	if t.held[seat] == 0 {
		return 0
	}
	trumpSuit, hasTrump := t.trump.Suit()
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
	pool, unseen := t.pool(suit), t.unseenIn(suit)
	for seat, held := range t.held {
		s := engine.Seat(seat)
		if s == t.me {
			continue
		}
		short := 1.0
		if !t.isVoid(s, suit) {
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
	pool, unseen := t.pool(suit), t.unseenIn(suit)
	for seat, held := range t.held {
		if s := engine.Seat(seat); s != t.me && !t.isVoid(s, suit) {
			chance *= holdsAtMost(length, pool, unseen, held)
		}
	}
	return chance
}
