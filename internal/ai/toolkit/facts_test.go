package toolkit

import (
	"testing"

	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/engine"
)

var allSuits = [...]engine.Suit{engine.Clubs, engine.Diamonds, engine.Hearts, engine.Spades}

// Criterion 8: the four suits' counts add up to Count, and each is the count
// of the matching cards in List.
func TestCountInMatchesTheListAndSumsToCount(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		set := Of(cardSubset().Draw(t, "cards")...)
		total := 0
		for _, suit := range allSuits {
			want := 0
			for _, c := range set.List() {
				if c.Suit == suit {
					want++
				}
			}
			got := set.CountIn(suit)
			if got != want {
				t.Fatalf("CountIn(%v) = %d, list has %d", suit, got, want)
			}
			total += got
		}
		if total != set.Count() {
			t.Fatalf("suit counts add to %d, Count = %d", total, set.Count())
		}
	})
}

func TestCountInExamples(t *testing.T) {
	t.Parallel()
	set := Of(
		engine.Card{Rank: engine.Ace, Suit: engine.Spades},
		engine.Card{Rank: engine.Two, Suit: engine.Spades},
		engine.Card{Rank: engine.Ten, Suit: engine.Hearts},
	)
	want := map[engine.Suit]int{engine.Clubs: 0, engine.Diamonds: 0, engine.Hearts: 1, engine.Spades: 2}
	for suit, n := range want {
		if got := set.CountIn(suit); got != n {
			t.Errorf("CountIn(%v) = %d, want %d", suit, got, n)
		}
	}
	for _, suit := range allSuits {
		if got := Deck.CountIn(suit); got != 13 {
			t.Errorf("Deck.CountIn(%v) = %d, want 13", suit, got)
		}
		if got := Cards(0).CountIn(suit); got != 0 {
			t.Errorf("empty.CountIn(%v) = %d, want 0", suit, got)
		}
	}
}

// Criterion 8: a card is a trump exactly when the trump is a suit and the card
// is of it; under no trumps none is.
func TestIsTrump(t *testing.T) {
	t.Parallel()
	trumps := map[engine.Trump]engine.Suit{
		engine.TrumpClubs:    engine.Clubs,
		engine.TrumpDiamonds: engine.Diamonds,
		engine.TrumpHearts:   engine.Hearts,
		engine.TrumpSpades:   engine.Spades,
	}
	for _, c := range everyCard() {
		for trump, suit := range trumps {
			if got, want := IsTrump(c, trump), c.Suit == suit; got != want {
				t.Errorf("IsTrump(%v, %v) = %v, want %v", c, trump, got, want)
			}
		}
		if IsTrump(c, engine.NoTrumps) {
			t.Errorf("IsTrump(%v, NoTrumps) = true", c)
		}
	}
}

// Criterion 8: it is 0 for every suit at the deal, whoever the seat.
func TestOpponentsVoidIsZeroAtTheDeal(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		size := rapid.IntRange(1, 13).Draw(t, "size")
		hand := rapid.SliceOfNDistinct(rapid.SampledFrom(everyCard()), size, size,
			func(c engine.Card) engine.Card { return c }).Draw(t, "hand")
		me := engine.Seat(rapid.IntRange(0, 3).Draw(t, "seat"))
		tb := AtDeal(me, Of(hand...), size, engine.NoTrumps)
		for _, suit := range allSuits {
			if got := tb.OpponentsVoid(suit); got != 0 {
				t.Fatalf("OpponentsVoid(%v) = %d at the deal", suit, got)
			}
		}
	})
}

// Criterion 8: it counts the seats other than Me that have shown out, and not
// Me's own void.
func TestOpponentsVoidCountsOthersNotMe(t *testing.T) {
	t.Parallel()
	var tb Table
	tb.Me = 1
	tb.Void[0][engine.Hearts-engine.Clubs] = true
	tb.Void[1][engine.Hearts-engine.Clubs] = true
	tb.Void[3][engine.Hearts-engine.Clubs] = true
	tb.Void[1][0] = true
	tb.Void[2][engine.Spades-engine.Clubs] = true
	want := map[engine.Suit]int{engine.Clubs: 0, engine.Diamonds: 0, engine.Hearts: 2, engine.Spades: 1}
	for suit, n := range want {
		if got := tb.OpponentsVoid(suit); got != n {
			t.Errorf("OpponentsVoid(%v) = %d, want %d", suit, got, n)
		}
	}
}

// Criterion 8: in play, it is the number of other seats that failed to follow
// the suit in a trick, worked out here from the tricks themselves.
func TestOpponentsVoidMatchesTheTricksPlayed(t *testing.T) {
	t.Parallel()
	for _, seed := range []engine.Seed{{21}, {22}} {
		for _, state := range gameStates(t, seed) {
			p, ok := state.(engine.Playing)
			if !ok {
				continue
			}
			var shown [engine.Seats][Suits]bool
			for _, trick := range p.Tricks {
				led := trick.Cards[trick.Leader].Suit
				for seat, c := range trick.Cards {
					if c.Suit != led {
						shown[seat][led-engine.Clubs] = true
					}
				}
			}
			for i, c := range p.Plays {
				if c.Suit != p.Plays[0].Suit {
					shown[(int(p.Leader)+i)%engine.Seats][p.Plays[0].Suit-engine.Clubs] = true
				}
			}
			for me := engine.Seat(0); me < engine.Seats; me++ {
				view, ok := engine.ViewFor(p, engine.SeatViewer(me)).(engine.PlayingView)
				if !ok {
					t.Fatal("view is not a PlayingView")
				}
				tb := InPlay(view, me)
				for _, suit := range allSuits {
					want := 0
					for seat := engine.Seat(0); seat < engine.Seats; seat++ {
						if seat != me && shown[seat][suit-engine.Clubs] {
							want++
						}
					}
					if got := tb.OpponentsVoid(suit); got != want {
						t.Fatalf("round %d, seat %d: OpponentsVoid(%v) = %d, want %d", p.Number, me, suit, got, want)
					}
				}
			}
		}
	}
}
