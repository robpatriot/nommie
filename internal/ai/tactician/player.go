// Package tactician is Tactician, an AI player that bids boldly when its
// hand could top the bidding and modestly when not, and in play either tries
// to win each trick or tries to lose it, waiting while it needs few of the
// tricks left.
//
// Its numbers are judgements, not measurements of this game. They are kept
// as they are so that the player stays the one it is; a change to any of
// them makes a different player, which is measured and versioned as one.
package tactician

import (
	"math/rand/v2"

	"github.com/robpatriot/nommie/internal/ai/toolkit"
	"github.com/robpatriot/nommie/internal/engine"
)

// Player is Tactician. Its zero value is ready to use. It draws from the
// generator only to choose between two bids equally near its target.
type Player struct{}

func (Player) Bid(view engine.BiddingView, rng *rand.Rand) int {
	return bid(view, rng)
}

func (Player) ChooseTrump(view engine.TrumpSelectionView, _ *rand.Rand) engine.Trump {
	return chooseTrump(view)
}

func (Player) PlayCard(view engine.PlayingView, _ *rand.Rand) engine.Card {
	me, _ := view.Viewer.Seat()
	playable := toolkit.Of(view.Playable...).List()
	need := max(view.Bids[me]-view.TricksWon[me], 0)
	win, urgency := wantsToWin(need, len(view.Hand))
	if len(view.Plays) == 0 {
		return lead(view, me, playable, win, urgency)
	}
	return follow(view, playable, win, urgency)
}

// wantsToWin reports whether the seat tries to win the trick, needing need
// more tricks with left still to play, and when it does, how pressing the
// need is, up to 1 when it needs every trick left. A seat that needs few of
// the tricks left waits for a later chance.
func wantsToWin(need, left int) (bool, float64) {
	switch {
	case need == 0:
		return false, 0
	case need >= left:
		return true, 1
	case need == left-1:
		return true, 0.9
	}
	if r := float64(need) / float64(left); r > 0.3 {
		return true, r
	}
	return false, 0
}

// pips is a card's rank counted from the two, which is 0.
func pips(c engine.Card) float64 {
	return float64(c.Rank - engine.Two)
}

// best returns the first of the cards with the highest score. There must be
// at least one card.
func best(cards []engine.Card, score func(engine.Card) float64) engine.Card {
	chosen, top := cards[0], score(cards[0])
	for _, c := range cards[1:] {
		if s := score(c); s > top {
			chosen, top = c, s
		}
	}
	return chosen
}
