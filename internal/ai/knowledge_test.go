package ai

import (
	"math/bits"
	"slices"
	"testing"

	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/engine"
)

// everyCard is the deck, by suit and then rank.
func everyCard() []engine.Card {
	var all []engine.Card
	for suit := engine.Clubs; suit <= engine.Spades; suit++ {
		for rank := engine.Two; rank <= engine.Ace; rank++ {
			all = append(all, engine.Card{Rank: rank, Suit: suit})
		}
	}
	return all
}

func cardSubset() *rapid.Generator[[]engine.Card] {
	return rapid.SliceOfDistinct(rapid.SampledFrom(everyCard()), func(c engine.Card) engine.Card { return c })
}

func aiSeats() [engine.Seats]engine.Occupant {
	var seats [engine.Seats]engine.Occupant
	for i := range seats {
		seats[i] = engine.AI{}
	}
	return seats
}

// gameStates plays a whole game with one player in every seat and returns
// every state from the start to the end.
func gameStates(tb testing.TB, seed engine.Seed, player Player) []engine.State {
	tb.Helper()
	start, _, err := engine.StartWithoutPregame(seed, aiSeats())
	if err != nil {
		tb.Fatal(err)
	}
	var state engine.State = start
	states := []engine.State{state}
	for state.Phase() != engine.PhaseFinished {
		turn, err := takeTurn(state, func(engine.Seat, engine.AI) Player { return player })
		if err != nil {
			tb.Fatalf("turn not taken in phase %v: %v", state.Phase(), err)
		}
		if turn.Fault != nil {
			tb.Fatalf("fault in phase %v: %v", state.Phase(), turn.Fault)
		}
		state = turn.State
		states = append(states, state)
	}
	return states
}

func TestCardBitsAreDistinctAndInTheDeck(t *testing.T) {
	t.Parallel()
	var seen cards
	for _, c := range everyCard() {
		bit := cardBit(c)
		if bits.OnesCount64(uint64(bit)) != 1 {
			t.Fatalf("cardBit(%v) = %b, want one bit", c, bit)
		}
		if seen&bit != 0 {
			t.Fatalf("cardBit(%v) is shared", c)
		}
		seen |= bit
	}
	if seen != deck || deck.count() != engine.DeckSize {
		t.Fatalf("the 52 cards give %b, deck is %b with %d cards", seen, deck, deck.count())
	}
}

func TestSuitCardsAndHigherCards(t *testing.T) {
	t.Parallel()
	var union cards
	for suit := engine.Clubs; suit <= engine.Spades; suit++ {
		set := suitCards(suit)
		if set.count() != 13 || union&set != 0 {
			t.Fatalf("suitCards(%v) has %d cards or overlaps another suit", suit, set.count())
		}
		union |= set
		for _, c := range set.list() {
			if c.Suit != suit {
				t.Fatalf("suitCards(%v) holds %v", suit, c)
			}
		}
	}
	if union != deck {
		t.Fatal("the four suits do not make the deck")
	}
	for _, c := range everyCard() {
		var want []engine.Card
		for rank := c.Rank + 1; rank <= engine.Ace; rank++ {
			want = append(want, engine.Card{Rank: rank, Suit: c.Suit})
		}
		if got := higherCards(c).list(); !slices.Equal(got, want) {
			t.Fatalf("higherCards(%v) = %v, want %v", c, got, want)
		}
	}
}

func TestCardSetRoundTripsAndIsOrdered(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		in := cardSubset().Draw(t, "cards")
		set := cardsOf(in)
		if set.count() != len(in) {
			t.Fatalf("count = %d for %d distinct cards", set.count(), len(in))
		}
		list := set.list()
		if len(list) != len(in) {
			t.Fatalf("list has %d cards, want %d", len(list), len(in))
		}
		want := slices.Clone(in)
		slices.SortFunc(want, func(a, b engine.Card) int {
			if a.Suit != b.Suit {
				return int(a.Suit) - int(b.Suit)
			}
			return int(a.Rank) - int(b.Rank)
		})
		if !slices.Equal(list, want) {
			t.Fatalf("list = %v, want %v", list, want)
		}
		if cardsOf(list) != set {
			t.Fatal("cardsOf(list) is not the set")
		}
	})
}

func TestEmptySet(t *testing.T) {
	t.Parallel()
	if cardsOf(nil) != 0 || cards(0).count() != 0 || len(cards(0).list()) != 0 {
		t.Fatal("the empty set is not empty")
	}
}

