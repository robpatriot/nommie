package reckoner

import (
	"math"
	"testing"

	"pgregory.net/rapid"
)

const tolerance = 1e-9

func near(a, b float64) bool {
	return math.Abs(a-b) <= tolerance*math.Max(1, math.Abs(b))
}

func TestChooseKnownValues(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		n, k int
		want float64
	}{
		{5, 2, 10},
		{52, 5, 2598960},
		{52, 13, 635013559600},
		{4, 0, 1},
		{4, 4, 1},
		{0, 0, 1},
		{50, 2, 1225},
		{3, 4, 0},
		{3, -1, 0},
		{0, 1, 0},
	} {
		if got := choose(tc.n, tc.k); !near(got, tc.want) {
			t.Errorf("choose(%d, %d) = %v, want %v", tc.n, tc.k, got, tc.want)
		}
	}
}

func TestChooseSymmetricAndPascal(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		n := rapid.IntRange(1, 52).Draw(t, "n")
		k := rapid.IntRange(0, n).Draw(t, "k")
		if a, b := choose(n, k), choose(n, n-k); !near(a, b) {
			t.Fatalf("choose(%d, %d) = %v but choose(%d, %d) = %v", n, k, a, n, n-k, b)
		}
		if k >= 1 {
			if got, want := choose(n, k), choose(n-1, k-1)+choose(n-1, k); !near(got, want) {
				t.Fatalf("choose(%d, %d) = %v, Pascal's rule gives %v", n, k, got, want)
			}
		}
	})
}

func TestHoldsKnownValues(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name                      string
		count, pool, marked, size int
		want                      float64
	}{
		{"one marked card in a two-card hand", 0, 50, 1, 2, 1176.0 / 1225},
		{"one marked card held", 1, 50, 1, 2, 49.0 / 1225},
		{"three marked in ten, none in two", 0, 10, 3, 2, 21.0 / 45},
		{"three marked in ten, one in two", 1, 10, 3, 2, 21.0 / 45},
		{"three marked in ten, two in two", 2, 10, 3, 2, 3.0 / 45},
		{"more than the hand can hold", 3, 10, 3, 2, 0},
		{"more than are marked", 2, 10, 1, 5, 0},
		{"hand as large as the pool", 3, 10, 3, 10, 1},
		{"empty hand holds none", 0, 10, 3, 0, 1},
		{"hand larger than the pool", 0, 5, 1, 6, 0},
	} {
		if got := holds(tc.count, tc.pool, tc.marked, tc.size); !near(got, tc.want) {
			t.Errorf("%s: holds(%d, %d, %d, %d) = %v, want %v",
				tc.name, tc.count, tc.pool, tc.marked, tc.size, got, tc.want)
		}
	}
}

// handOf draws the figures of a hand drawn from a pool: its size, the marked
// cards in the pool and the hand's size.
func handOf(t *rapid.T) (pool, marked, size int) {
	pool = rapid.IntRange(1, 52).Draw(t, "pool")
	marked = rapid.IntRange(0, pool).Draw(t, "marked")
	size = rapid.IntRange(0, pool).Draw(t, "size")
	return pool, marked, size
}

func TestHoldsIsADistribution(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		pool, marked, size := handOf(t)
		sum, mean := 0.0, 0.0
		for count := 0; count <= size; count++ {
			p := holds(count, pool, marked, size)
			if math.IsNaN(p) || p < 0 || p > 1+tolerance {
				t.Fatalf("holds(%d, %d, %d, %d) = %v", count, pool, marked, size, p)
			}
			sum += p
			mean += p * float64(count)
		}
		if !near(sum, 1) {
			t.Fatalf("holds over every count sums to %v, want 1", sum)
		}
		// The expected number of marked cards in a hand is size times the share
		// of the pool that is marked.
		if want := float64(size) * float64(marked) / float64(pool); !near(mean, want) {
			t.Fatalf("mean count = %v, want %v", mean, want)
		}
	})
}

