package engine

import (
	"errors"
	"fmt"
)

// PlayerID identifies a person. The engine only compares ids; zero is not a
// player.
type PlayerID int64

// Occupant is who plays a seat: a Human or an AI.
//
//sumtype:decl
type Occupant interface {
	isOccupant()
}

// Human is a person in a seat.
type Human struct {
	Player PlayerID
	// Joined orders the humans of one game by when they sat down: a lower
	// number sat down earlier. It decides who becomes host when the host
	// leaves.
	Joined int
}

// AI is an AI player in a seat. The engine does not interpret the labels: the
// AI package owns what a personality or a difficulty means, and which exist.
// The engine keeps them so that the table shows them and a change to them is
// a change to the table.
type AI struct {
	Personality string
	Difficulty  string
}

func (Human) isOccupant() {}
func (AI) isOccupant()    {}

// Lobby is a game that has not started: players are taking seats.
type Lobby struct {
	Seed Seed
	// Host is the player with the host's powers. It is zero only when no
	// human is seated, which makes the lobby empty.
	Host PlayerID
	// Seats holds the occupant of each seat, or nil for a free seat.
	Seats [Seats]Occupant
	// Ready marks the seats whose human has said they are ready to start.
	Ready [Seats]bool
	// Joins counts the humans who have sat down so far.
	Joins int
}

func (Lobby) Phase() Phase               { return PhaseLobby }
func (l Lobby) seating() [Seats]Occupant { return l.Seats }
func (Lobby) isState()                   {}

// NewLobby returns a lobby whose creator is its host, in seat 0 and not yet
// ready. The seed decides every deal of the game to come, so the caller
// generates it once, here.
func NewLobby(seed Seed, host PlayerID) (Lobby, error) {
	if host <= 0 {
		return Lobby{}, fmt.Errorf("creating lobby: invalid player id %d", host)
	}
	l := Lobby{Seed: seed, Host: host, Joins: 1}
	l.Seats[0] = Human{Player: host, Joined: 1}
	return l, nil
}

// Empty reports whether no human is seated. An empty lobby is closed: it has
// no host, nobody may join it, and every change to its table is refused. The
// caller deletes it.
func (l Lobby) Empty() bool {
	for _, occupant := range l.Seats {
		if _, human := occupant.(Human); human {
			return false
		}
	}
	return true
}

// SeatOf returns the seat the player occupies, or false if they have none.
func SeatOf(state State, player PlayerID) (Seat, bool) {
	if state == nil {
		return 0, false
	}
	for seat, occupant := range state.seating() {
		if human, ok := occupant.(Human); ok && human.Player == player {
			return Seat(seat), true
		}
	}
	return 0, false
}

// TableAction is a change to who is at the table, made by a person: Join,
// TakeAISeat, Leave, SetReady, AddAI, RemoveAI, ChangeAI, RemovePlayer or
// StartGame.
//
//sumtype:decl
type TableAction interface {
	isTableAction()
}

// Join takes the lowest free seat.
type Join struct{}

// TakeAISeat takes the seat of the lowest-seated AI, removing it. It is
// allowed only when no seat is free.
type TakeAISeat struct{}

// Leave gives up the player's seat.
type Leave struct{}

// SetReady sets whether the player is ready for the game to start.
type SetReady struct {
	Ready bool
}

// AddAI puts an AI player in the lowest free seat. Host only.
type AddAI struct {
	AI AI
}

// RemoveAI frees the seat of an AI player. Host only.
type RemoveAI struct {
	Seat Seat
}

// ChangeAI replaces the labels of the AI player in a seat. Host only.
type ChangeAI struct {
	Seat Seat
	AI   AI
}

// RemovePlayer frees the seat of another human. Host only.
type RemovePlayer struct {
	Player PlayerID
}

// StartGame begins round 1. Host only.
type StartGame struct{}

func (Join) isTableAction()         {}
func (TakeAISeat) isTableAction()   {}
func (Leave) isTableAction()        {}
func (SetReady) isTableAction()     {}
func (AddAI) isTableAction()        {}
func (RemoveAI) isTableAction()     {}
func (ChangeAI) isTableAction()     {}
func (RemovePlayer) isTableAction() {}
func (StartGame) isTableAction()    {}

// PlayerJoined: Player sat down in Seat. ReplacedAI is set when the seat was
// an AI player's.
type PlayerJoined struct {
	Player     PlayerID
	Seat       Seat
	ReplacedAI bool
}

// PlayerLeft: Player gave up Seat, or with Removed set, the host removed them.
type PlayerLeft struct {
	Player  PlayerID
	Seat    Seat
	Removed bool
}

// ReadyChanged: the human in Seat set their ready flag.
type ReadyChanged struct {
	Seat  Seat
	Ready bool
}

