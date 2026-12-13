package engine

import (
	"errors"
	"fmt"
	"slices"
)

// Action is a move a seat can make: Bid, ChooseTrump or PlayCard.
//
//sumtype:decl
type Action interface {
	isAction()
}

// Bid is a bid to win exactly Tricks tricks.
type Bid struct {
	Tricks int
}

// ChooseTrump is the winning bidder's choice of trump.
type ChooseTrump struct {
	Trump Trump
}

// PlayCard plays Card to the current trick.
type PlayCard struct {
	Card Card
}

func (Bid) isAction()         {}
func (ChooseTrump) isAction() {}
func (PlayCard) isAction()    {}

// Event is something that just happened. Storage writes a change from the
// events returned with it, and a change with no events changed nothing.
// Events never leave the server: a page is sent the state and nothing else.
//
//sumtype:decl
type Event interface {
	isEvent()
}

// BidMade: Seat bid Tricks.
type BidMade struct {
	Seat   Seat
	Tricks int
}

// TrumpChosen: Seat, the winning bidder, chose Trump.
type TrumpChosen struct {
	Seat  Seat
	Trump Trump
}

// CardPlayed: Seat played Card.
type CardPlayed struct {
	Seat Seat
	Card Card
}

// TrickStarted: a trick began, with Leader to play first.
type TrickStarted struct {
	Leader Seat
}

// TrickWon: a trick was completed, and Winner took it.
type TrickWon struct {
	Winner Seat
}

// RoundScored: round Number ended with Result.
type RoundScored struct {
	Number int
	Result RoundResult
}

// RoundStarted: round Number was dealt, with Dealer dealing.
type RoundStarted struct {
	Number int
	Dealer Seat
}

// GameFinished: the last round was scored.
type GameFinished struct {
	Totals  [Seats]int
	Winners []Seat
}

func (BidMade) isEvent()      {}
func (TrumpChosen) isEvent()  {}
func (CardPlayed) isEvent()   {}
func (TrickStarted) isEvent() {}
func (TrickWon) isEvent()     {}
func (RoundScored) isEvent()  {}
func (RoundStarted) isEvent() {}
func (GameFinished) isEvent() {}

// ExactBidBonus is the score for winning exactly the number of tricks bid, on
// top of one point per trick.
const ExactBidBonus = 10

// zeroBidLimit is the number of rounds in a row a seat may bid 0.
const zeroBidLimit = 3

// Apply makes seat's move and returns the new state with what happened. It
// leaves state unchanged. A move the rules refuse returns a RuleError.
func Apply(state State, seat Seat, action Action) (State, []Event, error) {
	// A missing state or action, or an action of an unknown type, is a fault
	// in the caller, not a move the rules refuse.
	if state == nil {
		return nil, nil, errors.New("applying action: no state given")
	}
	expected, known := phaseOf(action)
	if !known {
		return nil, nil, fmt.Errorf("applying action: unknown action %T", action)
	}
	toAct, ok := ToAct(state)
	if !ok || expected != state.Phase() {
		return nil, nil, PhaseMismatchError{Expected: expected, Actual: state.Phase()}
	}
	if seat != toAct {
		return nil, nil, OutOfTurnError{ToAct: toAct}
	}

	switch s := state.(type) {
	case Pregame:
		// Unreachable: ToAct reported that nobody is to act.
	case Bidding:
		return s.bid(seat, action.(Bid).Tricks)
	case TrumpSelection:
		return s.chooseTrump(seat, action.(ChooseTrump).Trump)
	case Playing:
		return s.play(seat, action.(PlayCard).Card)
	case Finished, Abandoned:
		// Unreachable: ToAct reported that nobody is to act.
	}
	return nil, nil, PhaseMismatchError{Expected: expected, Actual: state.Phase()}
}

// phaseOf returns the phase in which the action is a move. It reports false
// for nil and for anything that is not one of the action types, such as a
// pointer to one.
func phaseOf(action Action) (Phase, bool) {
	switch action.(type) {
	case Bid:
		return PhaseBidding, true
	case ChooseTrump:
		return PhaseTrumpSelection, true
	case PlayCard:
		return PhasePlaying, true
	}
	return 0, false
}

// bidReason returns why the seat to act may not bid tricks, or zero if it may.
// It is the only statement of the bidding rules: Apply and BidOptions both
// ask it.
func (b Bidding) bidReason(tricks int) BidReason {
	if tricks < 0 || tricks > b.HandSize() {
		return BidOutOfRange
	}
	if tricks == 0 && b.zeroBidsInARow(b.nextBidder()) >= zeroBidLimit {
		return BidZeroLimit
	}
	if len(b.Bids) == Seats-1 {
		sum := tricks
		for _, bid := range b.Bids {
			sum += bid
		}
		if sum == b.HandSize() {
			return BidDealerSum
		}
	}
	return 0
}

// zeroBidsInARow counts the seat's bids of 0 in the most recent completed
// rounds, stopping at its latest bid above 0.
func (g Game) zeroBidsInARow(seat Seat) int {
	n := 0
	for i := len(g.Completed) - 1; i >= 0 && g.Completed[i].Bids[seat] == 0; i-- {
		n++
	}
	return n
}

