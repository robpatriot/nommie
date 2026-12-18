package reckoner

import (
	"math"

	"github.com/robpatriot/nommie/internal/ai/toolkit"
	"github.com/robpatriot/nommie/internal/engine"
)

// choose returns the number of ways to pick k things from n, or 0 when that
// cannot be done. n is at most the size of the deck.
func choose(n, k int) float64 {
	if k < 0 || k > n {
		return 0
	}
	return ways[n][k]
}

// ways holds every value of choose, which the valuation asks for many times
// over in each decision. It is a fixed table, never changed once built.
var ways = func() (w [engine.DeckSize + 1][engine.DeckSize + 1]float64) {
	for n := range w {
		for k := 0; k <= n; k++ {
			w[n][k] = countWays(n, k)
		}
	}
	return w
}()

// countWays works out the number of ways to pick k things from n, for k from
// 0 to n.
func countWays(n, k int) float64 {
	k = min(k, n-k)
	count := 1.0
	for i := 1; i <= k; i++ {
		count = count * float64(n-k+i) / float64(i)
	}
	return count
}

// atLeast returns the chance of k or more successes in n tries, each
// succeeding with chance p independently of the others.
func atLeast(n, k int, p float64) float64 {
	sum := 0.0
	for i := k; i <= n; i++ {
		sum += choose(n, i) * math.Pow(p, float64(i)) * math.Pow(1-p, float64(n-i))
	}
	return sum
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

// handMost is the most cards a hand holds.
const handMost = toolkit.SuitSize

// lookup holds the powers and sums of chances that the valuation asks for
// with the same settings again and again, worked out once for a player. It
// gives exactly the values it replaces, so a player plays as it would
// without it. It is never changed once built.
type lookup struct {
	// atLeast[n][k] is atLeast(n, k, SuitLedChance).
	atLeast [handMost + 1][handMost + 1]float64
	// led[n] is the chance that at least one of n tricks is led in a given
	// side suit.
	led [handMost + 1]float64
	// later[w] and trumpLater[w] are LaterRoundDiscount and
	// TrumpLaterDiscount to the power w.
	later, trumpLater [handMost + 1]float64
}

func newLookup(set Settings) *lookup {
	var l lookup
	for n := range handMost + 1 {
		for k := range handMost + 1 {
			l.atLeast[n][k] = atLeast(n, k, set.SuitLedChance)
		}
		l.led[n] = 1 - math.Pow(1-set.SuitLedChance, float64(n))
		l.later[n] = math.Pow(set.LaterRoundDiscount, float64(n))
		l.trumpLater[n] = math.Pow(set.TrumpLaterDiscount, float64(n))
	}
	return &l
}
