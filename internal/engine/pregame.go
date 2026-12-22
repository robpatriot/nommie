package engine

import (
	"errors"
	"fmt"
)

// PlayerID identifies a person. The engine only compares ids; zero is not a
// player.
type PlayerID int64

// Occupant is who plays a seat now: a Human or an AI.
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
	// Version is the version of the personality the seat was stamped with.
	// Like the other labels, the engine keeps it and never looks it up.
	Version AIVersion
	// Name is the seat's name, which the caller draws when the seat is
	// filled. It lasts until the seat is emptied: a change of personality
	// keeps it.
	Name string
	// Original is the human whose seat this is, when the AI is playing for
	// someone who left a started game. Only that player may take the seat
	// back. It is the zero value for an AI player the host added.
	Original Human
}

// AIVersion is the version of an AI personality, as major.minor: two whole
// numbers that each count up, so 2.10 follows 2.9.
type AIVersion struct {
	Major int
	Minor int
}

// standsIn reports whether the AI is playing for a human who left.
func (a AI) standsIn() bool {
	return a.Original.Player != 0
}

func (Human) isOccupant() {}
func (AI) isOccupant()    {}

// Pregame is a game that has not started: players are taking seats.
type Pregame struct {
	Seed Seed
	// Host is the player with the host's powers. It is zero only when no
	// human is seated, which makes the game empty.
	Host PlayerID
	// Seats holds the occupant of each seat, or nil for a free seat.
	Seats [Seats]Occupant
	// Ready marks the seats whose human has said they are ready to start.
	Ready [Seats]bool
}

func (Pregame) Phase() Phase               { return PhasePregame }
func (l Pregame) seating() [Seats]Occupant { return l.Seats }
func (Pregame) isState()                   {}

// NewPregame returns an unstarted game whose creator is its host, in seat 0 and
// not yet ready. The seed decides every deal of the game to come, so the caller
// generates it once, here.
func NewPregame(seed Seed, host PlayerID) (Pregame, error) {
	if host <= 0 {
		return Pregame{}, fmt.Errorf("creating game: invalid player id %d", host)
	}
	l := Pregame{Seed: seed, Host: host}
	l.Seats[0] = Human{Player: host, Joined: 1}
	return l, nil
}

// Empty reports whether no human is seated. An empty game is closed: it has
// no host, nobody may join it, and every change to its table is refused. The
// caller deletes it.
func (l Pregame) Empty() bool {
	return humansPlaying(l.Seats) == 0
}

// SeatOf returns the seat the player is playing, or false if they have none.
// A player who left a started game is not playing their seat.
func SeatOf(state State, player PlayerID) (Seat, bool) {
	if state == nil {
		return 0, false
	}
	return seatOfPlayer(state.seating(), player)
}

// HostOf returns the player with the host's powers, or false if the game has
// none: every human has left it.
func HostOf(state State) (PlayerID, bool) {
	var host PlayerID
	switch s := state.(type) {
	case Pregame:
		host = s.Host
	case Bidding:
		host = s.Host
	case TrumpSelection:
		host = s.Host
	case Playing:
		host = s.Host
	case Finished:
		host = s.Host
	case Abandoned:
		host = s.Host
	}
	return host, host != 0
}

// TableAction is a change to who is at the table, made by a person: Join,
// TakeAISeat, Leave, TakeSeatBack, SetReady, AddAI, RemoveAI, ChangeAI,
// RemovePlayer or StartGame.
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

// Leave gives up the player's seat. In an unstarted game the seat becomes free.
// In a started game it stays the player's, and StandIn plays it until they take
// it back; the caller supplies StandIn, the AI package's default player, since
// the engine does not know what that is. An unstarted game does not use it.
type Leave struct {
	StandIn AI
}

// TakeSeatBack returns the player to the seat they left in a started game.
type TakeSeatBack struct{}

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

// StartGame begins round 1. Host only. Versions holds the version of each
// seat's AI personality, which the engine copies onto the seats that hold an
// AI as the game starts; the caller supplies them, since the engine does not
// know them. The version given for a seat a human holds is ignored.
type StartGame struct {
	Versions [Seats]AIVersion
}

func (Join) isTableAction()         {}
func (TakeAISeat) isTableAction()   {}
func (Leave) isTableAction()        {}
func (TakeSeatBack) isTableAction() {}
func (SetReady) isTableAction()     {}
func (AddAI) isTableAction()        {}
func (RemoveAI) isTableAction()     {}
func (ChangeAI) isTableAction()     {}
func (RemovePlayer) isTableAction() {}
func (StartGame) isTableAction()    {}

