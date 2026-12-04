package engine

import (
	"crypto/sha256"
	"encoding/binary"
	"math"
	"testing"
)

// These tests look for bias in the deal: a seat, suit or rank that is
// favoured, including in the short rounds where most of the deck is never
// dealt. They cannot prove the deal is random; they catch the faults a
// hand-written shuffle can have. The seeds are fixed, so a result never
// varies between runs.
//
// Each check runs once per batch against a limit that an unbiased deal
// exceeds about once in a thousand tries.
const (
	fairnessBatches       = 10
	fairnessDealsPerBatch = 500

	// Chi-square critical values at a significance of 0.001.
	chi2Limit3  = 16.266 // 3 degrees of freedom: 4 suits or 4 seats
	chi2Limit9  = 27.877 // 9 degrees of freedom: seats against suits
	chi2Limit12 = 32.909 // 12 degrees of freedom: 13 ranks
)

// fairnessRounds are rounds with hand sizes 13, 8 and 2.
var fairnessRounds = []int{1, 6, 12}

// fairnessSeed returns the seed of one deal in one batch of one test.
func fairnessSeed(test string, round, batch, deal int) Seed {
	h := sha256.New()
	h.Write([]byte("nommie/test/fairness/" + test))
	var nums [24]byte
	binary.BigEndian.PutUint64(nums[0:], uint64(round))
	binary.BigEndian.PutUint64(nums[8:], uint64(batch))
	binary.BigEndian.PutUint64(nums[16:], uint64(deal))
	h.Write(nums[:])
	return Seed(h.Sum(nil))
}

// chiSquare measures how far observed counts are from an equal share each.
func chiSquare(observed []int) float64 {
	total := 0
	for _, o := range observed {
		total += o
	}
	expected := float64(total) / float64(len(observed))
	sum := 0.0
	for _, o := range observed {
		d := float64(o) - expected
		sum += d * d / expected
	}
	return sum
}

// chiSquareIndependence measures whether the rows and columns of a table of
// counts are related.
func chiSquareIndependence(table [Seats][4]int) float64 {
	var rows [Seats]int
	var cols [4]int
	total := 0
	for r, row := range table {
		for c, n := range row {
			rows[r] += n
			cols[c] += n
			total += n
		}
	}
	sum := 0.0
	for r, row := range table {
		for c, n := range row {
			expected := float64(rows[r]) * float64(cols[c]) / float64(total)
			d := float64(n) - expected
			sum += d * d / expected
		}
	}
	return sum
}

func mustDeal(t *testing.T, seed Seed, round int) Hands {
	t.Helper()
	hands, err := Deal(seed, round)
	if err != nil {
		t.Fatalf("Deal(round %d): %v", round, err)
	}
	return hands
}

func undealt(seed Seed, round int) []Card {
	size, _ := HandSize(round)
	deck := shuffledDeck(seed, round)
	return deck[Seats*size:]
}

func TestDealSuitsAreFairToEverySeat(t *testing.T) {
	t.Parallel()
	for _, round := range fairnessRounds {
		for batch := range fairnessBatches {
			var bySeat [Seats][4]int
			var left [4]int
			for deal := range fairnessDealsPerBatch {
				seed := fairnessSeed("suits", round, batch, deal)
				for seat, hand := range mustDeal(t, seed, round) {
					for _, c := range hand {
						bySeat[seat][c.Suit-Clubs]++
					}
				}
				for _, c := range undealt(seed, round) {
					left[c.Suit-Clubs]++
				}
			}

			for seat := range bySeat {
				if x := chiSquare(bySeat[seat][:]); x > chi2Limit3 {
					t.Errorf("round %d batch %d seat %d: suits uneven, chi-square %.2f, counts %v",
						round, batch, seat, x, bySeat[seat])
				}
			}
			if x := chiSquareIndependence(bySeat); x > chi2Limit9 {
				t.Errorf("round %d batch %d: suits depend on seat, chi-square %.2f", round, batch, x)
			}
			if size, _ := HandSize(round); Seats*size < DeckSize {
				if x := chiSquare(left[:]); x > chi2Limit3 {
					t.Errorf("round %d batch %d: undealt suits uneven, chi-square %.2f, counts %v",
						round, batch, x, left)
				}
			}
		}
	}
}

func TestDealRanksAreFairToEverySeat(t *testing.T) {
	t.Parallel()
	for _, round := range fairnessRounds {
		for batch := range fairnessBatches {
			var bySeat [Seats][13]int
			var left [13]int
			var strongest [Seats]int
			for deal := range fairnessDealsPerBatch {
				seed := fairnessSeed("ranks", round, batch, deal)
				var strength [Seats]int
				for seat, hand := range mustDeal(t, seed, round) {
					for _, c := range hand {
						bySeat[seat][c.Rank-Two]++
						strength[seat] += int(c.Rank)
					}
				}
				// Count only an outright strongest hand: giving a tie to
				// either seat would itself favour that seat.
				best, tied := 0, false
				for seat := 1; seat < Seats; seat++ {
					switch {
					case strength[seat] > strength[best]:
						best, tied = seat, false
					case strength[seat] == strength[best]:
						tied = true
					}
				}
				if !tied {
					strongest[best]++
				}
				for _, c := range undealt(seed, round) {
					left[c.Rank-Two]++
				}
			}

			for seat := range bySeat {
				if x := chiSquare(bySeat[seat][:]); x > chi2Limit12 {
					t.Errorf("round %d batch %d seat %d: ranks uneven, chi-square %.2f", round, batch, seat, x)
				}
			}
			if x := chiSquare(strongest[:]); x > chi2Limit3 {
				t.Errorf("round %d batch %d: strongest hand favours a seat, chi-square %.2f, counts %v",
					round, batch, x, strongest)
			}
			if size, _ := HandSize(round); Seats*size < DeckSize {
				if x := chiSquare(left[:]); x > chi2Limit12 {
					t.Errorf("round %d batch %d: undealt ranks uneven, chi-square %.2f", round, batch, x)
				}
			}
		}
	}
}

