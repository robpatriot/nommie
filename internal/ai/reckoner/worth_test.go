package reckoner

import (
	"math"
	"slices"
	"testing"

	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/ai/toolkit"
	"github.com/robpatriot/nommie/internal/engine"
)

func TestWorthAtTheDealIsOneChancePerCard(t *testing.T) {
	t.Parallel()
	set := DefaultSettings()
	rapid.Check(t, func(t *rapid.T) {
		size := rapid.IntRange(1, 13).Draw(t, "size")
		hand := rapid.SliceOfNDistinct(rapid.SampledFrom(everyCard()), size, size,
			func(c engine.Card) engine.Card { return c }).Draw(t, "hand")
		trump := engine.Trump(rapid.IntRange(int(engine.TrumpClubs), int(engine.NoTrumps)).Draw(t, "trump"))
		leading := rapid.Bool().Draw(t, "leading")
		me := engine.Seat(rapid.IntRange(0, 3).Draw(t, "seat"))

		tb := table{toolkit.AtDeal(me, toolkit.Of(hand...), size, trump)}
		got := tb.worth(toolkit.Of(hand...), set, newLookup(set), leading)
		if len(got) != size {
			t.Fatalf("%d values for %d cards", len(got), size)
		}
		for i, w := range got {
			if math.IsNaN(w) || w < 0 || w > 1 {
				t.Fatalf("worth of %v = %v", toolkit.Of(hand...).List()[i], w)
			}
		}
	})
}

func TestWorthInPlayIsOneChancePerCard(t *testing.T) {
	t.Parallel()
	set := DefaultSettings()
	for _, state := range gameStates(t, engine.Seed{13}) {
		p, ok := state.(engine.Playing)
		if !ok {
			continue
		}
		for me := engine.Seat(0); me < engine.Seats; me++ {
			view := engine.ViewFor(p, engine.SeatViewer(me)).(engine.PlayingView)
			hand := toolkit.Of(view.Hand...)
			got := table{toolkit.InPlay(view, me)}.worth(hand, set, newLookup(set), me == view.Leader)
			if len(got) != hand.Count() {
				t.Fatalf("%d values for %d cards", len(got), hand.Count())
			}
			for i, w := range got {
				if math.IsNaN(w) || w < 0 || w > 1 {
					t.Fatalf("worth of %v = %v", hand.List()[i], w)
				}
			}
		}
	}
}

func TestWorthOfNoCards(t *testing.T) {
	t.Parallel()
	if got := (table{toolkit.AtDeal(0, 0, 0, engine.TrumpSpades)}).worth(0, DefaultSettings(), newLookup(DefaultSettings()), true); len(got) != 0 {
		t.Fatalf("worth of an empty hand = %v", got)
	}
}

func TestScaled(t *testing.T) {
	t.Parallel()
	got := scaled([]float64{0.2, 0.4, 0.8}, 1.5)
	for i, want := range []float64{0.3, 0.6, 1} {
		if !near(got[i], want) {
			t.Errorf("scaled[%d] = %v, want %v", i, got[i], want)
		}
	}
	if got := scaled(nil, 2); len(got) != 0 {
		t.Errorf("scaled(nil) = %v", got)
	}
	in := []float64{0.5, 0.9}
	scaled(in, 2)
	if in[0] != 0.5 || in[1] != 0.9 {
		t.Errorf("scaled changed its input: %v", in)
	}
	// A certain winner stays certain whatever the factor, 0 included.
	for _, factor := range []float64{0, 0.5, 2} {
		if got := scaled([]float64{1, 0.5}, factor); got[0] != 1 {
			t.Errorf("scaled(1, %v) = %v, want 1", factor, got[0])
		}
	}
	rapid.Check(t, func(t *rapid.T) {
		chance := rapid.OneOf(rapid.Float64Range(0, 1), rapid.Just(1.0))
		chances := rapid.SliceOf(chance).Draw(t, "chances")
		factor := rapid.Float64Range(0, 5).Draw(t, "factor")
		before := slices.Clone(chances)
		out := scaled(chances, factor)
		if len(out) != len(chances) {
			t.Fatalf("%d values for %d chances", len(out), len(chances))
		}
		if !slices.Equal(chances, before) {
			t.Fatalf("scaled changed its input: %v, was %v", chances, before)
		}
		for i, v := range out {
			want := math.Min(chances[i]*factor, 1)
			if chances[i] >= 1 {
				want = 1
			}
			if v < 0 || v > 1 || !near(v, want) {
				t.Fatalf("scaled(%v, %v) = %v, want %v", chances[i], factor, v, want)
			}
		}
	})
}

func TestRoundScoreKnownValues(t *testing.T) {
	t.Parallel()
	counts := []float64{0.2, 0.5, 0.3} // expected tricks 0.5 + 0.6 = 1.1
	for _, tc := range []struct {
		need int
		want float64
	}{
		{0, 1.1 + 10*0.2},
		{1, 1.1 + 10*0.5},
		{2, 1.1 + 10*0.3},
		{3, 1.1},
		{-1, 1.1},
		{100, 1.1},
	} {
		if got := roundScore(counts, tc.need); !near(got, tc.want) {
			t.Errorf("roundScore(need %d) = %v, want %v", tc.need, got, tc.want)
		}
	}
	if got := roundScore([]float64{1}, 0); !near(got, 10) {
		t.Errorf("roundScore of no tricks, needing none = %v, want 10", got)
	}
}

func TestRoundScoreIsMeanPlusBonus(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		chances := rapid.SliceOfN(rapid.Float64Range(0, 1), 0, 13).Draw(t, "chances")
		counts := trickCounts(chances)
		need := rapid.IntRange(-2, len(counts)+2).Draw(t, "need")
		mean := 0.0
		for _, c := range chances {
			mean += c
		}
		want := mean
		if need >= 0 && need < len(counts) {
			want += engine.ExactBidBonus * counts[need]
		}
		if got := roundScore(counts, need); !near(got, want) {
			t.Fatalf("roundScore = %v, want %v", got, want)
		}
	})
}