func (b Bidding) bid(seat Seat, tricks int) (State, []Event, error) {
	if reason := b.bidReason(tricks); reason != 0 {
		return nil, nil, BidNotAllowedError{Reason: reason, Bid: tricks, Min: 0, Max: b.HandSize()}
	}
	events := []Event{BidMade{Seat: seat, Tricks: tricks}}

	bids := append(slices.Clone(b.Bids), tricks)
	if len(bids) < Seats {
		return Bidding{Game: b.Game, Round: b.Round, Bids: bids}, events, nil
	}
	var bySeat [Seats]int
	for i, bid := range bids {
		bySeat[seatOffset(b.Dealer, 1+i)] = bid
	}
	return TrumpSelection{Game: b.Game, Round: b.Round, Bids: bySeat}, events, nil
}

func (t TrumpSelection) chooseTrump(seat Seat, trump Trump) (State, []Event, error) {
	if !trump.Valid() {
		return nil, nil, InvalidTrumpError{}
	}
	next := Playing{
		Game:   t.Game,
		Round:  t.Round,
		Bids:   t.Bids,
		Trump:  trump,
		Leader: t.Dealer.Next(),
	}
	return next, []Event{TrumpChosen{Seat: seat, Trump: trump}, TrickStarted{Leader: next.Leader}}, nil
}

// playable returns the cards the seat to act may play: those of the suit led
// if it holds any, otherwise its whole hand. It is the only statement of the
// follow-suit rule.
func (p Playing) playable() []Card {
	hand := p.Hands[p.nextPlayer()]
	if len(p.Plays) == 0 {
		return hand
	}
	led := p.Plays[0].Suit
	var following []Card
	for _, c := range hand {
		if c.Suit == led {
			following = append(following, c)
		}
	}
	if len(following) == 0 {
		return hand
	}
	return following
}

func (p Playing) play(seat Seat, card Card) (State, []Event, error) {
	if !card.Valid() {
		return nil, nil, InvalidCardError{}
	}
	hand := p.Hands[seat]
	held := slices.Index(hand, card)
	if held < 0 {
		return nil, nil, CardNotInHandError{Card: card}
	}
	if !slices.Contains(p.playable(), card) {
		return nil, nil, MustFollowSuitError{Suit: p.Plays[0].Suit}
	}
	events := []Event{CardPlayed{Seat: seat, Card: card}}

	next := p
	next.Hands[seat] = slices.Delete(slices.Clone(hand), held, held+1)
	next.Plays = append(slices.Clone(p.Plays), card)
	if len(next.Plays) < Seats {
		return next, events, nil
	}

	trick := Trick{Leader: p.Leader}
	for i, c := range next.Plays {
		trick.Cards[seatOffset(p.Leader, i)] = c
	}
	trick.Winner = trickWinner(trick, p.Trump)
	events = append(events, TrickWon{Winner: trick.Winner})
	next.Tricks = append(slices.Clone(p.Tricks), trick)
	next.Leader = trick.Winner
	next.Plays = nil
	if len(next.Tricks) < p.HandSize() {
		return next, append(events, TrickStarted{Leader: next.Leader}), nil
	}

	result := next.score()
	events = append(events, RoundScored{Number: p.Number, Result: result})
	game := p.Game
	game.Completed = append(slices.Clone(p.Completed), result)
	game.LastTrick = &trick
	if p.Number == Rounds {
		finished := Finished{Game: game}
		events = append(events, GameFinished{Totals: game.Totals(), Winners: finished.Winners()})
		return finished, events, nil
	}
	bidding, started, err := startRound(game, p.Number+1, p.Dealer.Next())
	if err != nil {
		return nil, nil, err
	}
	return bidding, append(events, started), nil
}

// Beats reports whether card takes a trick from best, the card winning it so
// far, when card is played after it. A card of the same suit must be higher;
// a card of another suit wins only as a trump. It is the only statement of
// which card wins a trick.
func Beats(card, best Card, trump Trump) bool {
	if card.Suit == best.Suit {
		return card.Rank > best.Rank
	}
	// The best card so far is always of the suit led or a trump, since it
	// starts as the card led. So a card of another suit beats it only as a
	// trump, and a discard never wins.
	trumpSuit, hasTrump := trump.Suit()
	return hasTrump && card.Suit == trumpSuit
}

// trickWinner returns the seat that played the highest trump, or with no
// trump played, the highest card of the suit led.
func trickWinner(trick Trick, trump Trump) Seat {
	winner := trick.Leader
	for i := 1; i < Seats; i++ {
		seat := seatOffset(trick.Leader, i)
		if Beats(trick.Cards[seat], trick.Cards[winner], trump) {
			winner = seat
		}
	}
	return winner
}

// tricksWon returns how many of the round's completed tricks each seat won.
func (p Playing) tricksWon() [Seats]int {
	var won [Seats]int
	for _, trick := range p.Tricks {
		won[trick.Winner]++
	}
	return won
}

// score returns the result of a round whose tricks have all been played: one
// point per trick won, and the bonus for winning exactly the number bid.
func (p Playing) score() RoundResult {
	result := RoundResult{Dealer: p.Dealer, Bids: p.Bids, Trump: p.Trump, Tricks: p.tricksWon()}
	for seat, won := range result.Tricks {
		result.Scores[seat] = won
		if madeBid(p.Bids[seat], won) {
			result.Scores[seat] += ExactBidBonus
		}
	}
	return result
}

// madeBid reports whether a seat that bid bid and won won tricks made its
// bid, which earns the bonus.
func madeBid(bid, won int) bool {
	return won == bid
}
