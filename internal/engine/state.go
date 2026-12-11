package engine

import (
	"fmt"
	"slices"
)

// Phase names a stage of a game. Each has its own State type.
type Phase uint8

const (
	PhasePregame Phase = iota + 1
	PhaseBidding
	PhaseTrumpSelection
	PhasePlaying
	PhaseFinished
	PhaseAbandoned
)

// State is a game at one moment. It is one of Pregame, Bidding, TrumpSelection,
// Playing, Finished or Abandoned, and each holds only what its phase has: a
// Playing state always has a trump, and a Bidding state has nowhere to put one.
//
// A State is never changed after it is made. Apply returns a new one.
//
//sumtype:decl
type State interface {
	Phase() Phase
	// seating returns who is in each seat. A free seat is nil.
	seating() [Seats]Occupant
	isState()
}

// Trump is the choice made by the winning bidder: a suit, or no trumps. The
// zero value is not a choice.
type Trump uint8

const (
	TrumpClubs Trump = iota + 1
	TrumpDiamonds
	TrumpHearts
	TrumpSpades
	NoTrumps
)

// trumps lists the five choices. It is the only statement of what may be
// chosen: Valid and LegalActions both read it.
var trumps = [...]Trump{TrumpClubs, TrumpDiamonds, TrumpHearts, TrumpSpades, NoTrumps}

// Valid reports whether t is one of the five choices.
func (t Trump) Valid() bool {
	return slices.Contains(trumps[:], t)
}

// Suit returns the trump suit, or false when t is no trumps or not a choice.
func (t Trump) Suit() (Suit, bool) {
	if t >= TrumpClubs && t <= TrumpSpades {
		return Clubs + Suit(t-TrumpClubs), true
	}
	return 0, false
}

// Game is what every phase of a started game carries: the seed, who is in
// each seat, the host, and the rounds already played.
type Game struct {
	Seed Seed
	// Seats holds the occupant of each seat. None is free once a game starts.
	Seats [Seats]Occupant
	// Host is the player with the host's powers, or zero if there is none.
	Host      PlayerID
	Completed []RoundResult
	// LastTrick is the final trick of the round completed most recently. The
	// round's own state ends with its last card, so the trick is kept here
	// for a page to show how the round ended. It is nil until a round has
	// been completed, and is never changed once set: a later round replaces
	// it.
	LastTrick *Trick
}

func (g Game) seating() [Seats]Occupant { return g.Seats }

// RoundResult is the outcome of a completed round. Arrays are indexed by Seat.
type RoundResult struct {
	Dealer Seat
	Bids   [Seats]int
	Trump  Trump
	Tricks [Seats]int // tricks won
	Scores [Seats]int // points earned in this round alone
}

// Totals returns each seat's score over the completed rounds.
func (g Game) Totals() [Seats]int {
	var totals [Seats]int
	for _, r := range g.Completed {
		for seat, score := range r.Scores {
			totals[seat] += score
		}
	}
	return totals
}

// Round is what every phase of a round in progress carries.
type Round struct {
	Number int // from 1 to Rounds
	Dealer Seat
	Hands  Hands // the cards each seat still holds
}

// HandSize returns the number of cards each seat was dealt this round. It is
// 0 for a Round whose Number is not a round of the game, so that such a state
// offers no bid above 0 and cannot be played on.
func (r Round) HandSize() int {
	size, err := HandSize(r.Number)
	if err != nil {
		return 0
	}
	return size
}

// Bidding is a round in which not every seat has bid yet.
type Bidding struct {
	Game
	Round
	// Bids holds the bids made so far, in the order made. The seat left of
	// the dealer bids first and the dealer last.
	Bids []int
}

// TrumpSelection is a round whose bidding is complete and whose winning
// bidder has yet to choose trump.
type TrumpSelection struct {
	Game
	Round
	Bids [Seats]int
}

// Playing is a round in which tricks are being played.
type Playing struct {
	Game
	Round
	Bids   [Seats]int
	Trump  Trump
	Tricks []Trick // completed tricks of this round, in order
	// Leader led the current trick, or will lead it. Plays holds its cards so
	// far, in the order played, starting with the leader's.
	Leader Seat
	Plays  []Card
}

// Trick is a completed trick.
type Trick struct {
	Leader Seat
	Cards  [Seats]Card // indexed by Seat
	Winner Seat
}

// Finished is a game whose 26 rounds have all been played.
type Finished struct {
	Game
}

// Abandoned is a started game that ended because its last human left. It is
// not a kind of finished game: it has no final scores and no winner, and
// nothing more can be done to it.
type Abandoned struct {
	Game
}