func TestHoldsAtMostIsTheCumulative(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		pool, marked, size := handOf(t)
		previous := 0.0
		for count := 0; count <= size; count++ {
			got := holdsAtMost(count, pool, marked, size)
			if math.IsNaN(got) || got < 0 || got > 1 {
				t.Fatalf("holdsAtMost(%d, %d, %d, %d) = %v", count, pool, marked, size, got)
			}
			if got < previous-tolerance {
				t.Fatalf("holdsAtMost fell from %v to %v at count %d", previous, got, count)
			}
			previous = got
		}
		if !near(previous, 1) {
			t.Fatalf("holdsAtMost(%d, %d, %d, %d) = %v, want 1", size, pool, marked, size, previous)
		}
		if got, want := holdsAtMost(0, pool, marked, size), holds(0, pool, marked, size); !near(got, want) {
			t.Fatalf("holdsAtMost(0) = %v, want holds(0) = %v", got, want)
		}
	})
}

func TestHoldsNone(t *testing.T) {
	t.Parallel()
	if got := holdsNone(50, 0, 2); got != 1 {
		t.Errorf("no marked cards: %v, want 1", got)
	}
	if got := holdsNone(50, 5, 0); got != 1 {
		t.Errorf("empty hand: %v, want 1", got)
	}
	if got, want := holdsNone(50, 1, 2), 1176.0/1225; !near(got, want) {
		t.Errorf("holdsNone(50, 1, 2) = %v, want %v", got, want)
	}
	if got := holdsNone(10, 10, 3); got != 0 {
		t.Errorf("every card marked: %v, want 0", got)
	}
	rapid.Check(t, func(t *rapid.T) {
		pool, marked, size := handOf(t)
		got := holdsNone(pool, marked, size)
		if math.IsNaN(got) || got < 0 || got > 1+tolerance {
			t.Fatalf("holdsNone(%d, %d, %d) = %v", pool, marked, size, got)
		}
		if marked > 0 && size > 0 && !near(got, holds(0, pool, marked, size)) {
			t.Fatalf("holdsNone(%d, %d, %d) = %v, want holds(0) = %v",
				pool, marked, size, got, holds(0, pool, marked, size))
		}
	})
}

func TestTrickCountsKnownValues(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		chances []float64
		want    []float64
	}{
		{"no events", nil, []float64{1}},
		{"one fair event", []float64{0.5}, []float64{0.5, 0.5}},
		{"two fair events", []float64{0.5, 0.5}, []float64{0.25, 0.5, 0.25}},
		{"all certain", []float64{1, 1, 1}, []float64{0, 0, 0, 1}},
		{"all impossible", []float64{0, 0, 0}, []float64{1, 0, 0, 0}},
		{"mixed certain and impossible", []float64{1, 0, 1}, []float64{0, 0, 1, 0}},
		{"unequal", []float64{0.2, 0.5}, []float64{0.4, 0.5, 0.1}},
	} {
		got := trickCounts(tc.chances)
		if len(got) != len(tc.want) {
			t.Errorf("%s: %d counts, want %d", tc.name, len(got), len(tc.want))
			continue
		}
		for i := range got {
			if !near(got[i], tc.want[i]) {
				t.Errorf("%s: counts = %v, want %v", tc.name, got, tc.want)
				break
			}
		}
	}
}

func TestTrickCountsIsADistributionWithTheRightMean(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		chances := rapid.SliceOfN(rapid.Float64Range(0, 1), 0, 13).Draw(t, "chances")
		counts := trickCounts(chances)
		if len(counts) != len(chances)+1 {
			t.Fatalf("%d counts for %d chances", len(counts), len(chances))
		}
		sum, mean, want := 0.0, 0.0, 0.0
		for i, p := range counts {
			if math.IsNaN(p) || p < -tolerance || p > 1+tolerance {
				t.Fatalf("counts[%d] = %v", i, p)
			}
			sum += p
			mean += p * float64(i)
		}
		for _, c := range chances {
			want += c
		}
		if !near(sum, 1) {
			t.Fatalf("counts sum to %v, want 1", sum)
		}
		if !near(mean, want) {
			t.Fatalf("mean = %v, want the sum of chances %v", mean, want)
		}
	})
}

