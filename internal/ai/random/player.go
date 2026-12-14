// Package random is the random AI player.
package random

import (
	"math/rand/v2"

	"github.com/robpatriot/nommie/internal/engine"
)

// Player chooses among the legal moves with equal chance. It ignores
// difficulty: it remembers nothing, so there is nothing to weaken.
type Player struct{}

func (Player) Bid(view engine.BiddingView, rng *rand.Rand) int {
	var allowed []int
	for _, option := range view.Options {
		if option.Reason == 0 {
			allowed = append(allowed, option.Tricks)
		}
	}
	return allowed[rng.IntN(len(allowed))]
}

func (Player) ChooseTrump(view engine.TrumpSelectionView, rng *rand.Rand) engine.Trump {
	return view.Choices[rng.IntN(len(view.Choices))]
}

func (Player) PlayCard(view engine.PlayingView, rng *rand.Rand) engine.Card {
	return view.Playable[rng.IntN(len(view.Playable))]
}
