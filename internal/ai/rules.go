package ai

import (
	"math/rand/v2"

	"github.com/robpatriot/nommie/internal/engine"
)

// RulePlayer plays by reasoning from what it knows for certain: the cards
// gone, the seats that have shown out of a suit, and the chance that an
// unseen card is in a hand that can use it. It bids, chooses trump and plays
// for the best score to expect, the bonus included, and looks no further
// ahead than the worth of the cards it would keep.
type RulePlayer struct {
	set Settings
}

// NewRulePlayer returns a rule player with the given settings.
func NewRulePlayer(set Settings) RulePlayer {
	return RulePlayer{set: set}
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

func (p RulePlayer) Bid(view engine.BiddingView, rng *rand.Rand) int {
	return best(p.bids(view), rng)
}

func (p RulePlayer) ChooseTrump(view engine.TrumpSelectionView, rng *rand.Rand) engine.Trump {
	return best(p.trumps(view), rng)
}

func (p RulePlayer) PlayCard(view engine.PlayingView, rng *rand.Rand) engine.Card {
	return best(p.plays(view), rng)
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
// weighed by the chance that the bid ends up the highest.
func (p RulePlayer) bids(view engine.BiddingView) []option[int] {
	me, _ := view.Viewer.Seat()
	hand := cardsOf(view.Hand)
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
		worth := tableAtDeal(me, hand, view.HandSize, trump).worth(hand, p.set, leading)
		choosing[i] = trickCounts(scaled(worth, scale))
		following[i] = trickCounts(scaled(worth, scale*p.set.FollowDiscount))
		if suit, isSuit := trump.Suit(); isSuit {
			missing := suitSize - (hand & suitCards(suit)).count()
			weight[i] = (1 - p.set.NoTrumpsChance) * float64(missing) /
				float64(suits*suitSize-len(view.Hand))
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
		keeps := p.keepsChoice(o.Tricks, earlier, view.HandSize)
		options = append(options, option[int]{o.Tricks, keeps*choose + (1-keeps)*follow})
	}
	return options
}

// bidScale returns the factor by which the bids of others change what a
// hand is worth. Bids above a quarter of the hand each leave less for
// everyone else; bids below it leave more.
func (p RulePlayer) bidScale(others []int, handSize int) float64 {
	if !p.set.ReadBids || len(others) == 0 {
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

// keepsChoice returns the chance that a bid ends up as the highest, so that
// its bidder chooses trump. An equal bid made earlier already has the
// choice. A later bidder is the more likely to go higher the more tricks
// the bids so far leave unclaimed.
func (p RulePlayer) keepsChoice(bid int, earlier []int, handSize int) float64 {
	claimed := bid
	for _, e := range earlier {
		if e >= bid {
			return 0
		}
		claimed += e
	}
	later := engine.Seats - 1 - len(earlier)
	if later == 0 || !p.set.OverbidChance || bid >= handSize {
		return 1
	}
	quarter := float64(handSize) / engine.Seats
	expected := max(
		p.set.Alignment*float64(handSize-claimed)/float64(later),
		p.set.LaterBidFloor*quarter,
	)
	keeps := 1.0
	for range later {
		keeps *= poissonAtMost(bid, expected)
	}
	return keeps
}

// trumps returns every trump the seat may choose with the score it expects
// from each, given the bid it has made.
func (p RulePlayer) trumps(view engine.TrumpSelectionView) []option[engine.Trump] {
	me, _ := view.Viewer.Seat()
	hand := cardsOf(view.Hand)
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
		worth := tableAtDeal(me, hand, view.HandSize, trump).worth(hand, p.set, leading)
		score := roundScore(trickCounts(scaled(worth, scale)), view.Bids[me])
		options = append(options, option[engine.Trump]{trump, score})
	}
	return options
}

// aim is what the player is trying to do with the tricks that are left.
type aim uint8

const (
	// aimBid is to win exactly the tricks the bid still needs.
	aimBid aim = iota + 1
	// aimMost is to win as many tricks as possible.
	aimMost
	// aimFewest is to win as few as possible.
	aimFewest
)

// plays returns every card the seat may play with the score it expects from
// each: the chance that the card wins this trick, joined to the worth of the
// cards it would leave in the hand.
func (p RulePlayer) plays(view engine.PlayingView) []option[engine.Card] {
	me, _ := view.Viewer.Seat()
	t := tableInPlay(view, me)
	hand := cardsOf(view.Hand)
	need := view.Bids[me] - view.TricksWon[me]
	goal := p.aim(view, t, hand, need)

	var options []option[engine.Card]
	for _, c := range view.Playable {
		wins := p.winsTrick(view, t, c)
		rest := t.worth(hand&^cardBit(c), p.set, false)
		counts := trickCounts(append(rest, wins))

		var score float64
		switch goal {
		case aimBid:
			score = roundScore(counts, need)
		case aimMost:
			score = roundScore(counts, -1)
		case aimFewest:
			score = -roundScore(counts, -1)
		}
		options = append(options, option[engine.Card]{c, score})
	}
	return options
}

// aim decides what the seat plays for. While its bid can still be made it
// plays for the bid. Once the bid is lost, each trick is still worth a
// point, so it takes what it can, unless it is set to spoil: then it plays
// so that the fewest opponents make their bids, whoever they are.
func (p RulePlayer) aim(view engine.PlayingView, t table, hand cards, need int) aim {
	left := hand.count()
	lost := need < 0 || need > left
	if !lost && p.set.AnticipateLost {
		lost = t.sureWinners(hand, cardsOf(view.Plays)) > need
	}
	if !lost {
		return aimBid
	}
	if !p.set.SpoilWhenLost {
		return aimMost
	}
	// An opponent that needs tricks is stopped by taking them; one that has
	// its bid is stopped only by a trick it cannot avoid, which taking the
	// trick oneself never gives it.
	needing, onTarget := 0, 0
	for seat, bid := range view.Bids {
		if engine.Seat(seat) == t.me {
			continue
		}
		switch short := bid - view.TricksWon[seat]; {
		case short == 0:
			onTarget++
		case short > 0 && short <= left:
			needing++
		}
	}
	if onTarget > needing {
		return aimFewest
	}
	return aimMost
}

// sureWinners returns how many cards of hand cannot fail to win a trick:
// the trumps that no trump still unseen or lying in the trick in progress,
// given as trick, beats. Any other card may yet be thrown on a trick led in
// another suit, and a trump may be thrown under a higher one already played.
func (t table) sureWinners(hand, trick cards) int {
	trumpSuit, hasTrump := t.trump.Suit()
	if !hasTrump {
		return 0
	}
	sure := 0
	for _, c := range (hand & suitCards(trumpSuit)).list() {
		if (t.unseen|trick)&higherCards(c) == 0 {
			sure++
		}
	}
	return sure
}

// winsTrick returns the chance that card c, played now, wins the trick in
// progress.
func (p RulePlayer) winsTrick(view engine.PlayingView, t table, c engine.Card) float64 {
	led := c.Suit
	if len(view.Plays) > 0 {
		led = view.Plays[0].Suit
		winning := view.Plays[0]
		for _, played := range view.Plays[1:] {
			if engine.Beats(played, winning, view.Trump) {
				winning = played
			}
		}
		if !engine.Beats(c, winning, view.Trump) {
			return 0
		}
	}
	// Tricks still to be played after this one: what a seat yet to play
	// has to work with.
	left := len(view.Hand) - 1
	chance := 1.0
	seat := t.me
	for range engine.Seats - 1 - len(view.Plays) {
		seat = seat.Next()
		chance *= 1 - t.canBeat(seat, c, led)*p.willTake(view, seat, left)
	}
	return chance
}

// willTake returns the chance that seat takes a trick it is able to take,
// when left more tricks follow this one.
func (p RulePlayer) willTake(view engine.PlayingView, seat engine.Seat, left int) float64 {
	if !p.set.ReadNeeds {
		return 1
	}
	switch short := view.Bids[seat] - view.TricksWon[seat]; {
	case short == 0:
		return p.set.WillOnTarget
	case short > 0 && short <= left+1:
		return p.set.WillNeeding
	default:
		return p.set.WillOver
	}
}