func TestTableAtDeal(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		size := rapid.IntRange(1, 13).Draw(t, "size")
		hand := rapid.SliceOfNDistinct(rapid.SampledFrom(everyCard()), size, size,
			func(c engine.Card) engine.Card { return c }).Draw(t, "hand")
		me := engine.Seat(rapid.IntRange(0, 3).Draw(t, "seat"))
		tb := tableAtDeal(me, cardsOf(hand), size, engine.NoTrumps)

		if tb.unseen.count() != engine.DeckSize-size {
			t.Fatalf("unseen holds %d cards, want %d", tb.unseen.count(), engine.DeckSize-size)
		}
		if tb.unseen&cardsOf(hand) != 0 {
			t.Fatal("unseen holds a card of the hand")
		}
		if tb.undealt != engine.DeckSize-engine.Seats*size {
			t.Fatalf("undealt = %d, want %d", tb.undealt, engine.DeckSize-engine.Seats*size)
		}
		for seat := range engine.Seats {
			if tb.held[seat] != size {
				t.Fatalf("held[%d] = %d, want %d", seat, tb.held[seat], size)
			}
			for suit := engine.Clubs; suit <= engine.Spades; suit++ {
				if tb.isVoid(engine.Seat(seat), suit) {
					t.Fatalf("seat %d void in %v before any card is played", seat, suit)
				}
			}
		}
	})
}

// twoCardDeal is a seat holding the king of spades and the two of clubs at the
// deal of a round of two cards: 44 cards undealt, 50 unseen.
func twoCardDeal(trump engine.Trump) table {
	hand := cardsOf([]engine.Card{{Rank: engine.King, Suit: engine.Spades}, {Rank: engine.Two, Suit: engine.Clubs}})
	return tableAtDeal(0, hand, 2, trump)
}

func TestWorkedExampleAtTheDeal(t *testing.T) {
	t.Parallel()
	king := engine.Card{Rank: engine.King, Suit: engine.Spades}
	tb := twoCardDeal(engine.NoTrumps)
	if got := tb.unseenAbove(king); got != 1 {
		t.Fatalf("unseenAbove(king) = %d, want 1", got)
	}
	// One unseen higher card among 50 places, and the opponent holds two of
	// them: 1 - C(49,2)/C(50,2) = 1 - 1176/1225.
	if got, want := tb.holdsAbove(1, king), 0.04; !near(got, want) {
		t.Fatalf("holdsAbove = %v, want %v", got, want)
	}
	if got, want := tb.canBeat(1, king, engine.Spades), 0.04; !near(got, want) {
		t.Fatalf("canBeat with no trumps = %v, want %v", got, want)
	}
	if got := tb.holdsTrump(1); got != 0 {
		t.Fatalf("holdsTrump with no trumps = %v, want 0", got)
	}
	// 12 unseen spades: no spade in two cards is C(38,2)/C(50,2) = 703/1225.
	if got, want := tb.voidChance(1, engine.Spades), 703.0/1225; !near(got, want) {
		t.Fatalf("voidChance = %v, want %v", got, want)
	}

	hearts := twoCardDeal(engine.TrumpHearts)
	// 13 unseen hearts: no heart in two cards is C(37,2)/C(50,2) = 666/1225.
	if got, want := hearts.holdsTrump(1), 559.0/1225; !near(got, want) {
		t.Fatalf("holdsTrump = %v, want %v", got, want)
	}
}

func TestUnseenAboveCountsOnlyUnseenCards(t *testing.T) {
	t.Parallel()
	ace := engine.Card{Rank: engine.Ace, Suit: engine.Hearts}
	king := engine.Card{Rank: engine.King, Suit: engine.Hearts}
	tb := tableAtDeal(0, cardsOf([]engine.Card{ace, king}), 2, engine.NoTrumps)
	if got := tb.unseenAbove(ace); got != 0 {
		t.Errorf("unseenAbove(ace) = %d, want 0", got)
	}
	if got := tb.unseenAbove(king); got != 0 {
		t.Errorf("unseenAbove(king) with the ace held = %d, want 0", got)
	}
	if got := tb.unseenAbove(engine.Card{Rank: engine.Two, Suit: engine.Hearts}); got != 10 {
		t.Errorf("unseenAbove(two) = %d, want 10", got)
	}
}

func TestNoCardsHeldCannotBeat(t *testing.T) {
	t.Parallel()
	best := engine.Card{Rank: engine.Two, Suit: engine.Clubs}
	for _, trump := range []engine.Trump{engine.TrumpClubs, engine.TrumpHearts, engine.NoTrumps} {
		tb := tableAtDeal(0, 0, 0, trump)
		for seat := engine.Seat(1); seat < engine.Seats; seat++ {
			if got := tb.canBeat(seat, best, engine.Clubs); got != 0 {
				t.Errorf("trump %v: canBeat for a seat with no cards = %v, want 0", trump, got)
			}
		}
	}
}

func inUnit(x float64) bool {
	return x >= -tolerance && x <= 1+tolerance
}

