// Package strategist is Strategist, an AI player that values a hand from a
// table of card values, aims to win exactly the tricks it bid, and plays with
// no randomness: the same view always gets the same move.
//
// Its numbers are judgements, not measurements of this game. They are kept
// as they are so that the player stays the one it is; a change to any of
// them makes a different player, which is measured and versioned as one.
package strategist

import (
	"math/rand/v2"

	"github.com/robpatriot/nommie/internal/engine"
)

// Player is Strategist. Its zero value is ready to use. It ignores the
// generator it is given.
type Player struct{}

func (Player) Bid(view engine.BiddingView, _ *rand.Rand) int {
	return bid(view)
}

func (Player) ChooseTrump(view engine.TrumpSelectionView, _ *rand.Rand) engine.Trump {
	return chooseTrump(view)
}

func (Player) PlayCard(view engine.PlayingView, _ *rand.Rand) engine.Card {
	return play(view)
}
