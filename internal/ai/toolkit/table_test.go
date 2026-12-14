package toolkit

import (
	"math/bits"
	"math/rand/v2"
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

// gameStates plays a whole game through the engine alone, making at each
// state one of its legal actions at random, and returns every state from the
// start to the end.
func gameStates(tb testing.TB, seed engine.Seed) []engine.State {
	tb.Helper()
	start, _, err := engine.StartWithoutPregame(seed, aiSeats())
	if err != nil {
		tb.Fatal(err)
	}
	rng := rand.New(rand.NewPCG(uint64(seed[0]), 0))
	var state engine.State = start
	states := []engine.State{state}
	for state.Phase() != engine.PhaseFinished {
		seat, due := engine.ToAct(state)
		if !due {
			tb.Fatalf("no seat to act in phase %v", state.Phase())
		}
		legal := engine.LegalActions(state)
		next, _, err := engine.Apply(state, seat, legal[rng.IntN(len(legal))])
		if err != nil {
			tb.Fatalf("legal action refused in phase %v: %v", state.Phase(), err)
		}
		state = next
		states = append(states, state)
	}
	return states
}

func TestCardBitsAreDistinctAndInTheDeck(t *testing.T) {
	t.Parallel()
	var seen Cards
	for _, c := range everyCard() {
		bit := Of(c)
		if bits.OnesCount64(uint64(bit)) != 1 {
			t.Fatalf("Of(%v) = %b, want one bit", c, bit)
		}
		if seen&bit != 0 {
			t.Fatalf("Of(%v) is shared", c)
		}
		seen |= bit
	}
	if seen != Deck || Deck.Count() != engine.DeckSize {
		t.Fatalf("the 52 cards give %b, deck is %b with %d cards", seen, Deck, Deck.Count())
	}
}

func TestSuitCardsAndHigherCards(t *testing.T) {
	t.Parallel()
	var union Cards
	for suit := engine.Clubs; suit <= engine.Spades; suit++ {
		set := SuitCards(suit)
		if set.Count() != 13 || union&set != 0 {
			t.Fatalf("SuitCards(%v) has %d cards or overlaps another suit", suit, set.Count())
		}
		union |= set
		for _, c := range set.List() {
			if c.Suit != suit {
				t.Fatalf("SuitCards(%v) holds %v", suit, c)
			}
		}
	}
	if union != Deck {
		t.Fatal("the four suits do not make the deck")
	}
	for _, c := range everyCard() {
		var want []engine.Card
		for rank := c.Rank + 1; rank <= engine.Ace; rank++ {
			want = append(want, engine.Card{Rank: rank, Suit: c.Suit})
		}
		if got := HigherCards(c).List(); !slices.Equal(got, want) {
			t.Fatalf("HigherCards(%v) = %v, want %v", c, got, want)
		}
	}
}

func TestCardSetRoundTripsAndIsOrdered(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		in := cardSubset().Draw(t, "cards")
		set := Of(in...)
		if set.Count() != len(in) {
			t.Fatalf("count = %d for %d distinct cards", set.Count(), len(in))
		}
		list := set.List()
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
		if Of(list...) != set {
			t.Fatal("Of(list...) is not the set")
		}
	})
}

func TestEmptySet(t *testing.T) {
	t.Parallel()
	if Of() != 0 || Cards(0).Count() != 0 || len(Cards(0).List()) != 0 {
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
		tb := AtDeal(me, Of(hand...), size, engine.NoTrumps)

		if tb.Unseen.Count() != engine.DeckSize-size {
			t.Fatalf("unseen holds %d cards, want %d", tb.Unseen.Count(), engine.DeckSize-size)
		}
		if tb.Unseen&Of(hand...) != 0 {
			t.Fatal("unseen holds a card of the hand")
		}
		if tb.Undealt != engine.DeckSize-engine.Seats*size {
			t.Fatalf("undealt = %d, want %d", tb.Undealt, engine.DeckSize-engine.Seats*size)
		}
		for seat := range engine.Seats {
			if tb.Held[seat] != size {
				t.Fatalf("held[%d] = %d, want %d", seat, tb.Held[seat], size)
			}
			for suit := engine.Clubs; suit <= engine.Spades; suit++ {
				if tb.IsVoid(engine.Seat(seat), suit) {
					t.Fatalf("seat %d void in %v before any card is played", seat, suit)
				}
			}
		}
	})
}

func TestUnseenAboveCountsOnlyUnseenCards(t *testing.T) {
	t.Parallel()
	ace := engine.Card{Rank: engine.Ace, Suit: engine.Hearts}
	king := engine.Card{Rank: engine.King, Suit: engine.Hearts}
	tb := AtDeal(0, Of(ace, king), 2, engine.NoTrumps)
	if got := tb.UnseenAbove(ace); got != 0 {
		t.Errorf("unseenAbove(ace) = %d, want 0", got)
	}
	if got := tb.UnseenAbove(king); got != 0 {
		t.Errorf("unseenAbove(king) with the ace held = %d, want 0", got)
	}
	if got := tb.UnseenAbove(engine.Card{Rank: engine.Two, Suit: engine.Hearts}); got != 10 {
		t.Errorf("unseenAbove(two) = %d, want 10", got)
	}
}

// TestTableInPlayMatchesTheGame plays whole games and compares what each seat
// knows at every point of play with the real state.
func TestTableInPlayMatchesTheGame(t *testing.T) {
	t.Parallel()
	for _, seed := range []engine.Seed{{11}, {12}} {
		for _, state := range gameStates(t, seed) {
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
	var expectVoid [engine.Seats][Suits + 1]bool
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
		tb := InPlay(view, me)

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
		if got := tb.Unseen.List(); !slices.Equal(got, wantUnseen) {
			t.Fatalf("seat %d, round %d: unseen = %v, want %v", me, p.Number, got, wantUnseen)
		}
		if got, want := tb.Undealt, engine.DeckSize-engine.Seats*p.HandSize(); got != want {
			t.Fatalf("undealt = %d, want %d", got, want)
		}
		for seat := engine.Seat(0); seat < engine.Seats; seat++ {
			if tb.Held[seat] != len(p.Hands[seat]) {
				t.Fatalf("held[%d] = %d, want %d", seat, tb.Held[seat], len(p.Hands[seat]))
			}
			for suit := engine.Clubs; suit <= engine.Spades; suit++ {
				if got := tb.IsVoid(seat, suit); got != expectVoid[seat][suit] {
					t.Fatalf("round %d: void[%d][%v] = %v, want %v", p.Number, seat, suit, got, !got)
				}
				if tb.IsVoid(seat, suit) && slices.ContainsFunc(p.Hands[seat], func(c engine.Card) bool { return c.Suit == suit }) {
					t.Fatalf("seat %d marked void in %v but holds one", seat, suit)
				}
			}
		}

		for _, c := range everyCard() {
			higherUnseen := slices.ContainsFunc(wantUnseen, func(u engine.Card) bool {
				return u.Suit == c.Suit && u.Rank > c.Rank
			})
			if got := tb.UnseenAbove(c); (got == 0) == higherUnseen {
				t.Fatalf("unseenAbove(%v) = %d with higher unseen = %v", c, got, higherUnseen)
			}
		}
	}
}