// AIAdded: the host put an AI player in Seat.
type AIAdded struct {
	Seat Seat
	AI   AI
}

// AIRemoved: the host freed an AI player's Seat.
type AIRemoved struct {
	Seat Seat
}

// AIChanged: the host changed the AI player in Seat.
type AIChanged struct {
	Seat Seat
	AI   AI
}

// HostChanged: the host's powers passed to Host, or to nobody if it is zero.
type HostChanged struct {
	Host PlayerID
}

// GameStarted: the host started the game.
type GameStarted struct{}

func (PlayerJoined) isEvent() {}
func (PlayerLeft) isEvent()   {}
func (ReadyChanged) isEvent() {}
func (AIAdded) isEvent()      {}
func (AIRemoved) isEvent()    {}
func (AIChanged) isEvent()    {}
func (HostChanged) isEvent()  {}
func (GameStarted) isEvent()  {}

// ApplyTable makes player's change to the table and returns the new state
// with what happened. It leaves state unchanged. A change the rules refuse
// returns a RuleError.
func ApplyTable(state State, player PlayerID, action TableAction) (State, []Event, error) {
	// A missing state or action, an action of an unknown type or an id that
	// is not a player is a fault in the caller, not a refused change.
	if state == nil {
		return nil, nil, errors.New("applying table action: no state given")
	}
	if player <= 0 {
		return nil, nil, fmt.Errorf("applying table action: invalid player id %d", player)
	}
	if !knownTableAction(action) {
		return nil, nil, fmt.Errorf("applying table action: unknown action %T", action)
	}

	lobby, ok := state.(Lobby)
	if !ok {
		return nil, nil, NotInLobbyError{Phase: state.Phase()}
	}
	if lobby.Empty() {
		return nil, nil, LobbyClosedError{}
	}
	seat, seated := SeatOf(lobby, player)
	// The host is always seated, so seat is the host's wherever isHost holds.
	isHost := player == lobby.Host

	switch a := action.(type) {
	case Join:
		if seated {
			return nil, nil, AlreadySeatedError{Seat: seat}
		}
		if lobby.joinOption() != JoinFreeSeat {
			return nil, nil, GameFullError{}
		}
		free, _ := lobby.lowestFree()
		return lobby.seatHuman(player, free, false)
	case TakeAISeat:
		if seated {
			return nil, nil, AlreadySeatedError{Seat: seat}
		}
		switch lobby.joinOption() {
		case JoinFreeSeat:
			return nil, nil, FreeSeatAvailableError{}
		case JoinAISeat:
			target, _ := lobby.lowestAI()
			return lobby.seatHuman(player, target, true)
		case JoinFull, JoinClosed, JoinNotOffered:
		}
		return nil, nil, GameFullError{}
	case Leave:
		if !seated {
			return nil, nil, NotSeatedError{Player: player}
		}
		return lobby.unseatHuman(seat, seat, false)
	case SetReady:
		if !seated {
			return nil, nil, NotSeatedError{Player: player}
		}
		if lobby.Ready[seat] == a.Ready {
			// The same value again: nothing happened.
			return lobby, nil, nil
		}
		// Readiness is not a change to the table: other flags stay.
		lobby.Ready[seat] = a.Ready
		return lobby, []Event{ReadyChanged{Seat: seat, Ready: a.Ready}}, nil
	case AddAI:
		if !isHost {
			return nil, nil, NotHostError{}
		}
		free, ok := lobby.lowestFree()
		if !ok {
			return nil, nil, GameFullError{}
		}
		lobby.Seats[free] = a.AI
		lobby.tableChanged(seat)
		return lobby, []Event{AIAdded{Seat: free, AI: a.AI}}, nil
	case RemoveAI:
		if !isHost {
			return nil, nil, NotHostError{}
		}
		if !lobby.holdsAI(a.Seat) {
			return nil, nil, SeatNotAIError{Seat: a.Seat}
		}
		lobby.Seats[a.Seat] = nil
		lobby.tableChanged(seat)
		return lobby, []Event{AIRemoved{Seat: a.Seat}}, nil
	case ChangeAI:
		if !isHost {
			return nil, nil, NotHostError{}
		}
		if !lobby.holdsAI(a.Seat) {
			return nil, nil, SeatNotAIError{Seat: a.Seat}
		}
		if lobby.Seats[a.Seat] == Occupant(a.AI) {
			// The same labels again: nothing at the table changed.
			return lobby, nil, nil
		}
		lobby.Seats[a.Seat] = a.AI
		lobby.tableChanged(seat)
		return lobby, []Event{AIChanged{Seat: a.Seat, AI: a.AI}}, nil
	case RemovePlayer:
		if !isHost {
			return nil, nil, NotHostError{}
		}
		if a.Player == player {
			return nil, nil, CannotRemoveSelfError{}
		}
		target, ok := SeatOf(lobby, a.Player)
		if !ok {
			return nil, nil, NotSeatedError{Player: a.Player}
		}
		return lobby.unseatHuman(target, seat, true)
	case StartGame:
		if !isHost {
			return nil, nil, NotHostError{}
		}
		if block := lobby.startBlock(); block.Blocked() {
			return nil, nil, CannotStartError{Block: block}
		}
		game := Game{Seed: lobby.Seed, Seats: lobby.Seats, Host: lobby.Host}
		bidding, err := startRound(game, 1, FirstDealer(lobby.Seed))
		if err != nil {
			return nil, nil, fmt.Errorf("applying table action: %w", err)
		}
		return bidding, []Event{GameStarted{}}, nil
	}
	return nil, nil, fmt.Errorf("applying table action: unhandled action %T", action)
}

