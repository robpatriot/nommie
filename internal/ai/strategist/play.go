package strategist

import (
	"github.com/robpatriot/nommie/internal/ai/toolkit"
	"github.com/robpatriot/nommie/internal/engine"
)

// certainty is how surely a card wins the trick it is played to.
type certainty int

const (
	no certainty = iota
	fragile
	likely
	sure
)

// play wins exactly the tricks still needed: in the last tricks it plays
// the plain line when the need is none or all of them, and otherwise it
// scores each playable card and plays the best, the first of equals.
func play(view engine.PlayingView) engine.Card {
	me, _ := view.Viewer.Seat()
	need := max(view.Bids[me]-view.TricksWon[me], 0)
	left := len(view.Hand)
	playable := toolkit.Of(view.Playable...).List()

	if lastTricks(left, view.HandSize) {
		if c, ok := lastTrickCard(view, playable, need, left); ok {
			return c
		}
	}

	t := toolkit.InPlay(view, me)
	e := expectedTricks(toolkit.Of(view.Hand...), t, view.HandSize, left)
	best := playable[0]
	bestScore := score(view, t, best, need, left, e)
	for _, c := range playable[1:] {
		if s := score(view, t, c, need, left, e); s > bestScore {
			best, bestScore = c, s
		}
	}
	return best
}

// lastTricks reports whether the round is down to its last few tricks, in
// which the plain line is played when it is clear.
func lastTricks(left, handSize int) bool {
	if handSize >= 10 {
		return left <= 4
	}
	return left <= 3
}

// lastTrickCard returns the card for a last trick when the seat needs no
// more tricks or needs every one left, and false otherwise. The cards are
// in the order they are listed.
func lastTrickCard(view engine.PlayingView, playable []engine.Card, need, left int) (engine.Card, bool) {
	following := len(view.Plays) > 0
	wouldWin := func(c engine.Card) bool {
		return engine.Beats(c, toolkit.Winning(view.Plays, view.Trump), view.Trump)
	}
	switch {
	case need == 0:
		if following {
			for _, c := range playable {
				if !wouldWin(c) {
					return c, true
				}
			}
		}
		return playable[0], true
	case need >= left:
		if following {
			for _, c := range playable {
				if wouldWin(c) {
					return c, true
				}
			}
			return playable[0], true
		}
		for i := len(playable) - 1; i >= 0; i-- {
			if toolkit.IsTrump(playable[i], view.Trump) {
				return playable[i], true
			}
		}
		return playable[len(playable)-1], true
	}
	return engine.Card{}, false
}

// winCertainty judges how surely c wins the trick if played now.
func winCertainty(view engine.PlayingView, t toolkit.Table, c engine.Card) certainty {
	if len(view.Plays) == 0 {
		if c.Rank == engine.Ace || (toolkit.IsTrump(c, view.Trump) && c.Rank >= engine.Queen) {
			return likely
		}
		return fragile
	}
	if !engine.Beats(c, toolkit.Winning(view.Plays, view.Trump), view.Trump) {
		return no
	}
	after := seatsAfter(view)
	if after == 0 {
		return sure
	}
	b := 0.25
	if c.Rank >= engine.Ten {
		b = holdsUp[c.Rank]
	}
	if b-0.5*highsOut(t, view.Plays[0].Suit)-0.08*float64(after) >= 0.75 {
		return likely
	}
	return fragile
}

// holdsUp is how well a card of each rank from ten up keeps the lead of a
// trick against the seats still to play; any lower card is 0.25.
var holdsUp = [...]float64{
	engine.Ten: 0.4, engine.Jack: 0.5, engine.Queen: 0.65, engine.King: 0.85, engine.Ace: 1.0,
}

// seatsAfter returns how many seats play to the trick after this one.
func seatsAfter(view engine.PlayingView) int {
	return engine.Seats - 1 - len(view.Plays)
}

