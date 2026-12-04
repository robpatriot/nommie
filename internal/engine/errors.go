package engine

import "fmt"

// RuleError is a move the rules refuse. Each kind is its own type carrying
// the details of the refusal, so that a caller can report it without parsing
// text. Any other error from this package is a fault, not a refused move.
//
//sumtype:decl
type RuleError interface {
	error
	isRuleError()
}

// PhaseMismatchError: the action does not belong to the game's phase.
type PhaseMismatchError struct {
	Expected Phase // the phase the action belongs to
	Actual   Phase
}

// OutOfTurnError: the move is another seat's to make.
type OutOfTurnError struct {
	ToAct Seat
}

// BidReason says why a bid is refused. The zero value means it is not.
type BidReason uint8

const (
	// BidOutOfRange: below Min or above Max.
	BidOutOfRange BidReason = iota + 1
	// BidZeroLimit: the seat bid 0 in each of the last three rounds.
	BidZeroLimit
	// BidDealerSum: the dealer's bid would make the bids add up to the hand
	// size.
	BidDealerSum
)

// BidNotAllowedError: the bid breaks a bidding rule.
type BidNotAllowedError struct {
	Reason BidReason
	Bid    int
	Min    int
	Max    int
}

// InvalidTrumpError: the trump choice is not one of the five.
type InvalidTrumpError struct{}

// InvalidCardError: the value played is not one of the 52 cards.
type InvalidCardError struct{}

// CardNotInHandError: the seat does not hold the card.
type CardNotInHandError struct {
	Card Card
}

// MustFollowSuitError: the seat holds a card of the suit led and played
// another.
type MustFollowSuitError struct {
	Suit Suit
}

func (e PhaseMismatchError) Error() string {
	return fmt.Sprintf("action belongs to phase %d, game is in phase %d", e.Expected, e.Actual)
}

func (e OutOfTurnError) Error() string {
	return fmt.Sprintf("out of turn: seat %d is to act", e.ToAct)
}

func (e BidNotAllowedError) Error() string {
	return fmt.Sprintf("bid %d not allowed (reason %d, range %d to %d)", e.Bid, e.Reason, e.Min, e.Max)
}

func (InvalidTrumpError) Error() string { return "invalid trump choice" }

func (InvalidCardError) Error() string { return "invalid card" }

func (e CardNotInHandError) Error() string {
	return fmt.Sprintf("card %v is not in the hand", e.Card)
}

func (e MustFollowSuitError) Error() string {
	return fmt.Sprintf("must follow suit %c", suitLetters[e.Suit-Clubs])
}

func (PhaseMismatchError) isRuleError()  {}
func (OutOfTurnError) isRuleError()      {}
func (BidNotAllowedError) isRuleError()  {}
func (InvalidTrumpError) isRuleError()   {}
func (InvalidCardError) isRuleError()    {}
func (CardNotInHandError) isRuleError()  {}
func (MustFollowSuitError) isRuleError() {}
