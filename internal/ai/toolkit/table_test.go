package ai

import (
	"math"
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

// someTable draws a table at the deal, with some seats marked void in some
// suits, as a seat sees it after cards have been played.
func someTable(t *rapid.T) table {
	size := rapid.IntRange(1, 13).Draw(t, "size")
	hand := rapid.SliceOfNDistinct(rapid.SampledFrom(everyCard()), size, size,
		func(c engine.Card) engine.Card { return c }).Draw(t, "hand")
	trump := engine.Trump(rapid.IntRange(int(engine.TrumpClubs), int(engine.NoTrumps)).Draw(t, "trump"))
	me := engine.Seat(rapid.IntRange(0, 3).Draw(t, "seat"))
	tb := tableAtDeal(me, cardsOf(hand), size, trump)
	for seat := range engine.Seats {
		for suit := range suits {
			tb.void[seat][suit] = rapid.IntRange(0, 3).Draw(t, "void") == 0
		}
	}
	return tb
}

// tablesInPlay returns what each seat knows at every point of play of a game.
func tablesInPlay(t *testing.T) []table {
	t.Helper()
	var tables []table
	for _, state := range gameStates(t, engine.Seed{21}, randomPlayer{}) {
		p, ok := state.(engine.Playing)
		if !ok {
			continue
		}
		for me := engine.Seat(0); me < engine.Seats; me++ {
			view := engine.ViewFor(p, engine.SeatViewer(me)).(engine.PlayingView)
			tables = append(tables, tableInPlay(view, me))
		}
	}
	return tables
}

// checkUnruffed checks the properties every table's unruffed has.
func checkUnruffed(tb table, fatalf func(string, ...any)) {
	trumpSuit, hasTrump := tb.trump.Suit()
	allVoidInTrump := true
	for seat := engine.Seat(0); seat < engine.Seats; seat++ {
		if seat != tb.me && hasTrump && !tb.isVoid(seat, trumpSuit) {
			allVoidInTrump = false
		}
	}
	for suit := engine.Clubs; suit <= engine.Spades; suit++ {
		first := 1.0
		for seat := engine.Seat(0); seat < engine.Seats; seat++ {
			if seat != tb.me {
				first *= 1 - tb.voidChance(seat, suit)*tb.holdsTrump(seat)
			}
		}
		if got := tb.unruffed(suit, 1); !near(got, first) {
			fatalf("unruffed(%v, 1) = %v, want %v", suit, got, first)
		}
		previous := math.Inf(1)
		for round := 1; round <= 14; round++ {
			got := tb.unruffed(suit, round)
			if math.IsNaN(got) || got < 0 || got > 1 {
				fatalf("unruffed(%v, %d) = %v", suit, round, got)
			}
			if got > previous+tolerance {
				fatalf("unruffed(%v, %d) = %v, above %v for the round before", suit, round, got, previous)
			}
			if (!hasTrump || allVoidInTrump) && got != 1 {
				fatalf("unruffed(%v, %d) = %v with trump %v, want 1", suit, round, got, tb.trump)
			}
			previous = got
		}
	}
}

func TestUnruffedAtTheDeal(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		checkUnruffed(someTable(t), t.Fatalf)
	})
}

func TestUnruffedInPlay(t *testing.T) {
	t.Parallel()
	for _, tb := range tablesInPlay(t) {
		checkUnruffed(tb, t.Fatalf)
	}
}

// A seat known to be void in the suit trumps it whenever it holds a trump.
// The other two seats are void in trumps, so the one seat's chance is all
// that is left.
func TestUnruffedForAKnownVoid(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		tb := someTable(t)
		trumpSuit, hasTrump := tb.trump.Suit()
		if !hasTrump {
			trumpSuit = engine.Spades
			tb.trump = engine.TrumpSpades
		}
		suit := engine.Suit(rapid.IntRange(int(engine.Clubs), int(engine.Spades)).Draw(t, "suit"))
		if suit == trumpSuit {
			return
		}
		seat := tb.me.Next()
		tb.void = [engine.Seats][suits]bool{}
		tb.void[seat][suit-engine.Clubs] = true
		for other := seat.Next(); other != tb.me; other = other.Next() {
			tb.void[other][trumpSuit-engine.Clubs] = true
		}
		want := 1 - tb.holdsTrump(seat)
		for round := 1; round <= 14; round++ {
			if got := tb.unruffed(suit, round); !near(got, want) {
				t.Fatalf("unruffed(%v, %d) = %v, want %v", suit, round, got, want)
			}
		}
	})
}

func TestUnruffedWorkedExample(t *testing.T) {
	t.Parallel()
	var hand []engine.Card
	for rank := engine.Two; rank < engine.Two+5; rank++ {
		hand = append(hand, engine.Card{Rank: rank, Suit: engine.Hearts})
	}
	for rank := engine.Two; rank < engine.Two+8; rank++ {
		hand = append(hand, engine.Card{Rank: rank, Suit: engine.Clubs})
	}
	tb := tableAtDeal(0, cardsOf(hand), 13, engine.TrumpSpades)
	h := 1 - holds(0, 39, 13, 13)
	v := holds(0, 39, 8, 13)
	w := holdsAtMost(1, 39, 8, 13)
	cube := func(x float64) float64 { return x * x * x }
	if got, want := tb.unruffed(engine.Hearts, 1), cube(1-v*h); !near(got, want) {
		t.Errorf("unruffed(hearts, 1) = %v, want %v", got, want)
	}
	if got, want := tb.unruffed(engine.Hearts, 2), cube(1-w*h); !near(got, want) {
		t.Errorf("unruffed(hearts, 2) = %v, want %v", got, want)
	}
}
