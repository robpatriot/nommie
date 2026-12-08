package engine_test

import (
	"testing"

	"github.com/robpatriot/nommie/internal/engine"
)

func mustCard(t *testing.T, text string) engine.Card {
	t.Helper()
	c, err := engine.ParseCard(text)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// TestBeats states the trick rule one pair of cards at a time: the best card
// so far is of the suit led or a trump, and the card played after it wins only
// by a higher rank of the same suit or by being a trump.
func TestBeats(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name       string
		card, best string
		trump      engine.Trump
		want       bool
	}{
		{"higher of the same suit", "KH", "9H", engine.TrumpSpades, true},
		{"lower of the same suit", "9H", "KH", engine.TrumpSpades, false},
		{"higher of the same suit, no trumps", "AC", "2C", engine.NoTrumps, true},
		{"lower of the same suit, no trumps", "2C", "AC", engine.NoTrumps, false},
		{"higher trump on a trump", "QS", "JS", engine.TrumpSpades, true},
		{"lower trump on a trump", "JS", "QS", engine.TrumpSpades, false},
		{"trump on a side suit", "2S", "AH", engine.TrumpSpades, true},
		{"side suit on a trump", "AH", "2S", engine.TrumpSpades, false},
		{"discard on a side suit", "AD", "2H", engine.TrumpSpades, false},
		{"higher discard on a side suit", "AD", "KH", engine.TrumpClubs, false},
		{"other suit with no trumps", "AD", "2H", engine.NoTrumps, false},
		{"another side suit is no trump", "AH", "2C", engine.TrumpDiamonds, false},
		{"trump suit is the one chosen", "2D", "AC", engine.TrumpDiamonds, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := engine.Beats(mustCard(t, tc.card), mustCard(t, tc.best), tc.trump); got != tc.want {
				t.Fatalf("Beats(%s, %s, %v) = %v, want %v", tc.card, tc.best, tc.trump, got, tc.want)
			}
		})
	}
}

// TestBeatsSameSuit checks, over every pair of cards of one suit and every
// trump choice, that the later card wins exactly when its rank is higher, so
// that a card never beats itself.
func TestBeatsSameSuit(t *testing.T) {
	t.Parallel()
	for trump := engine.TrumpClubs; trump <= engine.NoTrumps; trump++ {
		for suit := engine.Clubs; suit <= engine.Spades; suit++ {
			for a := engine.Two; a <= engine.Ace; a++ {
				for b := engine.Two; b <= engine.Ace; b++ {
					x, y := engine.Card{Rank: a, Suit: suit}, engine.Card{Rank: b, Suit: suit}
					if got, want := engine.Beats(x, y, trump), a > b; got != want {
						t.Fatalf("Beats(%v, %v, %v) = %v, want %v", x, y, trump, got, want)
					}
				}
			}
		}
	}
}

// TestBeatsAcrossSuits checks every pair of cards of different suits: the
// later card wins exactly when its suit is the trump suit.
func TestBeatsAcrossSuits(t *testing.T) {
	t.Parallel()
	for trump := engine.TrumpClubs; trump <= engine.NoTrumps; trump++ {
		for s1 := engine.Clubs; s1 <= engine.Spades; s1++ {
			for s2 := engine.Clubs; s2 <= engine.Spades; s2++ {
				if s1 == s2 {
					continue
				}
				for _, r1 := range []engine.Rank{engine.Two, engine.Ace} {
					for _, r2 := range []engine.Rank{engine.Two, engine.Ace} {
						card, best := engine.Card{Rank: r1, Suit: s1}, engine.Card{Rank: r2, Suit: s2}
						want := trump != engine.NoTrumps && int(s1) == int(trump)
						if got := engine.Beats(card, best, trump); got != want {
							t.Fatalf("Beats(%v, %v, %v) = %v, want %v", card, best, trump, got, want)
						}
					}
				}
			}
		}
	}
}
