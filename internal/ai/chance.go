package ai

import "math"

// choose returns the number of ways to pick k things from n, or 0 when that
// cannot be done.
func choose(n, k int) float64 {
	if k < 0 || k > n {
		return 0
	}
	k = min(k, n-k)
	ways := 1.0
	for i := 1; i <= k; i++ {
		ways = ways * float64(n-k+i) / float64(i)
	}
	return ways
}

// holds returns the chance that a hand of size cards, drawn at random from
// pool cards of which marked are of interest, holds exactly count of them.
func holds(count, pool, marked, size int) float64 {
	all := choose(pool, size)
	if all == 0 {
		return 0
	}
	return choose(marked, count) * choose(pool-marked, size-count) / all
}

// holdsAtMost returns the chance that such a hand holds count of the marked
// cards or fewer.
func holdsAtMost(count, pool, marked, size int) float64 {
	chance := 0.0
	for held := 0; held <= count; held++ {
		chance += holds(held, pool, marked, size)
	}
	return min(chance, 1)
}

// holdsNone returns the chance that such a hand holds none of the marked
// cards.
func holdsNone(pool, marked, size int) float64 {
	if marked <= 0 || size <= 0 {
		return 1
	}
	return holds(0, pool, marked, size)
}

// trickCounts returns the chance of each number of tricks, from 0 up to
// len(chances), when each card wins with its own chance independently of the
// others.
func trickCounts(chances []float64) []float64 {
	counts := make([]float64, 1, len(chances)+1)
	counts[0] = 1
	for _, win := range chances {
		counts = append(counts, 0)
		for tricks := len(counts) - 1; tricks > 0; tricks-- {
			counts[tricks] = counts[tricks]*(1-win) + counts[tricks-1]*win
		}
		counts[0] *= 1 - win
	}
	return counts
}

// poissonAtMost returns the chance that a Poisson count with the given mean
// is at most limit.
func poissonAtMost(limit int, mean float64) float64 {
	if mean <= 0 {
		return 1
	}
	// Each term is the one before it times mean/k, starting from e^-mean;
	// summing the ratios first keeps the exponential to one call.
	term, sum := 1.0, 1.0
	for k := 1; k <= limit; k++ {
		term *= mean / float64(k)
		sum += term
	}
	return min(sum*math.Exp(-mean), 1)
}
