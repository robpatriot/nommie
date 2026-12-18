package reckoner

import (
	"math"
	"math/rand/v2"

	"github.com/robpatriot/nommie/internal/ai/toolkit"
	"github.com/robpatriot/nommie/internal/engine"
)

// round is a round in play on a deal of the unseen cards, compact enough to
// be copied and played out many times in one decision.
type round struct {
	hands [engine.Seats]toolkit.Cards
	// gone is every card played, in the tricks completed and the trick in
	// progress.
	gone     toolkit.Cards
	void     [engine.Seats][toolkit.Suits]bool
	trump    engine.Trump
	bids     [engine.Seats]int
	won      [engine.Seats]int
	leader   engine.Seat
	plays    [engine.Seats]engine.Card // the trick in progress, from the leader
	played   int                       // how many of plays are made
	handSize int
	// work is the counter of the decision this round is played out for.
	work *int
}

// toAct returns the seat whose card is due.
func (r *round) toAct() engine.Seat {
	return engine.Seat((int(r.leader) + r.played) % engine.Seats)
}

// playable returns the cards seat may play: those of the suit led if it holds
// any, and otherwise its whole hand.
func (r *round) playable(seat engine.Seat) toolkit.Cards {
	hand := r.hands[seat]
	if r.played == 0 {
		return hand
	}
	if following := hand & toolkit.SuitCards(r.plays[0].Suit); following != 0 {
		return following
	}
	return hand
}

// play plays card c for the seat to act and settles the trick once it is
// complete.
func (r *round) play(c engine.Card) {
	seat := r.toAct()
	r.hands[seat] &^= toolkit.Of(c)
	r.gone |= toolkit.Of(c)
	if r.played > 0 && c.Suit != r.plays[0].Suit {
		r.void[seat][r.plays[0].Suit-engine.Clubs] = true
	}
	r.plays[r.played] = c
	r.played++
	if r.played < engine.Seats {
		return
	}
	winner := 0
	for i := 1; i < engine.Seats; i++ {
		if engine.Beats(r.plays[i], r.plays[winner], r.trump) {
			winner = i
		}
	}
	r.leader = engine.Seat((int(r.leader) + winner) % engine.Seats)
	r.won[r.leader]++
	r.played = 0
}

// tableFor returns what seat knows at this point of the round: its own hand,
// the cards played and the suits each seat has shown out of.
func (r *round) tableFor(seat engine.Seat) table {
	t := toolkit.Table{
		Me:      seat,
		Trump:   r.trump,
		Unseen:  toolkit.Deck &^ r.gone &^ r.hands[seat],
		Void:    r.void,
		Undealt: engine.DeckSize - engine.Seats*r.handSize,
	}
	for s, hand := range r.hands {
		t.Held[s] = hand.Count()
	}
	return table{t}
}

// finish plays the round out, each seat playing as the valuation alone would
// have it play, and returns the round score of seat me: the tricks it won and
// the bonus if they are exactly its bid.
func (p Player) finish(r *round, me engine.Seat) int {
	for {
		seat := r.toAct()
		if r.hands[seat] == 0 {
			break
		}
		r.play(p.innerChoice(r, seat))
	}
	score := r.won[me]
	if r.won[me] == r.bids[me] {
		score += engine.ExactBidBonus
	}
	return score
}

// innerChoice returns the card seat plays in a deal played out: the one the
// valuation scores best from what the seat knows, the first in the order
// toolkit.Cards.List gives among equal scores. It draws nothing at random.
// Each choice among two or more cards adds to the decision's work.
func (p Player) innerChoice(r *round, seat engine.Seat) engine.Card {
	cards := r.playable(seat).List()
	if len(cards) == 1 {
		return cards[0]
	}
	hand := r.hands[seat]
	*r.work += len(cards) * hand.Count()
	t := r.tableFor(seat)
	plays := r.plays[:r.played]
	need := r.bids[seat] - r.won[seat]
	choice, top := cards[0], p.playScore(t, hand, plays, need, cards[0])
	for _, c := range cards[1:] {
		if score := p.playScore(t, hand, plays, need, c); score > top+choiceMargin {
			choice, top = c, score
		}
	}
	return choice
}

// playOption is a set of playable cards that are the same choice, since no
// card another seat may play lies between them in rank.
type playOption struct {
	cards toolkit.Cards
	card  engine.Card // the card played for the option
	score float64     // the valuation's score of card
}