func knownTableAction(action TableAction) bool {
	switch action.(type) {
	case Join, TakeAISeat, Leave, SetReady, AddAI, RemoveAI, ChangeAI, RemovePlayer, StartGame:
		return true
	}
	return false
}

func (l Lobby) lowestFree() (Seat, bool) {
	for seat, occupant := range l.Seats {
		if occupant == nil {
			return Seat(seat), true
		}
	}
	return 0, false
}

func (l Lobby) lowestAI() (Seat, bool) {
	for seat := range l.Seats {
		if l.holdsAI(Seat(seat)) {
			return Seat(seat), true
		}
	}
	return 0, false
}

func (l Lobby) holdsAI(seat Seat) bool {
	if !seat.Valid() {
		return false
	}
	_, ai := l.Seats[seat].(AI)
	return ai
}

// joinOption is the only statement of how someone with no seat may take one.
// Join and TakeAISeat are refused exactly when it does not offer them.
func (l Lobby) joinOption() JoinOption {
	if l.Empty() {
		return JoinClosed
	}
	if _, ok := l.lowestFree(); ok {
		return JoinFreeSeat
	}
	if _, ok := l.lowestAI(); ok {
		return JoinAISeat
	}
	return JoinFull
}

// tableChanged records that who is at the table changed: every ready flag is
// cleared except that of the seat whose player made the change, so that
// nobody stays ready for a table they have not seen.
func (l *Lobby) tableChanged(by Seat) {
	for seat := range l.Ready {
		if Seat(seat) != by {
			l.Ready[seat] = false
		}
	}
}

// seatHuman puts player in seat, which is free or, with replacingAI, an AI
// player's.
func (l Lobby) seatHuman(player PlayerID, seat Seat, replacingAI bool) (State, []Event, error) {
	l.Joins++
	l.Seats[seat] = Human{Player: player, Joined: l.Joins}
	l.Ready[seat] = false
	l.tableChanged(seat)
	return l, []Event{PlayerJoined{Player: player, Seat: seat, ReplacedAI: replacingAI}}, nil
}

// unseatHuman frees the human's seat. by is the seat of the player who made
// the change: the human's own, or the host's when removing them.
func (l Lobby) unseatHuman(seat, by Seat, removed bool) (State, []Event, error) {
	leaver := l.Seats[seat].(Human).Player
	l.Seats[seat] = nil
	l.Ready[seat] = false
	l.tableChanged(by)
	events := []Event{PlayerLeft{Player: leaver, Seat: seat, Removed: removed}}
	if leaver == l.Host {
		l.Host = l.longestSeated()
		events = append(events, HostChanged{Host: l.Host})
	}
	return l, events, nil
}

// longestSeated returns the human who sat down earliest, or zero if no human
// is seated.
func (l Lobby) longestSeated() PlayerID {
	var first Human
	for _, occupant := range l.Seats {
		if human, ok := occupant.(Human); ok && (first.Player == 0 || human.Joined < first.Joined) {
			first = human
		}
	}
	return first.Player
}

// StartBlock says what stops a lobby's game from starting. Arrays are indexed
// by Seat.
type StartBlock struct {
	Free     [Seats]bool // seats nobody occupies
	NotReady [Seats]bool // seats whose human is not ready
}

// Blocked reports whether anything stops the game from starting.
func (b StartBlock) Blocked() bool {
	return b != StartBlock{}
}

// startBlock is the only statement of when a game may start: every seat
// occupied and every human ready. AI players are always ready.
func (l Lobby) startBlock() StartBlock {
	var block StartBlock
	for seat, occupant := range l.Seats {
		switch occupant.(type) {
		case nil:
			block.Free[seat] = true
		case Human:
			block.NotReady[seat] = !l.Ready[seat]
		case AI:
		}
	}
	return block
}
