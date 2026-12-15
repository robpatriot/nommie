package tactician

import (
	"cmp"
	"slices"

	"github.com/robpatriot/nommie/internal/ai/toolkit"
	"github.com/robpatriot/nommie/internal/engine"
)

// follow chooses the card to play to a trick already led.
func follow(view engine.PlayingView, playable []engine.Card, win bool, urgency float64) engine.Card {
	winning := toolkit.Winning(view.Plays, view.Trump)
	beats := func(c engine.Card) bool { return engine.Beats(c, winning, view.Trump) }
	if win {
		return followToWin(view, playable, beats, urgency)
	}
	return followToLose(view, playable, beats)
}

// followToWin plays the cheapest card that takes the trick, a side card
// before a trump. Pressed, and with seats still to play, it plays a higher
// one, a third of the way up its winners, to hold the trick against them.
// With no winner it plays its lowest card.
func followToWin(view engine.PlayingView, playable []engine.Card, beats func(engine.Card) bool, urgency float64) engine.Card {
	var winners []engine.Card
	for _, c := range playable {
		if beats(c) {
			winners = append(winners, c)
		}
	}
	if len(winners) == 0 {
		return lowest(playable, view.Trump)
	}
	slices.SortStableFunc(winners, func(a, b engine.Card) int {
		aTrump, bTrump := toolkit.IsTrump(a, view.Trump), toolkit.IsTrump(b, view.Trump)
		if aTrump != bTrump {
			if aTrump {
				return 1
			}
			return -1
		}
		return cmp.Compare(a.Rank, b.Rank)
	})
	last := len(view.Plays) == engine.Seats-1
	if !last && urgency > 0.8 {
		return winners[len(winners)/3]
	}
	return winners[0]
}

// followToLose plays the highest card that does not take the trick, whatever
// the seats still to play may do. Out of the suit led, it discards a side
// card, from a short suit and low, keeping kings and aces.
func followToLose(view engine.PlayingView, playable []engine.Card, beats func(engine.Card) bool) engine.Card {
	hand := toolkit.Of(view.Hand...)
	if hand.CountIn(view.Plays[0].Suit) > 0 {
		var safe *engine.Card
		for i, c := range playable {
			if !beats(c) && (safe == nil || c.Rank > safe.Rank) {
				safe = &playable[i]
			}
		}
		if safe != nil {
			return *safe
		}
		return lowest(playable, view.Trump)
	}
	var side []engine.Card
	for _, c := range playable {
		if !toolkit.IsTrump(c, view.Trump) {
			side = append(side, c)
		}
	}
	if len(side) == 0 {
		return lowest(playable, view.Trump)
	}
	return best(side, func(c engine.Card) float64 {
		s := -pips(c) * 0.3
		switch hand.CountIn(c.Suit) {
		case 1:
			s += 5
		case 2:
			s += 3
		}
		if c.Rank >= engine.King {
			s -= 8
		}
		return s
	})
}

// lowest returns the lowest-ranked side card, or the lowest trump when every
// card is a trump; the first of equal ranks.
func lowest(cards []engine.Card, trump engine.Trump) engine.Card {
	var low *engine.Card
	for i, c := range cards {
		if !toolkit.IsTrump(c, trump) && (low == nil || c.Rank < low.Rank) {
			low = &cards[i]
		}
	}
	if low != nil {
		return *low
	}
	low = &cards[0]
	for i, c := range cards {
		if c.Rank < low.Rank {
			low = &cards[i]
		}
	}
	return *low
}
