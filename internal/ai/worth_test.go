package ai

import (
	"math"
	"testing"

	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/engine"
)

// settingsVariants is the default settings, each of the five switches turned
// off in turn, and all five off.
// They come in a fixed order, so that a failure names the same variant on
// every run.
func settingsVariants() []namedSettings {
	off := []struct {
		name    string
		turnOff func(*Settings)
	}{
		{"no ReadBids", func(s *Settings) { s.ReadBids = false }},
		{"no OverbidChance", func(s *Settings) { s.OverbidChance = false }},
		{"no ReadNeeds", func(s *Settings) { s.ReadNeeds = false }},
		{"no AnticipateLost", func(s *Settings) { s.AnticipateLost = false }},
		{"no SpoilWhenLost", func(s *Settings) { s.SpoilWhenLost = false }},
	}
	variants := []namedSettings{{"default", DefaultSettings()}}
	all := DefaultSettings()
	for _, o := range off {
		s := DefaultSettings()
		o.turnOff(&s)
		variants = append(variants, namedSettings{o.name, s})
		o.turnOff(&all)
	}
	return append(variants, namedSettings{"all off", all})
}

type namedSettings struct {
	name string
	set  Settings
}

func TestWorthAtTheDealIsOneChancePerCard(t *testing.T) {
	t.Parallel()
	variants := settingsVariants()
	rapid.Check(t, func(t *rapid.T) {
		size := rapid.IntRange(1, 13).Draw(t, "size")
		hand := rapid.SliceOfNDistinct(rapid.SampledFrom(everyCard()), size, size,
			func(c engine.Card) engine.Card { return c }).Draw(t, "hand")
		trump := engine.Trump(rapid.IntRange(int(engine.TrumpClubs), int(engine.NoTrumps)).Draw(t, "trump"))
		set := rapid.SampledFrom(variants).Draw(t, "settings").set
		leading := rapid.Bool().Draw(t, "leading")
		me := engine.Seat(rapid.IntRange(0, 3).Draw(t, "seat"))

		tb := tableAtDeal(me, cardsOf(hand), size, trump)
		got := tb.worth(cardsOf(hand), set, leading)
		if len(got) != size {
			t.Fatalf("%d values for %d cards", len(got), size)
		}
		for i, w := range got {
			if math.IsNaN(w) || w < 0 || w > 1 {
				t.Fatalf("worth of %v = %v", cardsOf(hand).list()[i], w)
			}
		}
	})
}

func TestWorthInPlayIsOneChancePerCard(t *testing.T) {
	t.Parallel()
	set := DefaultSettings()
	for _, state := range gameStates(t, engine.Seed{13}, randomPlayer{}) {
		p, ok := state.(engine.Playing)
		if !ok {
			continue
		}
		for me := engine.Seat(0); me < engine.Seats; me++ {
			view := engine.ViewFor(p, engine.SeatViewer(me)).(engine.PlayingView)
			hand := cardsOf(view.Hand)
			got := tableInPlay(view, me).worth(hand, set, me == view.Leader)
			if len(got) != hand.count() {
				t.Fatalf("%d values for %d cards", len(got), hand.count())
			}
			for i, w := range got {
				if math.IsNaN(w) || w < 0 || w > 1 {
					t.Fatalf("worth of %v = %v", hand.list()[i], w)
				}
			}
		}
	}
}

func TestWorthOfNoCards(t *testing.T) {
	t.Parallel()
	if got := tableAtDeal(0, 0, 0, engine.TrumpSpades).worth(0, DefaultSettings(), true); len(got) != 0 {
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
	rapid.Check(t, func(t *rapid.T) {
		chances := rapid.SliceOf(rapid.Float64Range(0, 1)).Draw(t, "chances")
		factor := rapid.Float64Range(0, 5).Draw(t, "factor")
		out := scaled(chances, factor)
		if len(out) != len(chances) {
			t.Fatalf("%d values for %d chances", len(out), len(chances))
		}
		for i, v := range out {
			if v < 0 || v > 1 || !near(v, math.Min(chances[i]*factor, 1)) {
				t.Fatalf("scaled(%v, %v) = %v", chances[i], factor, v)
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