// The events of the table carry no details: storage reads only which of them
// happened, and takes who is where from the state that follows.

// PlayerJoined: a human sat down, in a free seat or an AI player's.
type PlayerJoined struct{}

// PlayerLeft: a human gave up their seat, or the host removed them.
type PlayerLeft struct{}

// ReadyChanged: a human set their ready flag.
type ReadyChanged struct{}

// AIAdded: the host put an AI player in a free seat.
type AIAdded struct{}

// AIRemoved: the host freed an AI player's seat.
type AIRemoved struct{}

// AIChanged: the host changed an AI player.
type AIChanged struct{}

// HostChanged: the host's powers passed to another human, or to nobody.
type HostChanged struct{}

// GameStarted: the host started the game.
type GameStarted struct{}

// PlayerReturned: a human took their seat back from the AI playing it.
type PlayerReturned struct{}

// GameAbandoned: the last human left a started game, which ended it.
type GameAbandoned struct{}

func (PlayerJoined) isEvent()   {}
func (PlayerLeft) isEvent()     {}
func (ReadyChanged) isEvent()   {}
func (AIAdded) isEvent()        {}
func (AIRemoved) isEvent()      {}
func (AIChanged) isEvent()      {}
func (HostChanged) isEvent()    {}
func (GameStarted) isEvent()    {}
func (PlayerReturned) isEvent() {}
func (GameAbandoned) isEvent()  {}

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

	if a, ok := newAI(action); ok && a.standsIn() {
		return nil, nil, fmt.Errorf("applying table action: %T gives an AI player an original human", action)
	}

	switch s := state.(type) {
	case Pregame:
		return s.applyTable(player, action)
	case Bidding:
		game, events, err := s.tableChange(s.Phase(), player, action)
		return afterTableChange(game, events, err, func(g Game) State { s.Game = g; return s })
	case TrumpSelection:
		game, events, err := s.tableChange(s.Phase(), player, action)
		return afterTableChange(game, events, err, func(g Game) State { s.Game = g; return s })
	case Playing:
		game, events, err := s.tableChange(s.Phase(), player, action)
		return afterTableChange(game, events, err, func(g Game) State { s.Game = g; return s })
	case Finished, Abandoned:
		// A game that is over is read-only.
		switch action.(type) {
		case Leave, TakeSeatBack:
			return nil, nil, GameOverError{Phase: state.Phase()}
		case Join, TakeAISeat, SetReady, AddAI, RemoveAI, ChangeAI, RemovePlayer, StartGame:
		}
		return nil, nil, NotInPregameError{Phase: state.Phase()}
	}
	return nil, nil, fmt.Errorf("applying table action: unhandled state %T", state)
}

// newAI returns the AI player an action would seat, if it seats one.
func newAI(action TableAction) (AI, bool) {
	switch a := action.(type) {
	case AddAI:
		return a.AI, true
	case ChangeAI:
		return a.AI, true
	case Leave:
		return a.StandIn, true
	case Join, TakeAISeat, TakeSeatBack, SetReady, RemoveAI, RemovePlayer, StartGame:
	}
	return AI{}, false
}

// afterTableChange returns what follows a change to a started game's table:
// the refusal if it was refused, the abandoned game if no human is left
// playing, and otherwise the same phase with the new seating and host.
func afterTableChange(game *Game, events []Event, err error, with func(Game) State) (State, []Event, error) {
	if err != nil {
		return nil, nil, err
	}
	if humansPlaying(game.Seats) == 0 {
		return Abandoned{Game: *game}, append(events, GameAbandoned{}), nil
	}
	return with(*game), events, nil
}

// tableChange makes a change to the table of a started game. Only leaving and
// taking a seat back are possible; the rest belong to the pregame. It returns
// nil for the game when the change is refused.
func (g Game) tableChange(phase Phase, player PlayerID, action TableAction) (*Game, []Event, error) {
	seat, seated := seatOfPlayer(g.Seats, player)
	switch a := action.(type) {
	case Leave:
		if !seated {
			return nil, nil, NotSeatedError{Player: player}
		}
		standIn := a.StandIn
		standIn.Original = g.Seats[seat].(Human)
		g.Seats[seat] = standIn
		events := []Event{PlayerLeft{}}
		if player == g.Host {
			g.Host = longestSeated(g.Seats)
			events = append(events, HostChanged{})
		}
		return &g, events, nil
	case TakeSeatBack:
		if seated {
			return nil, nil, AlreadySeatedError{Seat: seat}
		}
		left, ok := seatLeftBy(g.Seats, player)
		if !ok {
			return nil, nil, NoSeatToTakeBackError{}
		}
		g.Seats[left] = g.Seats[left].(AI).Original
		return &g, []Event{PlayerReturned{}}, nil
	case Join, TakeAISeat, SetReady, AddAI, RemoveAI, ChangeAI, RemovePlayer, StartGame:
	}
	return nil, nil, NotInPregameError{Phase: phase}
}