// TestTableInPlayMatchesTheGame plays whole games and compares what each seat
// knows at every point of play with the real state.
func TestTableInPlayMatchesTheGame(t *testing.T) {
	t.Parallel()
	for _, seed := range []engine.Seed{{11}, {12}} {
		for _, state := range gameStates(t, seed, randomPlayer{}) {
			if p, ok := state.(engine.Playing); ok {
				checkTable(t, p)
			}
		}
	}
}

func checkTable(t *testing.T, p engine.Playing) {
	t.Helper()
	// Every card played so far, and the suit each trick was led in.
	played := map[engine.Card]bool{}
	var expectVoid [engine.Seats][suits + 1]bool
	for _, trick := range p.Tricks {
		led := trick.Cards[trick.Leader].Suit
		for seat, c := range trick.Cards {
			played[c] = true
			if c.Suit != led {
				expectVoid[seat][led] = true
			}
		}
	}
	for i, c := range p.Plays {
		played[c] = true
		if c.Suit != p.Plays[0].Suit {
			expectVoid[(int(p.Leader)+i)%engine.Seats][p.Plays[0].Suit] = true
		}
	}

	for me := engine.Seat(0); me < engine.Seats; me++ {
		view, ok := engine.ViewFor(p, engine.SeatViewer(me)).(engine.PlayingView)
		if !ok {
			t.Fatal("view is not a PlayingView")
		}
		tb := tableInPlay(view, me)

		own := map[engine.Card]bool{}
		for _, c := range p.Hands[me] {
			own[c] = true
		}
		var wantUnseen []engine.Card
		for _, c := range everyCard() {
			if !played[c] && !own[c] {
				wantUnseen = append(wantUnseen, c)
			}
		}
		if got := tb.unseen.list(); !slices.Equal(got, wantUnseen) {
			t.Fatalf("seat %d, round %d: unseen = %v, want %v", me, p.Number, got, wantUnseen)
		}
		if got, want := tb.undealt, engine.DeckSize-engine.Seats*p.HandSize(); got != want {
			t.Fatalf("undealt = %d, want %d", got, want)
		}
		for seat := engine.Seat(0); seat < engine.Seats; seat++ {
			if tb.held[seat] != len(p.Hands[seat]) {
				t.Fatalf("held[%d] = %d, want %d", seat, tb.held[seat], len(p.Hands[seat]))
			}
			for suit := engine.Clubs; suit <= engine.Spades; suit++ {
				if got := tb.isVoid(seat, suit); got != expectVoid[seat][suit] {
					t.Fatalf("round %d: void[%d][%v] = %v, want %v", p.Number, seat, suit, got, !got)
				}
				if tb.isVoid(seat, suit) && slices.ContainsFunc(p.Hands[seat], func(c engine.Card) bool { return c.Suit == suit }) {
					t.Fatalf("seat %d marked void in %v but holds one", seat, suit)
				}
			}
		}

		for _, c := range everyCard() {
			higherUnseen := slices.ContainsFunc(wantUnseen, func(u engine.Card) bool {
				return u.Suit == c.Suit && u.Rank > c.Rank
			})
			if got := tb.unseenAbove(c); (got == 0) == higherUnseen {
				t.Fatalf("unseenAbove(%v) = %d with higher unseen = %v", c, got, higherUnseen)
			}
		}

		trumpSuit, hasTrump := p.Trump.Suit()
		for seat := engine.Seat(0); seat < engine.Seats; seat++ {
			if seat == me {
				continue
			}
			for suit := engine.Clubs; suit <= engine.Spades; suit++ {
				chance := tb.voidChance(seat, suit)
				if !inUnit(chance) {
					t.Fatalf("voidChance(%d, %v) = %v", seat, suit, chance)
				}
				if tb.isVoid(seat, suit) && chance != 1 {
					t.Fatalf("voidChance of a known void = %v, want 1", chance)
				}
			}
			if chance := tb.holdsTrump(seat); !inUnit(chance) ||
				(hasTrump && tb.isVoid(seat, trumpSuit) && chance != 0) ||
				(!hasTrump && chance != 0) {
				t.Fatalf("holdsTrump(%d) = %v with trump %v", seat, chance, p.Trump)
			}
			for _, c := range p.Hands[me] {
				above := tb.holdsAbove(seat, c)
				if !inUnit(above) || (tb.isVoid(seat, c.Suit) && above != 0) {
					t.Fatalf("holdsAbove(%d, %v) = %v", seat, c, above)
				}
				beat := tb.canBeat(seat, c, c.Suit)
				if !inUnit(beat) || (tb.held[seat] == 0 && beat != 0) {
					t.Fatalf("canBeat(%d, %v) = %v with %d cards held", seat, c, beat, tb.held[seat])
				}
			}
		}
	}
}
