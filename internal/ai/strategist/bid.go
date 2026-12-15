package strategist

import (
	"math"
	"slices"

	"github.com/robpatriot/nommie/internal/ai/toolkit"
	"github.com/robpatriot/nommie/internal/engine"
)

// bid estimates the tricks the hand will take, adjusts the estimate for what
// the table has shown, and bids the allowed number nearest to it.
func bid(view engine.BiddingView) int {
	me, _ := view.Viewer.Seat()
	hand := toolkit.Of(view.Hand...)
	size := view.HandSize
	earlier := make([]int, len(view.Bids))
	for i, b := range view.Bids {
		earlier[i] = b.Tricks
	}

	est := handEstimate(hand, size)
	est = afterBids(est, earlier, size)
	if view.Dealer.Next() == me {
		est = afterLead(est, hand, size)
	}
	est = afterBidding(est, earlier, size)
	est = afterHistory(est, view.Completed, me, size)
	est = corrected(est, size)
	return nearestBid(view.Options, est)
}

// handEstimate values the hand alone: its cards, the length of its longest
// suits and the suits it is short in, held back where it claims a large
// share of a round's tricks.
func handEstimate(hand toolkit.Cards, size int) float64 {
	h := float64(size)
	avg := h / 4
	var lengths [len(suits)]float64
	for i, suit := range suits {
		lengths[i] = float64(suitLength(hand, suit))
	}
	sorted := lengths
	slices.Sort(sorted[:])
	longest, second := sorted[len(sorted)-1], sorted[len(sorted)-2]

	shapeScale := max(h/13, 0.3)
	shortScale := max(h/13, 0.4)
	est := handValue(hand, size)*(0.8+0.15*min(13/h, 2.5)) +
		max(longest-avg, 0)*0.35*shapeScale
	for _, n := range lengths {
		switch n {
		case 0:
			est += 0.3 * shortScale
		case 1:
			est += 0.18 * shortScale
		}
	}
	if longest >= 1.5*avg && second >= 1.2*avg {
		est += max(second-avg, 0) * 0.15 * shapeScale
	}
	if size >= 6 && est/h > 0.5 {
		est *= 1 - 0.25*(est/h-0.5)
	}
	return clamp(est, 0, h)
}

// afterBids scales the estimate down when the bids made so far are above
// a fair share of the tricks, and up when they are below.
func afterBids(est float64, earlier []int, size int) float64 {
	if len(earlier) == 0 {
		return est
	}
	h := float64(size)
	sum := 0
	for _, b := range earlier {
		sum += b
	}
	d := float64(sum)/float64(len(earlier)) - h/4
	a := d * 0.08 * min(13/h, 3)
	if math.Abs(d) > 1 {
		a *= 1 + 0.2*(math.Abs(d)-1)
	}
	return est * (1 - clamp(a, -0.15, 0.15))
}

// afterLead adds the worth of leading the first trick, which is more for a
// stronger hand and in a smaller round.
func afterLead(est float64, hand toolkit.Cards, size int) float64 {
	h := float64(size)
	m := handValue(hand, size) / h
	return est + 0.1*min(13/h, 3)*min(m/0.5, 2)
}

// afterBidding adds, for the last bidder, the tricks the others' low bids
// leave over; for any other, the worth of choosing trump when the hand looks
// likely to lead the bidding.
func afterBidding(est float64, earlier []int, size int) float64 {
	h := float64(size)
	sum, highest := 0, 0
	for _, b := range earlier {
		sum += b
		highest = max(highest, b)
	}
	if len(earlier) == engine.Seats-1 {
		r := max(size-sum, 0)
		switch {
		case r > size/2:
			return est + 0.2
		case r > 0:
			return est + 0.1*float64(r)/h
		}
		return est
	}
	if est <= float64(highest)+0.3 {
		return est
	}
	q := est / h
	if q > 0.5 {
		return est + min(0.8, 0.5+0.4*(q-0.5))
	}
	return est + 0.5*q
}

// Reading the history of the game.
const (
	historyMinRounds = 8 // rounds completed before the history is read
	historyRounds    = 8 // the latest rounds read for each opponent
	historyMinKept   = 3 // rounds needed to judge an opponent
)

// afterHistory lowers the estimate when the opponents have lately been
// taking more than a fair share of tricks, and raises it when less. A round
// in which an opponent bid and won nothing is left out.
func afterHistory(est float64, completed []engine.CompletedRound, me engine.Seat, size int) float64 {
	if len(completed) < historyMinRounds {
		return est
	}
	h := float64(size)
	latest := completed[len(completed)-historyRounds:]
	var total float64
	judged := 0
	for seat := range engine.Seats {
		if engine.Seat(seat) == me {
			continue
		}
		var kept []int // tricks won, the latest round first
		for i := len(latest) - 1; i >= 0; i-- {
			r := latest[i]
			if r.Tricks[seat] == 0 && r.Bids[seat] > 0 {
				continue
			}
			kept = append(kept, r.Tricks[seat])
		}
		if len(kept) < historyMinKept {
			continue
		}
		var weighted, weights float64
		for i, tricks := range kept {
			weight := float64(len(kept) - i)
			weighted += float64(tricks) * weight
			weights += weight
		}
		total += -0.6 * (weighted/weights - h/4)
		judged++
	}
	if judged == 0 {
		return est
	}
	return est + clamp(total/float64(judged), -1, 1)
}

// corrected takes off the amount by which the estimate runs high, which is
// more for a small estimate and in a small round.
func corrected(est float64, size int) float64 {
	h := float64(size)
	var c float64
	switch {
	case est < 2:
		c = 0.8
	case est < 3.5:
		c = 0.7
	case est < 5:
		c = 0.5
	default:
		c = 0.3
	}
	return clamp(est-c*(0.5+0.5*min(13/h, 2)), 0, h)
}

// nearestBid returns the allowed bid nearest to est, the lower of two equally
// near.
func nearestBid(options []engine.BidOption, est float64) int {
	best, bestDistance := -1, math.Inf(1)
	for _, o := range options {
		if o.Reason != 0 {
			continue
		}
		if d := math.Abs(float64(o.Tricks) - est); d < bestDistance {
			best, bestDistance = o.Tricks, d
		}
	}
	return best
}
