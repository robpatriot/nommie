package tactician

import (
	"github.com/robpatriot/nommie/internal/ai/toolkit"
	"github.com/robpatriot/nommie/internal/engine"
)

// lead chooses the card to lead a trick. On the first trick of a round
// nothing has been seen, so it judges from its own hand alone.
func lead(view engine.PlayingView, me engine.Seat, playable []engine.Card, win bool, urgency float64) engine.Card {
	hand := toolkit.Of(view.Hand...)
	first := len(view.Tricks) == 0
	var t toolkit.Table
	if !first {
		t = toolkit.InPlay(view, me)
	}
	switch {
	case !win:
		return leadToLose(view, t, hand, playable, first)
	case first:
		patient := float64(view.Bids[me])/float64(view.HandSize) <= 0.4
		return firstLeadToWin(view.Trump, hand, playable, patient, urgency)
	}
	return laterLeadToWin(view, t, hand, playable, urgency)
}

// outOf is the chance that an opponent holds none of the suit, from the
// seats that have shown out of it and otherwise from how few of its cards
// are left unseen. With more than one seat shown out it passes 1.
func outOf(t toolkit.Table, suit engine.Suit, handSize int) float64 {
	if k := t.OpponentsVoid(suit); k > 0 {
		return float64(k) * 0.9
	}
	r := t.UnseenIn(suit)
	switch {
	case r == 0:
		return 0.9
	case r >= 3*handSize:
		return 0
	case r <= 3:
		return 0.5 + float64(3-r)*0.15
	}
	return (1 - float64(r)/float64(3*handSize)) * 0.4
}

// firstVoidRisk is the chance on the first trick that an opponent holds none
// of a suit, judged from how many of its cards the seat does not hold.
func firstVoidRisk(notHeld int) float64 {
	switch {
	case notHeld >= 9:
		return 0.05
	case notHeld >= 6:
		return 0.15
	case notHeld >= 3:
		return 0.35
	}
	return 0.6
}

// firstLeadToWin leads the first trick of a round for a seat that wants it:
// a probe from a long suit, or a high card where the hand can back it. A
// patient seat, one that bid a small share of the tricks, keeps its lone
// high cards and its trumps for later.
func firstLeadToWin(trump engine.Trump, hand toolkit.Cards, playable []engine.Card, patient bool, urgency float64) engine.Card {
	return best(playable, func(c engine.Card) float64 {
		n := hand.CountIn(c.Suit)
		var s float64
		if toolkit.IsTrump(c, trump) {
			switch {
			case n >= 5 && c.Rank >= engine.Queen:
				s = 3
			case c.Rank == engine.Ace && n >= 4:
				s = 4
			case patient:
				s = -4
			default:
				s = -1
			}
		} else {
			v := firstVoidRisk(toolkit.SuitSize - n)
			switch {
			case c.Rank == engine.Ace:
				switch {
				case patient:
					s = -2
				case v < 0.2:
					s = 4
				default:
					s = 1
				}
			case c.Rank == engine.King:
				switch {
				case hand&toolkit.Of(engine.Card{Suit: c.Suit, Rank: engine.Ace}) != 0:
					s = 3
				case patient:
					s = -1
				default:
					s = 1
				}
			case c.Rank >= engine.Jack:
				if n >= 3 {
					s = 2
				} else {
					s = 0.5
				}
			case n >= 4:
				s = 4
				if c.Rank <= engine.Five {
					s += 1.5
				}
			case n == 3:
				s = 2
			default:
				s = 1
			}
			if c.Rank >= engine.Jack {
				s -= v * 3
			} else {
				s -= v
			}
		}
		if urgency > 0.85 {
			s += pips(c) * 0.25
		}
		return s
	})
}

// laterLeadToWin leads a later trick for a seat that wants it. Pressed, it
// cashes a side ace that is unlikely to be trumped, or draws trumps with the
// ace and length. Otherwise it leads the card least likely to be beaten.
func laterLeadToWin(view engine.PlayingView, t toolkit.Table, hand toolkit.Cards, playable []engine.Card, urgency float64) engine.Card {
	trumpSuit, hasTrump := view.Trump.Suit()
	if urgency > 0.7 {
		for _, c := range playable {
			if c.Rank == engine.Ace && !toolkit.IsTrump(c, view.Trump) && outOf(t, c.Suit, view.HandSize) < 0.3 {
				return c
			}
		}
		if hasTrump && hand.CountIn(trumpSuit) >= 4 {
			ace := engine.Card{Suit: trumpSuit, Rank: engine.Ace}
			for _, c := range playable {
				if c == ace {
					return c
				}
			}
		}
	}
	return best(playable, func(c engine.Card) float64 {
		n := hand.CountIn(c.Suit)
		s := 12 - float64(t.UnseenAbove(c))*2
		if toolkit.IsTrump(c, view.Trump) {
			switch {
			case n >= 4:
				s += 3
			case urgency < 0.6:
				s -= 2
			}
		} else {
			s -= outOf(t, c.Suit, view.HandSize) * 6
		}
		if n >= 4 && c.Rank >= engine.King {
			s += 1.5
		}
		return s
	})
}

// leadToLose leads a trick for a seat that wants no more: a low card, from a
// short suit to make a void or a low one from a long suit, never a trump,
// and not into a suit the opponents are likely out of.
func leadToLose(view engine.PlayingView, t toolkit.Table, hand toolkit.Cards, playable []engine.Card, first bool) engine.Card {
	return best(playable, func(c engine.Card) float64 {
		n := hand.CountIn(c.Suit)
		s := -pips(c)
		switch n {
		case 1:
			s += 4
		case 2:
			s += 2
		}
		if n >= 3 && c.Rank <= engine.Five {
			s += 2.5
		}
		switch {
		case toolkit.IsTrump(c, view.Trump):
			s -= 15
		case first:
			if toolkit.SuitSize-n >= 9 {
				s++
			}
		case outOf(t, c.Suit, view.HandSize) > 0.5:
			s -= 2
		}
		return s
	})
}
