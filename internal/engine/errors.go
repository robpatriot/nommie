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

// NotInPregameError: the change to the table is allowed only in the pregame.
type NotInPregameError struct {
	Phase Phase
}

// PregameClosedError: the last human has left a game not yet started, which
// closes it.
type PregameClosedError struct{}

// GameOverError: the game is finished or abandoned, and nobody may leave it
// or return to it.
type GameOverError struct {
	Phase Phase
}

// NoSeatToTakeBackError: the player has not left a seat in this game that an
// AI is playing for them.
type NoSeatToTakeBackError struct{}

// NotHostError: only the host may make this change.
type NotHostError struct{}

// AlreadySeatedError: the player already has a seat in this game.
type AlreadySeatedError struct {
	Seat Seat
}

// NotSeatedError: Player has no seat in this game.
type NotSeatedError struct {
	Player PlayerID
}

// GameFullError: no seat can be taken. Join gives it when no seat is free,
// and TakeAISeat when no AI player is seated either.
type GameFullError struct{}

// FreeSeatAvailableError: an AI player's seat may be taken only when no seat
// is free.
type FreeSeatAvailableError struct{}

// SeatNotAIError: Seat does not hold an AI player.
type SeatNotAIError struct {
	Seat Seat
}

// CannotRemoveSelfError: the host removes other players, and leaves to give
// up their own seat.
type CannotRemoveSelfError struct{}

// CannotStartError: the game may not start yet, for the reasons in Block.
type CannotStartError struct {
	Block StartBlock
}

func (e NotInPregameError) Error() string {
	return fmt.Sprintf("the table can be changed only in the pregame, game is in phase %d", e.Phase)
}

func (PregameClosedError) Error() string {
	return "the game is closed: its last human left before it started"
}

func (e GameOverError) Error() string {
	return fmt.Sprintf("the game is over (phase %d)", e.Phase)
}

func (NoSeatToTakeBackError) Error() string { return "the player has no seat to take back" }

func (NotHostError) Error() string { return "only the host may do this" }

func (e AlreadySeatedError) Error() string {
	return fmt.Sprintf("player is already in seat %d", e.Seat)
}

func (e NotSeatedError) Error() string {
	return fmt.Sprintf("player %d has no seat", e.Player)
}

func (GameFullError) Error() string { return "no seat can be taken" }

func (FreeSeatAvailableError) Error() string {
	return "an AI player's seat may be taken only when no seat is free"
}

func (e SeatNotAIError) Error() string {
	return fmt.Sprintf("seat %d does not hold an AI player", e.Seat)
}

func (CannotRemoveSelfError) Error() string { return "the host cannot remove themself" }

func (e CannotStartError) Error() string {
	return fmt.Sprintf("game cannot start: free seats %v, humans not ready %v", e.Block.Free, e.Block.NotReady)
}

func (NotInPregameError) isRuleError()      {}
func (PregameClosedError) isRuleError()     {}
func (GameOverError) isRuleError()          {}
func (NoSeatToTakeBackError) isRuleError()  {}
func (NotHostError) isRuleError()           {}
func (AlreadySeatedError) isRuleError()     {}
func (NotSeatedError) isRuleError()         {}
func (GameFullError) isRuleError()          {}
func (FreeSeatAvailableError) isRuleError() {}
func (SeatNotAIError) isRuleError()         {}
func (CannotRemoveSelfError) isRuleError()  {}
func (CannotStartError) isRuleError()       {}