// humansPlaying counts the seats a human is playing. A human who left a
// started game is not playing their seat.
func humansPlaying(seats [Seats]Occupant) int {
	n := 0
	for _, occupant := range seats {
		if _, human := occupant.(Human); human {
			n++
		}
	}
	return n
}

// seatLeftBy returns the seat an AI is playing for player, who left it.
func seatLeftBy(seats [Seats]Occupant, player PlayerID) (Seat, bool) {
	for seat, occupant := range seats {
		if ai, ok := occupant.(AI); ok && ai.standsIn() && ai.Original.Player == player {
			return Seat(seat), true
		}
	}
	return 0, false
}

func seatOfPlayer(seats [Seats]Occupant, player PlayerID) (Seat, bool) {
	for seat, occupant := range seats {
		if human, ok := occupant.(Human); ok && human.Player == player {
			return Seat(seat), true
		}
	}
	return 0, false
}

// applyTable makes a change to an unstarted game's table.
func (pregame Pregame) applyTable(player PlayerID, action TableAction) (State, []Event, error) {
	if pregame.Empty() {
		return nil, nil, PregameClosedError{}
	}
	seat, seated := SeatOf(pregame, player)
	// The host is always seated, so seat is the host's wherever isHost holds.
	isHost := player == pregame.Host

	switch a := action.(type) {
	case Join:
		if seated {
			return nil, nil, AlreadySeatedError{Seat: seat}
		}
		if pregame.joinOption() != JoinFreeSeat {
			return nil, nil, GameFullError{}
		}
		free, _ := pregame.lowestFree()
		return pregame.seatHuman(player, free)
	case TakeAISeat:
		if seated {
			return nil, nil, AlreadySeatedError{Seat: seat}
		}
		switch pregame.joinOption() {
		case JoinFreeSeat:
			return nil, nil, FreeSeatAvailableError{}
		case JoinAISeat:
			target, _ := pregame.lowestAI()
			return pregame.seatHuman(player, target)
		case JoinFull, JoinClosed, JoinNotOffered:
		}
		return nil, nil, GameFullError{}
	case Leave:
		if !seated {
			return nil, nil, NotSeatedError{Player: player}
		}
		return pregame.unseatHuman(seat, seat)
	case TakeSeatBack:
		// Leaving an unstarted game frees the seat: there is none to take back.
		return nil, nil, NoSeatToTakeBackError{}
	case SetReady:
		if !seated {
			return nil, nil, NotSeatedError{Player: player}
		}
		if pregame.Ready[seat] == a.Ready {
			// The same value again: nothing happened.
			return pregame, nil, nil
		}
		// Readiness is not a change to the table: other flags stay.
		pregame.Ready[seat] = a.Ready
		return pregame, []Event{ReadyChanged{}}, nil
	case AddAI:
		if !isHost {
			return nil, nil, NotHostError{}
		}
		free, ok := pregame.lowestFree()
		if !ok {
			return nil, nil, GameFullError{}
		}
		pregame.Seats[free] = a.AI
		pregame.tableChanged(seat)
		return pregame, []Event{AIAdded{}}, nil
	case RemoveAI:
		if !isHost {
			return nil, nil, NotHostError{}
		}
		if !pregame.holdsAI(a.Seat) {
			return nil, nil, SeatNotAIError{Seat: a.Seat}
		}
		pregame.Seats[a.Seat] = nil
		pregame.tableChanged(seat)
		return pregame, []Event{AIRemoved{}}, nil
	case ChangeAI:
		if !isHost {
			return nil, nil, NotHostError{}
		}
		if !pregame.holdsAI(a.Seat) {
			return nil, nil, SeatNotAIError{Seat: a.Seat}
		}
		a.AI.Name = pregame.Seats[a.Seat].(AI).Name
		if pregame.Seats[a.Seat] == Occupant(a.AI) {
			// The same labels again: nothing at the table changed.
			return pregame, nil, nil
		}
		pregame.Seats[a.Seat] = a.AI
		pregame.tableChanged(seat)
		return pregame, []Event{AIChanged{}}, nil
	case RemovePlayer:
		if !isHost {
			return nil, nil, NotHostError{}
		}
		if a.Player == player {
			return nil, nil, CannotRemoveSelfError{}
		}
		target, ok := SeatOf(pregame, a.Player)
		if !ok {
			return nil, nil, NotSeatedError{Player: a.Player}
		}
		return pregame.unseatHuman(target, seat)
	case StartGame:
		if !isHost {
			return nil, nil, NotHostError{}
		}
		if block := pregame.startBlock(); block.Blocked() {
			return nil, nil, CannotStartError{Block: block}
		}
		seats := pregame.Seats
		for i, occupant := range seats {
			if ai, ok := occupant.(AI); ok {
				ai.Version = a.Versions[i]
				seats[i] = ai
			}
		}
		game := Game{Seed: pregame.Seed, Seats: seats, Host: pregame.Host}
		bidding, started, err := startRound(game, 1, FirstDealer(pregame.Seed))
		if err != nil {
			return nil, nil, fmt.Errorf("applying table action: %w", err)
		}
		return bidding, []Event{GameStarted{}, started}, nil
	}
	return nil, nil, fmt.Errorf("applying table action: unhandled action %T", action)
}

