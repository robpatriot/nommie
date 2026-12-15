package tactician

import (
	"math"
	"math/rand/v2"

	"github.com/robpatriot/nommie/internal/ai/toolkit"
	"github.com/robpatriot/nommie/internal/engine"
)

// honours is how much each rank from the ten up adds to a hand's value; a
// lower rank adds nothing.
var honours = [...]float64{
	engine.Ten: 0.08, engine.Jack: 0.15, engine.Queen: 0.30, engine.King: 0.55, engine.Ace: 0.95,
}

// declarerWeight is how far the bid leans to the value of the hand as the
// seat that chooses trump, by how many bids were made before it.
var declarerWeight = [engine.Seats]float64{0.45, 0.35, 0.30, 0.25}

// bid bids the allowed number nearest to the tricks the hand is worth: as the
// seat that chooses trump when the hand could top the bidding, and otherwise
// a blend of that and its worth under another seat's trump.
func bid(view engine.BiddingView, rng *rand.Rand) int {
	hand := toolkit.Of(view.Hand...)
	chooser := 0.0
	for trump := engine.TrumpClubs; trump <= engine.TrumpSpades; trump++ {
		chooser = max(chooser, handValue(hand, view.HandSize, trump))
	}
	other := handValue(hand, view.HandSize, engine.NoTrumps) * 0.75

	high := 0
	for _, b := range view.Bids {
		high = max(high, b.Tricks)
	}
	var est float64
	if int(math.Round(chooser)) > high && chooser >= 2 {
		est = chooser + 0.8
	} else {
		w := declarerWeight[len(view.Bids)]
		est = chooser*w + other*(1-w)
	}
	return nearestBid(view.Options, int(math.Round(est)), rng)
}

// handValue is the tricks a hand of handSize cards is worth under trump,
// from its high cards, its long suits and, with a trump suit, its trumps and
// the suits it is short in.
func handValue(hand toolkit.Cards, handSize int, trump engine.Trump) float64 {
	trumpSuit, hasTrump := trump.Suit()
	var value float64
	for suit := engine.Clubs; suit <= engine.Spades; suit++ {
		held := (hand & toolkit.SuitCards(suit)).List()
		if len(held) == 0 {
			continue
		}
		var v float64
		for _, c := range held {
			v += honours[c.Rank]
		}
		isTrump := hasTrump && suit == trumpSuit
		if n := float64(len(held)); n >= 4 {
			if isTrump {
				v += (n - 3) * 0.5
			} else {
				v += (n - 3) * 0.25
			}
		}
		if isTrump {
			v += float64(len(held)) * 0.15
		}
		value += v
	}
	if hasTrump && hand.CountIn(trumpSuit) >= 2 {
		voids, singletons := 0, 0
		for suit := engine.Clubs; suit <= engine.Spades; suit++ {
			switch hand.CountIn(suit) {
			case 0:
				voids++
			case 1:
				singletons++
			}
		}
		value += float64(voids) * 0.5
		value += float64(singletons) * 0.25
	}
	switch {
	case handSize <= 5:
		return value * 0.85
	case handSize <= 9:
		return value * 0.95
	}
	return value * 1.05
}

// nearestBid returns the allowed bid nearest to target. Of two equally near
// it draws one from rng, which it uses for nothing else.
func nearestBid(options []engine.BidOption, target int, rng *rand.Rand) int {
	var nearest []int
	distance := math.MaxInt
	for _, o := range options {
		if o.Reason != 0 {
			continue
		}
		d := o.Tricks - target
		if d < 0 {
			d = -d
		}
		switch {
		case d < distance:
			nearest, distance = []int{o.Tricks}, d
		case d == distance:
			nearest = append(nearest, o.Tricks)
		}
	}
	if len(nearest) > 1 {
		return nearest[rng.IntN(len(nearest))]
	}
	return nearest[0]
}
