// Package reckoner is Reckoner, the strong AI player. It values each card of
// a hand by the chance that it wins a trick, from the facts the seat knows
// for certain and the chance that each unseen card is in a hand that can use
// it, and makes every decision for the best score to expect. In card play it
// also samples: it deals the unseen cards at random many times and plays each
// deal out, to judge its choices by their results.
package reckoner

import (
	"errors"
	"math/rand/v2"

	"github.com/robpatriot/nommie/internal/ai/toolkit"
	"github.com/robpatriot/nommie/internal/engine"
)

// Player plays by reasoning from what it knows for certain: the cards
// gone, the seats that have shown out of a suit, and the chance that an
// unseen card is in a hand that can use it. It bids, chooses trump and plays
// for the best score to expect, the bonus included. Its valuation looks no
// further ahead than the worth of the cards it would keep; when it samples,
// it plays the round out on deals of the unseen cards to see further.
type Player struct {
	set  Settings
	look *lookup
}

// New returns a Reckoner with the given settings.
func New(set Settings) Player {
	return Player{set: set, look: newLookup(set)}
}

// option is one choice open to the player and the score it expects from the
// rest of the round if it makes it. Each decision is the best of its
// options; they are worked out apart from the choosing so that the reasoning
// behind a move can be examined.
type option[T any] struct {
	choice T
	score  float64
}

// choiceMargin is how far below the best score an option may fall and still
// count as equal to it.
const choiceMargin = 1e-9

// best returns the option with the highest score. Equal options are chosen
// between at random, so that the player is not predictable where it has no
// preference.
func best[T any](options []option[T], rng *rand.Rand) T {
	top := options[0].score
	for _, o := range options[1:] {
		top = max(top, o.score)
	}
	var equal []T
	for _, o := range options {
		if o.score >= top-choiceMargin {
			equal = append(equal, o.choice)
		}
	}
	return equal[rng.IntN(len(equal))]
}

func (p Player) Bid(view engine.BiddingView, rng *rand.Rand) int {
	return best(p.bids(view), rng)
}

func (p Player) ChooseTrump(view engine.TrumpSelectionView, rng *rand.Rand) engine.Trump {
	return best(p.trumps(view), rng)
}

func (p Player) PlayCard(view engine.PlayingView, rng *rand.Rand) engine.Card {
	if p.set.SampleDeals <= 0 || len(view.Playable) == 1 {
		return best(p.plays(view), rng)
	}
	return p.sampledPlay(view, rng)
}

// everyTrump is the choices of trump in the order the valuations below are
// kept.
var everyTrump = [...]engine.Trump{
	engine.TrumpClubs, engine.TrumpDiamonds, engine.TrumpHearts, engine.TrumpSpades, engine.NoTrumps,
}

// bids returns every bid the seat may make with the score it expects from
// each.
//
// A bid is judged twice: as the bid that wins the choice of trump, with the
// trump that suits it best, and as a bid made under a trump someone else
// chooses. The two are never merged into one estimate of tricks. They are
// chosen between by whether the bid would lead the bidding so far: an equal
// or higher bid made earlier keeps the choice of trump.
func (p Player) bids(view engine.BiddingView) []option[int] {
	me, _ := view.Viewer.Seat()
	hand := toolkit.Of(view.Hand...)
	leading := view.Dealer.Next() == me

	earlier := make([]int, len(view.Bids))
	for i, bid := range view.Bids {
		earlier[i] = bid.Tricks
	}
	scale := p.bidScale(earlier, view.HandSize)

	// Another chooser picks a suit it is long in, which is more likely one
	// this hand is short in.
	var choosing, following [len(everyTrump)][]float64
	var weight [len(everyTrump)]float64
	for i, trump := range everyTrump {
		worth := table{toolkit.AtDeal(me, hand, view.HandSize, trump)}.worth(hand, p.set, p.look, leading)
		choosing[i] = trickCounts(scaled(worth, scale))
		following[i] = trickCounts(scaled(worth, scale*p.set.FollowDiscount))
		if suit, isSuit := trump.Suit(); isSuit {
			missing := toolkit.SuitSize - (hand & toolkit.SuitCards(suit)).Count()
			weight[i] = (1 - p.set.NoTrumpsChance) * float64(missing) /
				float64(toolkit.Suits*toolkit.SuitSize-len(view.Hand))
		} else {
			weight[i] = p.set.NoTrumpsChance
		}
	}

	var options []option[int]
	for _, o := range view.Options {
		if o.Reason != 0 {
			continue
		}
		choose, follow := 0.0, 0.0
		for i := range everyTrump {
			choose = max(choose, roundScore(choosing[i], o.Tricks))
			follow += weight[i] * roundScore(following[i], o.Tricks)
		}
		score := choose
		for _, e := range earlier {
			if e >= o.Tricks {
				score = follow
				break
			}
		}
		options = append(options, option[int]{o.Tricks, score})
	}
	return options
}

// bidScale returns the factor by which the bids of others change what a
// hand is worth. Bids above a quarter of the hand each leave less for
// everyone else; bids below it leave more.
func (p Player) bidScale(others []int, handSize int) float64 {
	if len(others) == 0 {
		return 1
	}
	claimed := 0
	for _, bid := range others {
		claimed += bid
	}
	share := float64(len(others)) * float64(handSize) / engine.Seats
	scale := 1 - p.set.BidPressure*(float64(claimed)-share)/float64(handSize)
	return min(max(scale, p.set.MinBidScale), p.set.MaxBidScale)
}

