package tactician

import (
	"github.com/robpatriot/nommie/internal/ai/toolkit"
	"github.com/robpatriot/nommie/internal/engine"
)

// trumpPower is what each rank from the ten up adds to a suit's claim to be
// trump; a lower rank adds lowTrumpPower.
var trumpPower = [...]float64{
	engine.Ten: 0.5, engine.Jack: 1, engine.Queen: 1.5, engine.King: 2.5, engine.Ace: 3,
}

const lowTrumpPower = 0.1

// noTrumpsBelow is the score of the best suit under which a hand with a jack
// or better in every suit chooses no trumps.
const noTrumpsBelow = 8

// chooseTrump takes the suit with the most length and high cards, the last
// of equals, unless no suit stands out and every suit is stopped by a jack or
// better.
func chooseTrump(view engine.TrumpSelectionView) engine.Trump {
	hand := toolkit.Of(view.Hand...)
	chosen, top := engine.TrumpClubs, -1.0
	stopped := true
	for trump := engine.TrumpClubs; trump <= engine.TrumpSpades; trump++ {
		suit, _ := trump.Suit()
		if s := suitScore(hand, suit); s >= top {
			chosen, top = trump, s
		}
		if hand&toolkit.HigherCards(engine.Card{Suit: suit, Rank: engine.Ten}) == 0 {
			stopped = false
		}
	}
	if top < noTrumpsBelow && stopped {
		return engine.NoTrumps
	}
	return chosen
}

// suitScore is a suit's claim to be trump: 2 for each card held, and more
// for its high cards.
func suitScore(hand toolkit.Cards, suit engine.Suit) float64 {
	var count, power float64
	for _, c := range (hand & toolkit.SuitCards(suit)).List() {
		count++
		if c.Rank >= engine.Ten {
			power += trumpPower[c.Rank]
		} else {
			power += lowTrumpPower
		}
	}
	return count*2 + power
}
