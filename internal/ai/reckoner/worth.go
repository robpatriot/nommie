package reckoner

import (
	"cmp"
	"math"
	"slices"

	"github.com/robpatriot/nommie/internal/ai/toolkit"
	"github.com/robpatriot/nommie/internal/engine"
)

// worth returns, for each card of hand in the order hand.List gives them,
// the chance that it wins a trick before the round ends. It is the one
// valuation of a hand: bidding, the choice of trump and card play all ask it.
//
// leading says that the seat leads the next trick, so that one side-suit
// card of its choosing is sure to be played to a trick of its own suit.
func (t table) worth(hand toolkit.Cards, set Settings, leading bool) []float64 {
	list := hand.List()
	worth := make([]float64, len(list))
	trumpSuit, hasTrump := t.Trump.Suit()

	// A side-suit card wins only a trick led in its suit, and the fewer
	// tricks are left, the less likely one is.
	led := 1 - math.Pow(1-set.SuitLedChance, float64(len(list)))

	var trumps []int // places in list of the trumps held, lowest first
	var ruffs []float64
	bestSide := -1
	for suit := engine.Clubs; suit <= engine.Spades; suit++ {
		first := slices.IndexFunc(list, func(c engine.Card) bool { return c.Suit == suit })
		length := (hand & toolkit.SuitCards(suit)).Count()
		isTrump := hasTrump && suit == trumpSuit
		// A hand holding length cards of a side suit may trump each round of
		// it after the length-th, if the suit is led that often; it cannot be
		// led more often than there are cards of it left to play.
		if hasTrump && !isTrump && t.UnseenIn(suit) > 0 {
			for round := length + 1; round <= len(list) && round <= length+t.UnseenIn(suit); round++ {
				ruffs = append(ruffs, set.RuffVoid*atLeast(len(list), round, set.SuitLedChance))
			}
		}
		if length == 0 {
			continue
		}

		pool, opponents := t.pool(suit), t.opponentCards(suit)
		// A side-suit card is safe from being trumped on the round it would
		// win only if no opponent is short of the suit by then.
		side := hasTrump && !isTrump
		safe := func(round int) float64 {
			if !side {
				return 1
			}
			return t.unruffed(suit, round)
		}
		above := 0.0 // the worth of the card held just above this one, before trumping
		for i := first + length - 1; i >= first; i-- {
			higher := t.UnseenAbove(list[i])
			// The card wins at once if no opponent holds a higher one. It
			// may also win later, if each higher card an opponent holds is
			// drawn by a lower card played first.
			discount := set.LaterRoundDiscount
			if isTrump {
				discount = set.TrumpLaterDiscount
			}
			byRank, rankWorth := 0.0, 0.0
			for wait := 0; wait <= min(i-first, higher); wait++ {
				term := holds(wait, pool, higher, opponents) * math.Pow(discount, float64(wait))
				byRank += term
				rankWorth += term * safe(wait+1)
			}
			// Or it wins by length: once the cards held above it have been
			// played, no opponent has any of the suit left.
			byLength, lengthWorth := 0.0, 0.0
			if rounds := first + length - 1 - i; rounds > 0 {
				byLength = above * t.allShorterThan(suit, rounds)
				if side {
					byLength *= set.SideLength
				}
				lengthWorth = byLength * safe(rounds+1)
			}
			above = max(byRank, byLength)
			worth[i] = max(rankWorth, lengthWorth)
			if isTrump {
				continue
			}
			if bestSide < 0 || worth[i] > worth[bestSide] {
				bestSide = i
			}
		}
		if isTrump {
			for i := first; i < first+length; i++ {
				trumps = append(trumps, i)
			}
		}
	}

	for i, c := range list {
		if hasTrump && c.Suit == trumpSuit {
			continue
		}
		if !leading || i != bestSide {
			worth[i] *= led
		}
	}

	// Each round of a side suit the hand can trump is a chance for a trump
	// to win. The lowest trumps take the largest chances: they have least
	// worth otherwise.
	slices.SortFunc(ruffs, func(a, b float64) int { return cmp.Compare(b, a) })
	for i, ruff := range ruffs {
		if i >= len(trumps) {
			break
		}
		worth[trumps[i]] = max(worth[trumps[i]], ruff)
	}
	return worth
}

// scaled returns the chances multiplied by factor, none above 1. A certain
// winner stays certain: nothing the other seats bid or choose can beat it.
func scaled(chances []float64, factor float64) []float64 {
	out := make([]float64, len(chances))
	for i, chance := range chances {
		if chance >= 1 {
			out[i] = 1
			continue
		}
		out[i] = min(chance*factor, 1)
	}
	return out
}

// roundScore returns the score to expect from the tricks still to come, when
// counts holds the chance of each number of them and exactly need of them
// make the bid. A negative need, or one beyond what is left, earns no bonus.
func roundScore(counts []float64, need int) float64 {
	score := 0.0
	for tricks, chance := range counts {
		score += chance * float64(tricks)
	}
	if need >= 0 && need < len(counts) {
		score += engine.ExactBidBonus * counts[need]
	}
	return score
}