// playOptions returns the distinct choices among the options plays gives, in
// the order of their first card there, and the index of the one holding the
// valuation's own choice. That choice is the first card whose score no later
// card exceeds by more than choiceMargin, taken in the same order. A live
// card, one that may yet be played against the seat, is one it has not seen
// or one played to the trick in progress.
func playOptions(scored []option[engine.Card], live toolkit.Cards) ([]playOption, int) {
	choice := 0
	for i, o := range scored[1:] {
		if o.score > scored[choice].score+choiceMargin {
			choice = i + 1
		}
	}
	var options []playOption
	base := 0
	for i, o := range scored {
		at := -1
		for j, opt := range options {
			if sameChoice(opt.cards, o.choice, live) {
				at = j
				break
			}
		}
		if at < 0 {
			at = len(options)
			options = append(options, playOption{card: o.choice, score: o.score})
		}
		options[at].cards |= toolkit.Of(o.choice)
		if i == choice {
			options[at].card, options[at].score = o.choice, o.score
			base = at
		}
	}
	return options, base
}

// sameChoice reports whether card c is the same choice as the cards of an
// option: of the same suit as one of them, with no live card between the two
// in rank.
func sameChoice(cards toolkit.Cards, c engine.Card, live toolkit.Cards) bool {
	for _, other := range (cards & toolkit.SuitCards(c.Suit)).List() {
		lo, hi := c, other
		if lo.Rank > hi.Rank {
			lo, hi = hi, lo
		}
		between := toolkit.HigherCards(lo) &^ toolkit.HigherCards(hi) &^ toolkit.Of(hi)
		if between&live == 0 {
			return true
		}
	}
	return false
}

// sampledPlay chooses a card by playing the round out on deals of the unseen
// cards. Each distinct choice is played on every deal, and every seat then
// plays as the valuation alone would have it. The valuation's own choice is
// kept unless the deals clearly favour another; see Settings.SampleMargin.
//
// Deals are played until SampleDeals are, or until the work counted reaches
// SampleWork before a deal after the first.
func (p Player) sampledPlay(view engine.PlayingView, rng *rand.Rand) engine.Card {
	me, _ := view.Viewer.Seat()
	known := toolkit.InPlay(view, me)
	hand := toolkit.Of(view.Hand...)
	options, base := playOptions(p.plays(view), known.Unseen|toolkit.Of(view.Plays...))
	if len(options) == 1 {
		return options[0].card
	}

	work := 0
	start := round{
		gone:     toolkit.Deck &^ known.Unseen &^ hand,
		void:     known.Void,
		trump:    view.Trump,
		bids:     view.Bids,
		won:      view.TricksWon,
		leader:   view.Leader,
		played:   len(view.Plays),
		handSize: view.HandSize,
		work:     &work,
	}
	copy(start.plays[:], view.Plays)

	scores := make([][]float64, len(options))
	for deals := 0; deals < p.set.SampleDeals; deals++ {
		if deals > 0 && work >= p.set.SampleWork {
			break
		}
		start.hands = deal(known, rng)
		start.hands[me] = hand
		for i, o := range options {
			r := start
			r.play(o.card)
			scores[i] = append(scores[i], float64(p.finish(&r, me)))
		}
	}
	return options[p.sampledChoice(options, base, scores)].card
}

// sampledChoice returns the index of the option to play, given each option's
// scores over the deals: the one with the best mean, if it is the base option
// (the valuation's own choice) or it beats the base clearly enough. Equal
// means go to the higher valuation score and then to the earlier option.
func (p Player) sampledChoice(options []playOption, base int, scores [][]float64) int {
	means := make([]float64, len(options))
	for i, s := range scores {
		means[i] = mean(s)
	}
	top := 0
	for i := 1; i < len(options); i++ {
		switch {
		case means[i] > means[top]+choiceMargin:
			top = i
		case means[i] >= means[top]-choiceMargin && options[i].score > options[top].score+choiceMargin:
			top = i
		}
	}
	if top == base || p.set.SampleMargin == 0 {
		return top
	}
	diffs := make([]float64, len(scores[top]))
	for i := range diffs {
		diffs[i] = scores[top][i] - scores[base][i]
	}
	gain := mean(diffs)
	spread := 0.0
	for _, d := range diffs {
		spread += (d - gain) * (d - gain)
	}
	if gain > p.set.SampleMargin*math.Sqrt(spread)/float64(len(diffs)) {
		return top
	}
	return base
}

func mean(xs []float64) float64 {
	sum := 0.0
	for _, x := range xs {
		sum += x
	}
	return sum / float64(len(xs))
}

// dealAttempts is how many times a deal is drawn card by card before the
// deal that cannot fail is used.
const dealAttempts = 100