// trumps returns every trump the seat may choose with the score it expects
// from each, given the bid it has made.
func (p Player) trumps(view engine.TrumpSelectionView) []option[engine.Trump] {
	me, _ := view.Viewer.Seat()
	hand := toolkit.Of(view.Hand...)
	leading := view.Dealer.Next() == me

	var others []int
	for seat, bid := range view.Bids {
		if engine.Seat(seat) != me {
			others = append(others, bid)
		}
	}
	scale := p.bidScale(others, view.HandSize)

	var options []option[engine.Trump]
	for _, trump := range view.Choices {
		worth := table{toolkit.AtDeal(me, hand, view.HandSize, trump)}.worth(hand, p.set, p.look, leading)
		score := roundScore(trickCounts(scaled(worth, scale)), view.Bids[me])
		options = append(options, option[engine.Trump]{trump, score})
	}
	return options
}

// CardWorth is a card and the chance its holder gives it of winning a trick.
type CardWorth struct {
	Card   engine.Card
	Chance float64
}

// DealWorth returns, for each card of the viewer's hand in the order of
// view.Hand, the chance the player gives it at the deal of winning a trick
// under the round's trump. chose says that the viewer chose the trump; when
// it did not, the chances are discounted as the bidding discounts a hand
// played under another seat's trump, except that a certain winner keeps its
// chance of 1. The scaling by the bids of others is left out, since it
// depends on the order of bidding rather than the card.
//
// The view must be of a seat before any card of the round is played: the
// valuation at the deal assumes a full hand and a known first leader.
func (p Player) DealWorth(view engine.PlayingView, chose bool) ([]CardWorth, error) {
	me, seated := view.Viewer.Seat()
	if !seated {
		return nil, errors.New("the viewer holds no seat")
	}
	if len(view.Tricks) > 0 || len(view.Plays) > 0 {
		return nil, errors.New("a card of the round has been played")
	}
	hand := toolkit.Of(view.Hand...)
	worth := table{toolkit.AtDeal(me, hand, view.HandSize, view.Trump)}.worth(hand, p.set, p.look, view.Dealer.Next() == me)
	if !chose {
		worth = scaled(worth, p.set.FollowDiscount)
	}
	byCard := make(map[engine.Card]float64, len(worth))
	for i, c := range hand.List() {
		byCard[c] = worth[i]
	}
	out := make([]CardWorth, len(view.Hand))
	for i, c := range view.Hand {
		out[i] = CardWorth{Card: c, Chance: byCard[c]}
	}
	return out, nil
}

// aim is what the player is trying to do with the tricks that are left.
type aim uint8

const (
	// aimBid is to win exactly the tricks the bid still needs.
	aimBid aim = iota + 1
	// aimMost is to win as many tricks as possible.
	aimMost
)

// plays returns every card the seat may play with the score it expects from
// each: the chance that the card wins this trick, joined to the worth of the
// cards it would leave in the hand.
func (p Player) plays(view engine.PlayingView) []option[engine.Card] {
	me, _ := view.Viewer.Seat()
	t := table{toolkit.InPlay(view, me)}
	hand := toolkit.Of(view.Hand...)
	need := view.Bids[me] - view.TricksWon[me]

	options := make([]option[engine.Card], 0, len(view.Playable))
	for _, c := range view.Playable {
		options = append(options, option[engine.Card]{c, p.playScore(t, hand, view.Plays, need, c)})
	}
	return options
}

// playScore returns the score a seat expects from playing card c of its hand
// to the trick whose plays so far are given, when it needs need more tricks
// for its bid. t is what the seat knows. It is the one scoring of a card in
// play, for the real seat and for every seat of a deal played out.
func (p Player) playScore(t table, hand toolkit.Cards, plays []engine.Card, need int, c engine.Card) float64 {
	wins := p.winsTrick(t, plays, c)
	rest := t.worth(hand&^toolkit.Of(c), p.set, p.look, false)
	counts := trickCounts(append(rest, wins))
	if p.aim(need, hand.Count()) == aimMost {
		return roundScore(counts, -1)
	}
	return roundScore(counts, need)
}

// aim decides what a seat that still needs need tricks, with left cards in
// hand, plays for. While its bid can still be made it plays for the bid.
// Once the count of tricks proves the bid lost, each trick is still worth a
// point, so it takes every trick it can.
func (Player) aim(need, left int) aim {
	if need < 0 || need > left {
		return aimMost
	}
	return aimBid
}

// winsTrick returns the chance that card c, played now, wins the trick whose
// plays so far are given.
func (p Player) winsTrick(t table, plays []engine.Card, c engine.Card) float64 {
	led := c.Suit
	if len(plays) > 0 {
		led = plays[0].Suit
		if !engine.Beats(c, toolkit.Winning(plays, t.Trump), t.Trump) {
			return 0
		}
	}
	// Every seat still to play is assumed to take the trick if it can.
	chance := 1.0
	seat := t.Me
	for range engine.Seats - 1 - len(plays) {
		seat = seat.Next()
		chance *= 1 - t.canBeat(seat, c, led)
	}
	return chance
}