func TestTrickCountsOfCertainties(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		sure := rapid.SliceOfN(rapid.Bool(), 0, 13).Draw(t, "sure")
		chances := make([]float64, len(sure))
		wins := 0
		for i, win := range sure {
			if win {
				chances[i] = 1
				wins++
			}
		}
		counts := trickCounts(chances)
		for i, p := range counts {
			want := 0.0
			if i == wins {
				want = 1
			}
			if !near(p, want) {
				t.Fatalf("counts[%d] = %v, want %v", i, p, want)
			}
		}
	})
}

const maxHand = 13

// chanceGrid is p from 0 to 1 in steps of 0.05, with 0.25 among them.
func chanceGrid() []float64 {
	var ps []float64
	for i := 0; i <= 20; i++ {
		ps = append(ps, float64(i)/20)
	}
	return ps
}

func TestAtLeastZeroIsCertain(t *testing.T) {
	t.Parallel()
	for n := 0; n <= maxHand; n++ {
		for _, p := range chanceGrid() {
			if got := atLeast(n, 0, p); math.Abs(got-1) > 1e-9 {
				t.Errorf("atLeast(%d, 0, %v) = %v, want 1", n, p, got)
			}
		}
	}
}

func TestAtLeastMoreThanTriesIsImpossible(t *testing.T) {
	t.Parallel()
	for n := 0; n <= maxHand; n++ {
		for k := n + 1; k <= maxHand+2; k++ {
			for _, p := range chanceGrid() {
				if got := atLeast(n, k, p); got != 0 {
					t.Errorf("atLeast(%d, %d, %v) = %v, want 0", n, k, p, got)
				}
			}
		}
	}
}

func TestAtLeastOneIsComplementOfNone(t *testing.T) {
	t.Parallel()
	for n := 0; n <= maxHand; n++ {
		for _, p := range chanceGrid() {
			want := 1 - math.Pow(1-p, float64(n))
			if got := atLeast(n, 1, p); math.Abs(got-want) > 1e-12 {
				t.Errorf("atLeast(%d, 1, %v) = %v, want %v", n, p, got, want)
			}
		}
	}
}

func TestAtLeastAllIsPToTheN(t *testing.T) {
	t.Parallel()
	for n := 0; n <= maxHand; n++ {
		for _, p := range chanceGrid() {
			want := math.Pow(p, float64(n))
			if got := atLeast(n, n, p); math.Abs(got-want) > 1e-12 {
				t.Errorf("atLeast(%d, %d, %v) = %v, want %v", n, n, p, got, want)
			}
		}
	}
}

func TestAtLeastFallsWithKAndIsAChance(t *testing.T) {
	t.Parallel()
	for n := 0; n <= maxHand; n++ {
		for _, p := range chanceGrid() {
			for k := 0; k <= n; k++ {
				here := atLeast(n, k, p)
				if here < -1e-9 || here > 1+1e-9 {
					t.Errorf("atLeast(%d, %d, %v) = %v, outside 0 to 1", n, k, p, here)
				}
				if next := atLeast(n, k+1, p); next > here+1e-9 {
					t.Errorf("atLeast(%d, %d, %v) = %v exceeds atLeast(%d, %d, %v) = %v", n, k+1, p, next, n, k, p, here)
				}
			}
		}
	}
}

func TestAtLeastKnownValues(t *testing.T) {
	t.Parallel()
	tests := []struct {
		n, k int
		p    float64
		want float64
	}{
		{13, 3, 0.25, 0.6674},
		{5, 2, 0.25, 0.3672},
	}
	for _, tt := range tests {
		if got := atLeast(tt.n, tt.k, tt.p); math.Abs(got-tt.want) > 5e-5 {
			t.Errorf("atLeast(%d, %d, %v) = %v, want %v to four places", tt.n, tt.k, tt.p, got, tt.want)
		}
	}
}