// Long suits and voids are what players notice in a 13-card hand, so no seat
// may receive them more often than the others.
func TestDealLongSuitsAndVoidsAreFairToEverySeat(t *testing.T) {
	t.Parallel()
	const (
		round = 1
		// The widest allowed gap between two seats' rates of holding a suit
		// of six or more. Lenient: it is a check for gross skew only.
		maxSixPlusSpread = 0.08
	)
	for batch := range fairnessBatches {
		var sixPlus, sevenPlus, withVoid [Seats]int
		for deal := range fairnessDealsPerBatch {
			seed := fairnessSeed("shape", round, batch, deal)
			for seat, hand := range mustDeal(t, seed, round) {
				var suits [4]int
				for _, c := range hand {
					suits[c.Suit-Clubs]++
				}
				longest, void := 0, false
				for _, n := range suits {
					longest = max(longest, n)
					void = void || n == 0
				}
				if longest >= 6 {
					sixPlus[seat]++
				}
				if longest >= 7 {
					sevenPlus[seat]++
				}
				if void {
					withVoid[seat]++
				}
			}
		}

		lo, hi := sixPlus[0], sixPlus[0]
		for _, n := range sixPlus {
			lo, hi = min(lo, n), max(hi, n)
		}
		if spread := float64(hi-lo) / fairnessDealsPerBatch; spread > maxSixPlusSpread {
			t.Errorf("batch %d: suits of six or more favour a seat, counts %v", batch, sixPlus)
		}
		if x := chiSquare(sevenPlus[:]); x > chi2Limit3 {
			t.Errorf("batch %d: suits of seven or more favour a seat, chi-square %.2f, counts %v",
				batch, x, sevenPlus)
		}
		if x := chiSquare(withVoid[:]); x > chi2Limit3 {
			t.Errorf("batch %d: voids favour a seat, chi-square %.2f, counts %v", batch, x, withVoid)
		}
	}
}

// A shuffle that leaves cards near their starting places keeps suits clumped,
// since the deck starts sorted by suit. In a well-shuffled deck the number of
// neighbouring pairs of the same suit averages 51 x 12/51 = 12.
func TestShuffleDoesNotClumpSuits(t *testing.T) {
	t.Parallel()
	const (
		round        = 1
		expectedMean = 12.0
		maxDeviation = 8.0 // in standard errors: very lenient
	)
	for batch := range fairnessBatches {
		counts := make([]float64, fairnessDealsPerBatch)
		sum := 0.0
		for deal := range counts {
			deck := shuffledDeck(fairnessSeed("clumping", round, batch, deal), round)
			for i := 1; i < len(deck); i++ {
				if deck[i].Suit == deck[i-1].Suit {
					counts[deal]++
				}
			}
			sum += counts[deal]
		}
		n := float64(len(counts))
		mean := sum / n
		variance := 0.0
		for _, c := range counts {
			variance += (c - mean) * (c - mean)
		}
		variance /= n - 1
		if variance == 0 {
			t.Fatalf("batch %d: every shuffle has %v same-suit neighbours", batch, mean)
		}
		if z := (mean - expectedMean) / math.Sqrt(variance/n); math.Abs(z) > maxDeviation {
			t.Errorf("batch %d: same-suit neighbours average %.3f, want about %.0f (%.1f standard errors)",
				batch, mean, expectedMean, z)
		}
	}
}

// The tests above trust chiSquare; this checks it against a hand calculation.
func TestChiSquare(t *testing.T) {
	// Expected 25 each: (5² + 5² + 0 + 0) / 25 = 2.
	if got := chiSquare([]int{30, 20, 25, 25}); math.Abs(got-2) > 1e-9 {
		t.Errorf("chiSquare = %v, want 2", got)
	}
	if got := chiSquare([]int{7, 7, 7, 7}); got != 0 {
		t.Errorf("chiSquare of equal counts = %v, want 0", got)
	}
	even := [Seats][4]int{{5, 5, 5, 5}, {5, 5, 5, 5}, {5, 5, 5, 5}, {5, 5, 5, 5}}
	if got := chiSquareIndependence(even); got != 0 {
		t.Errorf("chiSquareIndependence of an even table = %v, want 0", got)
	}
	skewed := [Seats][4]int{{20, 0, 0, 0}, {0, 20, 0, 0}, {0, 0, 20, 0}, {0, 0, 0, 20}}
	if got := chiSquareIndependence(skewed); got < chi2Limit9 {
		t.Errorf("chiSquareIndependence of a fully dependent table = %v, want above %v", got, chi2Limit9)
	}
}
