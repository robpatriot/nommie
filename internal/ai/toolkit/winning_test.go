package toolkit

import (
	"slices"
	"testing"

	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/engine"
)

func TestWinningOfOneCardIsThatCard(t *testing.T) {
	t.Parallel()
	trumps := []engine.Trump{
		engine.TrumpClubs, engine.TrumpDiamonds, engine.TrumpHearts, engine.TrumpSpades, engine.NoTrumps,
	}
	rapid.Check(t, func(t *rapid.T) {
		c := rapid.SampledFrom(everyCard()).Draw(t, "card")
		trump := rapid.SampledFrom(trumps).Draw(t, "trump")
		if got := Winning([]engine.Card{c}, trump); got != c {
			t.Fatalf("Winning([%v], %v) = %v", c, trump, got)
		}
	})
}

// checkedTrick is a completed trick with the trump of its round, its cards in
// the order played and the card of its winner.
type checkedTrick struct {
	plays  []engine.Card
	trump  engine.Trump
	winner engine.Card
}

func tricksOf(states []engine.State) []checkedTrick {
	var out []checkedTrick
	seen := map[[2]int]bool{}
	for _, s := range states {
		p, ok := s.(engine.Playing)
		if !ok {
			continue
		}
		round := len(p.Completed)
		for i, tr := range p.Tricks {
			key := [2]int{round, i}
			if seen[key] {
				continue
			}
			seen[key] = true
			plays := make([]engine.Card, 0, engine.Seats)
			seat := tr.Leader
			for range engine.Seats {
				plays = append(plays, tr.Cards[seat])
				seat = seat.Next()
			}
			out = append(out, checkedTrick{plays: plays, trump: p.Trump, winner: tr.Cards[tr.Winner]})
		}
	}
	return out
}

func TestWinningOfACompletedTrickIsItsWinnersCard(t *testing.T) {
	t.Parallel()
	var withSuit, withoutTrumps int
	for n := byte(1); n <= 6; n++ {
		for _, tr := range tricksOf(gameStates(t, engine.Seed{n})) {
			if tr.trump == engine.NoTrumps {
				withoutTrumps++
			} else {
				withSuit++
			}
			given := slices.Clone(tr.plays)
			if got := Winning(given, tr.trump); got != tr.winner {
				t.Fatalf("seed %d: Winning(%v, %v) = %v, want %v", n, tr.plays, tr.trump, got, tr.winner)
			}
			if !slices.Equal(given, tr.plays) {
				t.Fatalf("seed %d: Winning changed its argument: %v, was %v", n, given, tr.plays)
			}
			for size := 2; size < len(tr.plays); size++ {
				prefix := slices.Clone(tr.plays[:size])
				// Folding Beats over the prefix is the expected card; when
				// the trick's winner lies within it, it is also that card.
				want := prefix[0]
				for _, c := range prefix[1:] {
					if engine.Beats(c, want, tr.trump) {
						want = c
					}
				}
				if i := slices.Index(prefix, tr.winner); i >= 0 && want != tr.winner {
					t.Fatalf("seed %d: fold over %v gives %v, but the trick's winner %v lies within it", n, prefix, want, tr.winner)
				}
				given := slices.Clone(prefix)
				if got := Winning(given, tr.trump); got != want {
					t.Fatalf("seed %d: Winning(%v, %v) = %v, want %v", n, prefix, tr.trump, got, want)
				}
				if !slices.Equal(given, prefix) {
					t.Fatalf("seed %d: Winning changed its argument: %v, was %v", n, given, prefix)
				}
			}
		}
	}
	if withSuit == 0 {
		t.Error("no checked trick had a trump suit")
	}
	if withoutTrumps == 0 {
		t.Error("no checked trick was of a round with no trumps")
	}
}
