package strategist

import (
	"github.com/robpatriot/nommie/internal/ai/toolkit"
	"github.com/robpatriot/nommie/internal/engine"
)

// chooseTrump takes the choice under which the hand expects the most tricks.
// Choices within a small margin of the best count as equal, and the round
// and seat rotate among them.
func chooseTrump(view engine.TrumpSelectionView) engine.Trump {
	me, _ := view.Viewer.Seat()
	hand := toolkit.Of(view.Hand...)
	best := -1.0
	var equal []engine.Trump
	for _, trump := range view.Choices {
		t := toolkit.AtDeal(me, hand, view.HandSize, trump)
		e := expectedTricks(hand, t, view.HandSize, view.HandSize)
		switch {
		case e > best:
			best = e
			equal = []engine.Trump{trump}
		case best-e < trumpMargin:
			equal = append(equal, trump)
		}
	}
	return equal[(view.Number+int(me))%len(equal)]
}

// trumpMargin is how far below the best a choice of trump may fall and still
// count as equal to it.
const trumpMargin = 0.001