func (Abandoned) Phase() Phase      { return PhaseAbandoned }
func (Abandoned) isState()          {}
func (Bidding) Phase() Phase        { return PhaseBidding }
func (TrumpSelection) Phase() Phase { return PhaseTrumpSelection }
func (Playing) Phase() Phase        { return PhasePlaying }
func (Finished) Phase() Phase       { return PhaseFinished }

func (Bidding) isState()        {}
func (TrumpSelection) isState() {}
func (Playing) isState()        {}
func (Finished) isState()       {}

// Winners returns the seats with the highest total score, in seat order.
// Equal totals give joint winners.
func (f Finished) Winners() []Seat {
	totals := f.Totals()
	best := totals[0]
	for _, t := range totals {
		best = max(best, t)
	}
	var winners []Seat
	for seat, t := range totals {
		if t == best {
			winners = append(winners, Seat(seat))
		}
	}
	return winners
}

// StartWithoutPregame returns the state at the start of round 1 of a game with
// the given seating and no host: the first dealer chosen and the first hands
// dealt, both from the seed. It is how a game with no pregame begins, such as
// one played wholly by AI players; a game with a pregame leaves it with the
// StartGame action. Every seat must be occupied. The events are those of the
// start: round 1 began. There is no GameStarted, which is a host ending the
// pregame.
func StartWithoutPregame(seed Seed, seats [Seats]Occupant) (Bidding, []Event, error) {
	for seat, occupant := range seats {
		if occupant == nil {
			return Bidding{}, nil, fmt.Errorf("starting game: seat %d is free", seat)
		}
	}
	bidding, started, err := startRound(Game{Seed: seed, Seats: seats}, 1, FirstDealer(seed))
	if err != nil {
		return Bidding{}, nil, err
	}
	return bidding, []Event{started}, nil
}

// startRound deals the round and returns its opening state with the event
// that announces it. It is the only place a round begins.
func startRound(game Game, number int, dealer Seat) (Bidding, RoundStarted, error) {
	hands, err := Deal(game.Seed, number)
	if err != nil {
		return Bidding{}, RoundStarted{}, fmt.Errorf("starting round %d: %w", number, err)
	}
	return Bidding{
		Game:  game,
		Round: Round{Number: number, Dealer: dealer, Hands: hands},
	}, RoundStarted{Number: number, Dealer: dealer}, nil
}

// ToAct returns the seat whose move it is, or false when no card-game move
// is due: in the pregame, and when the game is over.
func ToAct(state State) (Seat, bool) {
	switch s := state.(type) {
	case Pregame:
		return 0, false
	case Bidding:
		return s.nextBidder(), true
	case TrumpSelection:
		return s.WinningBidder(), true
	case Playing:
		return s.nextPlayer(), true
	case Finished, Abandoned:
		return 0, false
	}
	return 0, false
}

// WaitingOn returns the people the game cannot go on without: the human whose
// move it is in a started game, and nobody otherwise. An AI player's move waits
// on nobody, and that includes an AI playing for a human who left. An unstarted
// game waits on nobody, whoever has yet to say they are ready, and so does a
// game that is over.
func WaitingOn(state State) []PlayerID {
	seat, due := ToAct(state)
	if !due {
		return nil
	}
	if human, ok := state.seating()[seat].(Human); ok {
		return []PlayerID{human.Player}
	}
	return nil
}

// seatOffset returns the seat n places clockwise of s.
func seatOffset(s Seat, n int) Seat {
	return Seat((int(s) + n) % Seats)
}

func (b Bidding) nextBidder() Seat {
	return seatOffset(b.Dealer, 1+len(b.Bids))
}

// WinningBidder returns the seat that chooses trump: the highest bidder, or
// among equal highest bids the one who bid earliest.
func (t TrumpSelection) WinningBidder() Seat {
	return winningBidder(t.Dealer, t.Bids)
}

// winningBidder returns the seat that chooses trump in a round dealt by
// dealer with bids. Bidding starts left of the dealer.
func winningBidder(dealer Seat, bids [Seats]int) Seat {
	winner := dealer.Next()
	for i := 1; i < Seats; i++ {
		// Strictly greater: a later bidder does not displace an equal bid.
		if seat := seatOffset(dealer, 1+i); bids[seat] > bids[winner] {
			winner = seat
		}
	}
	return winner
}

func (p Playing) nextPlayer() Seat {
	return seatOffset(p.Leader, len(p.Plays))
}