// score rates card c for a seat that needs need more tricks, with left
// tricks to play and e tricks expected from its hand.
func score(view engine.PlayingView, t toolkit.Table, c engine.Card, need, left int, e float64) float64 {
	if need == 0 {
		return scoreAvoiding(view, t, c, e)
	}
	return scoreNeeding(view, t, c, need, left, e)
}

// scoreAvoiding rates c for a seat that has its bid and wants no more
// tricks: the surer a card is to win, and the higher it is, the worse.
func scoreAvoiding(view engine.PlayingView, t toolkit.Table, c engine.Card, e float64) float64 {
	s := -avoidPenalty[winCertainty(view, t, c)]
	s -= 2 * accidentRisk(view, c)

	pv := plainValue(c.Rank)
	switch {
	case e > 2:
		s -= pv * 0.8
	case e > 1:
		s -= pv * 0.4
	case e > 0.75:
		s += pv * 0.15
	}
	s -= pv * 0.2
	if toolkit.IsTrump(c, view.Trump) {
		s -= 0.1
	}
	if len(view.Plays) == 0 {
		s -= 0.1 * float64(t.OpponentsVoid(c.Suit))
	}
	return s
}

// avoidPenalty and winReward are what a card's certainty of winning costs a
// seat that wants no more tricks and earns one that needs them.
var (
	avoidPenalty = [...]float64{no: 0, fragile: 2.5, likely: 5, sure: 8}
	winReward    = [...]float64{no: 0, fragile: 1.2, likely: 2.4, sure: 3}
)

// Accidental wins, by rank from ten up, for a card led and for one that
// follows suit; a lower card is risked at leadRiskLow or followRiskLow.
var (
	leadRisk   = [...]float64{engine.Ten: 0.3, engine.Jack: 0.4, engine.Queen: 0.55, engine.King: 0.75, engine.Ace: 0.9}
	followRisk = [...]float64{engine.Ten: 0.25, engine.Jack: 0.35, engine.Queen: 0.5, engine.King: 0.7, engine.Ace: 0.85}
)

const (
	leadRiskLow   = 0.15
	followRiskLow = 0.1
)

// accidentRisk is how likely c is to win a trick the seat does not want.
func accidentRisk(view engine.PlayingView, c engine.Card) float64 {
	switch {
	case toolkit.IsTrump(c, view.Trump):
		return 0.8
	case len(view.Plays) == 0:
		if c.Rank < engine.Ten {
			return leadRiskLow
		}
		return leadRisk[c.Rank]
	case c.Suit != view.Plays[0].Suit:
		return 0.05
	case c.Rank < engine.Ten:
		return followRiskLow
	}
	return followRisk[c.Rank]
}

// scoreNeeding rates c for a seat that still needs tricks: the surer a card
// is to win the better, the more so as the need presses, with high cards and
// trumps favoured when the hand falls short of the need.
func scoreNeeding(view engine.PlayingView, t toolkit.Table, c engine.Card, need, left int, e float64) float64 {
	cert := winCertainty(view, t, c)
	reward := winReward[cert]
	pressure := 2.0
	if need < left {
		pressure = clamp(1.5*float64(need)/float64(left), -0.2, 1.5)
	}
	tempo := 1.0
	if cert == fragile && seatsAfter(view) > 0 {
		tempo = 0.6
	}
	s := reward*tempo + 0.35*pressure*reward

	pv := plainValue(c.Rank)
	trump := toolkit.IsTrump(c, view.Trump)
	gap := float64(need) - e
	switch {
	case gap > 1.5:
		s += pv
		if trump {
			s += 1.5
		}
	case gap > 0.5:
		s += pv * 0.5
		if trump {
			s += 0.75
		}
	case gap > 0.25:
		s += pv * 0.25
		if trump {
			s += 0.45
		}
	}
	if need <= 2 && e >= float64(need) {
		s -= pv * 0.2
		if trump {
			s -= 0.1
		}
	}
	if len(view.Plays) == 0 {
		penalty := 0.35
		if need > 2 {
			penalty = 0.15
		}
		s -= penalty * float64(t.OpponentsVoid(c.Suit))
	}
	return s
}
