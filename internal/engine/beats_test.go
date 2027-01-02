package engine_test

import (
	"testing"

	"github.com/robpatriot/nommie/internal/engine"
)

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