func knownTableAction(action TableAction) bool {
	switch action.(type) {
	case Join, TakeAISeat, Leave, TakeSeatBack, SetReady, AddAI, RemoveAI, ChangeAI, RemovePlayer, StartGame:
		return true
	}
	return false
}

func (l Pregame) lowestFree() (Seat, bool) {
	for seat, occupant := range l.Seats {
		if occupant == nil {
			return Seat(seat), true
		}
	}
	return 0, false
}

func (l Pregame) lowestAI() (Seat, bool) {
	for seat := range l.Seats {
		if l.holdsAI(Seat(seat)) {
			return Seat(seat), true
		}
	}
	return 0, false
}

func (l Pregame) holdsAI(seat Seat) bool {
	if !seat.Valid() {
		return false
	}
	_, ai := l.Seats[seat].(AI)
	return ai
}

// JoinOptionFor says how someone with no seat may take one in an unstarted
// game seated as seats. It answers as the game itself would, so that a list
// of games can say which may be joined without loading each one.
func JoinOptionFor(seats [Seats]Occupant) JoinOption {
	return Pregame{Seats: seats}.joinOption()
}

// joinOption is the only statement of how someone with no seat may take one.
// Join and TakeAISeat are refused exactly when it does not offer them. It
// reads only the seats, which JoinOptionFor relies on.
func (l Pregame) joinOption() JoinOption {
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
func (l *Pregame) tableChanged(by Seat) {
	for seat := range l.Ready {
		if Seat(seat) != by {
			l.Ready[seat] = false
		}
	}
}

// seatHuman puts player in seat, which is free or an AI player's.
func (l Pregame) seatHuman(player PlayerID, seat Seat) (State, []Event, error) {
	l.Seats[seat] = Human{Player: player, Joined: l.lastJoined() + 1}
	l.Ready[seat] = false
	l.tableChanged(seat)
	return l, []Event{PlayerJoined{}}, nil
}

// lastJoined returns the highest Joined among the humans seated, or zero if
// there is none. The next human to sit down takes the number above it. A
// number freed by the latest to join leaving is given out again, which keeps
// the order: it is still above that of everyone seated.
func (l Pregame) lastJoined() int {
	last := 0
	for _, occupant := range l.Seats {
		if human, ok := occupant.(Human); ok {
			last = max(last, human.Joined)
		}
	}
	return last
}

// unseatHuman frees the human's seat. by is the seat of the player who made
// the change: the human's own, or the host's when removing them.
func (l Pregame) unseatHuman(seat, by Seat) (State, []Event, error) {
	leaver := l.Seats[seat].(Human).Player
	l.Seats[seat] = nil
	l.Ready[seat] = false
	l.tableChanged(by)
	events := []Event{PlayerLeft{}}
	if leaver == l.Host {
		l.Host = longestSeated(l.Seats)
		events = append(events, HostChanged{})
	}
	return l, events, nil
}

// longestSeated returns the human who sat down earliest among those playing a
// seat now, or zero if there is none.
func longestSeated(seats [Seats]Occupant) PlayerID {
	var first Human
	for _, occupant := range seats {
		if human, ok := occupant.(Human); ok && (first.Player == 0 || human.Joined < first.Joined) {
			first = human
		}
	}
	return first.Player
}

// StartBlock says what stops a game from starting. Arrays are indexed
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
func (l Pregame) startBlock() StartBlock {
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