// deal gives the cards t.Me has not seen to the other seats and the undealt
// cards at random, as they may be for all t.Me knows: each other seat gets as
// many as it holds and none of a suit it has shown out of, and the rest are
// left undealt. The entry for t.Me is empty. It draws only from rng.
//
// Each card in turn goes to a place with room for it, chosen with chance in
// proportion to the room left. The voids can leave a card with nowhere to go;
// the deal then starts again, and after dealAttempts such starts it deals by
// counts of each suit that are sure to fit.
func deal(t toolkit.Table, rng *rand.Rand) [engine.Seats]toolkit.Cards {
	cards := t.Unseen.List()
	for range dealAttempts {
		rng.Shuffle(len(cards), func(i, j int) { cards[i], cards[j] = cards[j], cards[i] })
		if hands, ok := dealInTurn(t, cards, rng); ok {
			return hands
		}
	}
	return dealBySuit(t, rng)
}

// undealt is the index of the undealt cards among the places a card may go.
// The others are the seats.
const undealt = engine.Seats

// room returns how many cards each place takes: each seat other than t.Me as
// many as it holds, and the undealt cards their number.
func room(t toolkit.Table) [engine.Seats + 1]int {
	var room [engine.Seats + 1]int
	for seat := range engine.Seats {
		if engine.Seat(seat) != t.Me {
			room[seat] = t.Held[seat]
		}
	}
	room[undealt] = t.Undealt
	return room
}

// takes reports whether place may take a card of the suit.
func takes(t toolkit.Table, place int, suit engine.Suit) bool {
	return place == undealt || !t.IsVoid(engine.Seat(place), suit)
}

// dealInTurn deals cards in the order given, each to a place drawn at random
// in proportion to its room left, and reports false if a card has no place.
func dealInTurn(t toolkit.Table, cards []engine.Card, rng *rand.Rand) ([engine.Seats]toolkit.Cards, bool) {
	var hands [engine.Seats]toolkit.Cards
	left := room(t)
	for _, c := range cards {
		open := 0
		for place, n := range left {
			if n > 0 && takes(t, place, c.Suit) {
				open += n
			}
		}
		if open == 0 {
			return hands, false
		}
		pick := rng.IntN(open)
		for place, n := range left {
			if n == 0 || !takes(t, place, c.Suit) {
				continue
			}
			if pick < n {
				left[place]--
				if place != undealt {
					hands[place] |= toolkit.Of(c)
				}
				break
			}
			pick -= n
		}
	}
	return hands, true
}

// dealBySuit finds how many cards of each suit each place takes, by a
// maximum flow from the suits to the places, and then deals the cards of each
// suit at random to fill those counts. A flow that places every card always
// exists, since the real deal is one.
func dealBySuit(t toolkit.Table, rng *rand.Rand) [engine.Seats]toolkit.Cards {
	// Nodes: the source, the four suits, the five places, the sink.
	const (
		source = 0
		suits  = 1
		places = suits + toolkit.Suits
		sink   = places + engine.Seats + 1
		nodes  = sink + 1
	)
	var capacity [nodes][nodes]int
	left := room(t)
	for s := range toolkit.Suits {
		suit := engine.Clubs + engine.Suit(s)
		capacity[source][suits+s] = t.UnseenIn(suit)
		for place := range left {
			if takes(t, place, suit) {
				capacity[suits+s][places+place] = toolkit.SuitSize
			}
		}
	}
	for place, n := range left {
		capacity[places+place][sink] = n
	}

	var flow [nodes][nodes]int
	for {
		// A path with room left, found breadth first.
		var from [nodes]int
		for i := range from {
			from[i] = -1
		}
		from[source] = source
		queue := []int{source}
		for len(queue) > 0 && from[sink] < 0 {
			at := queue[0]
			queue = queue[1:]
			for next := range nodes {
				if from[next] < 0 && capacity[at][next]-flow[at][next] > 0 {
					from[next] = at
					queue = append(queue, next)
				}
			}
		}
		if from[sink] < 0 {
			break
		}
		push := math.MaxInt
		for at := sink; at != source; at = from[at] {
			push = min(push, capacity[from[at]][at]-flow[from[at]][at])
		}
		for at := sink; at != source; at = from[at] {
			flow[from[at]][at] += push
			flow[at][from[at]] -= push
		}
	}

	var hands [engine.Seats]toolkit.Cards
	for s := range toolkit.Suits {
		cards := (t.Unseen & toolkit.SuitCards(engine.Clubs+engine.Suit(s))).List()
		rng.Shuffle(len(cards), func(i, j int) { cards[i], cards[j] = cards[j], cards[i] })
		for place := range left {
			n := flow[suits+s][places+place]
			if place != undealt {
				hands[place] |= toolkit.Of(cards[:n]...)
			}
			cards = cards[n:]
		}
	}
	return hands
}
