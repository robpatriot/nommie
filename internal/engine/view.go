package engine

import "slices"

// Viewer is who a view is for: someone playing a seat, someone who left a
// seat that is still theirs, or a spectator. The zero value is a spectator.
type Viewer struct {
	seat   Seat
	seated bool // playing the seat
	away   bool // left the seat, which an AI plays for them
}

// SeatViewer returns the viewer playing seat. A seat that is not one of the
// four gives a spectator, so that a bad seat number can never be handed
// somebody's cards.
func SeatViewer(seat Seat) Viewer {
	return Viewer{seat: seat, seated: seat.Valid()}
}

// Spectator returns a viewer with no seat.
func Spectator() Viewer {
	return Viewer{}
}

// ViewerFor returns the viewer that player is in state: playing a seat, away
// from a seat they left in a started game, or a spectator. It and ViewerAt
// are the only place that decides this.
func ViewerFor(state State, player PlayerID) Viewer {
	if state == nil {
		return Spectator()
	}
	return ViewerAt(state.seating(), player)
}

// ViewerAt returns the viewer that player is at a table seated as seats. It
// answers as ViewerFor does for the game, so that a list of games can say
// whose each is without loading it.
func ViewerAt(seats [Seats]Occupant, player PlayerID) Viewer {
	if seat, ok := seatOfPlayer(seats, player); ok {
		return SeatViewer(seat)
	}
	if seat, ok := seatLeftBy(seats, player); ok {
		return Viewer{seat: seat, away: true}
	}
	return Spectator()
}

// Seat returns the seat the viewer is playing, or false for anyone else.
func (v Viewer) Seat() (Seat, bool) {
	return v.seat, v.seated
}

// AwayFrom returns the seat the viewer left and may take back, or false.
func (v Viewer) AwayFrom() (Seat, bool) {
	return v.seat, v.away
}

// View is what one viewer may see of a game. It is the only form in which a
// game leaves this package for a browser or an AI player, and ViewFor is the
// only way to make one. It mirrors State, one type per phase, and has nowhere
// to hold what must stay hidden: the seed, from which every deal follows, and
// the other seats' hands.
//
//sumtype:decl
type View interface {
	Phase() Phase
	isView()
}

// GameView is the part of a started game's view that describes the game so
// far.
type GameView struct {
	Viewer Viewer
	// Seats holds who is in each seat, and Host the player with the host's
	// powers. Both are public.
	Seats     [Seats]Occupant
	Host      PlayerID
	Completed []CompletedRound
	Totals    [Seats]int
	// LastTrick is the final trick of the round completed most recently, or
	// nil if none has been.
	LastTrick *Trick
	// CanTakeSeatBack is set when the viewer left a seat in this game and may
	// return to it with the TakeSeatBack action.
	CanTakeSeatBack bool
	// LeaveEndsGame is set when the viewer is the last human playing, so
	// that their leaving would abandon the game.
	LeaveEndsGame bool
}

// CompletedRound is a completed round as a view shows it: its result,
// and the facts about it that follow from the rules.
type CompletedRound struct {
	RoundResult
	// Number is the round's number, from 1.
	Number int
	// HandSize is the number of cards each seat was dealt.
	HandSize int
	// TrumpChooser is the seat that chose the trump.
	TrumpChooser Seat
	// Made says whether each seat won exactly the tricks it bid.
	Made [Seats]bool
}

// AbandonedView is a view of a game that ended because its last human left.
// It shows who was at the table and nothing of the play: an abandoned game
// has no result.
type AbandonedView struct {
	Viewer Viewer
	Seats  [Seats]Occupant
}

// PregameView is a view of a game that has not started. Everything about
// it is public; only the choices offered differ between viewers.
type PregameView struct {
	Viewer Viewer
	Seats  [Seats]Occupant // nil for a free seat
	Ready  [Seats]bool
	Host   PlayerID
	// Start says what stops the game from starting, for everyone to see.
	Start StartBlock
	// ViewerIsHost is set when the viewer is seated and is the host. A host
	// may start the game when Start is not blocked.
	ViewerIsHost bool
	// Join says how a viewer with no seat may take one. It is JoinNotOffered
	// for a seated viewer.
	Join JoinOption
	// LeaveDeletesGame is set when the viewer is seated and is the last
	// human at the table, so that their leaving would delete the game.
	LeaveDeletesGame bool
}

// JoinOption says how a viewer with no seat may take one.
type JoinOption uint8

const (
	// JoinNotOffered: the viewer already has a seat.
	JoinNotOffered JoinOption = iota
	// JoinFreeSeat: a seat is free; the Join action takes it.
	JoinFreeSeat
	// JoinAISeat: no seat is free but an AI player is seated; the TakeAISeat
	// action takes its seat.
	JoinAISeat
	// JoinFull: four humans are seated.
	JoinFull
	// JoinClosed: the last human has left, which closes the game before it starts.
	JoinClosed
)

// RoundView is the part of a view that describes a round in progress.
type RoundView struct {
	Number    int
	Dealer    Seat
	HandSize  int // cards dealt to each seat this round
	ToAct     Seat
	CardsHeld [Seats]int // how many cards each seat still holds
	// Hand is the viewer's own cards. It is empty for a spectator.
	Hand []Card
}

// BiddingView is a view of a round being bid.
type BiddingView struct {
	GameView
	RoundView
	Bids []SeatBid // in the order made, starting left of the dealer
	// Options is every bid in range, each with the reason it is refused if it
	// is. It is set only when the viewer is to act.
	Options []BidOption
}

// SeatBid is a bid and the seat that made it.
type SeatBid struct {
	Seat   Seat
	Tricks int
}

// TrumpSelectionView is a view of a round awaiting its trump.
type TrumpSelectionView struct {
	GameView
	RoundView
	Bids [Seats]int
	// Choices is the trumps that may be chosen. It is set only when the
	// viewer is to act.
	Choices []Trump
}

// PlayingView is a view of a round whose tricks are being played.
type PlayingView struct {
	GameView
	RoundView
	Bids      [Seats]int
	Trump     Trump
	Tricks    []Trick // completed tricks of this round, in order
	TricksWon [Seats]int
	Leader    Seat   // led the current trick, or will lead it
	Plays     []Card // the current trick so far, starting with the leader's card
	// Playable is the cards of Hand that may be played. It is set only when
	// the viewer is to act.
	Playable []Card
}

// FinishedView is a view of a finished game.
type FinishedView struct {
	GameView
	Winners []Seat
}

func (PregameView) Phase() Phase        { return PhasePregame }
func (BiddingView) Phase() Phase        { return PhaseBidding }
func (TrumpSelectionView) Phase() Phase { return PhaseTrumpSelection }
func (PlayingView) Phase() Phase        { return PhasePlaying }
func (FinishedView) Phase() Phase       { return PhaseFinished }
func (AbandonedView) Phase() Phase      { return PhaseAbandoned }

func (PregameView) isView()        {}
func (BiddingView) isView()        {}
func (TrumpSelectionView) isView() {}
func (PlayingView) isView()        {}
func (FinishedView) isView()       {}
func (AbandonedView) isView()      {}

// ViewFor returns what viewer may see of state. Everything in it is a copy:
// changing a view cannot change the state. It returns nil for a nil state.
func ViewFor(state State, viewer Viewer) View {
	switch s := state.(type) {
	case Pregame:
		v := PregameView{
			Viewer: viewer,
			Seats:  s.Seats,
			Ready:  s.Ready,
			Host:   s.Host,
			Start:  s.startBlock(),
		}
		if seat, ok := viewer.Seat(); ok {
			human, isHuman := s.Seats[seat].(Human)
			v.ViewerIsHost = isHuman && human.Player == s.Host
			v.LeaveDeletesGame = isHuman && humansPlaying(s.Seats) == 1
		} else {
			v.Join = s.joinOption()
		}
		return v
	case Bidding:
		v := BiddingView{
			GameView:  s.gameView(viewer, true),
			RoundView: s.roundView(viewer, s.nextBidder()),
		}
		for i, tricks := range s.Bids {
			v.Bids = append(v.Bids, SeatBid{Seat: seatOffset(s.Dealer, 1+i), Tricks: tricks})
		}
		if toActIs(viewer, v.ToAct) {
			v.Options = s.BidOptions()
		}
		return v
	case TrumpSelection:
		v := TrumpSelectionView{
			GameView:  s.gameView(viewer, true),
			RoundView: s.roundView(viewer, s.WinningBidder()),
			Bids:      s.Bids,
		}
		if toActIs(viewer, v.ToAct) {
			v.Choices = slices.Clone(trumps[:])
		}
		return v
	case Playing:
		v := PlayingView{
			GameView:  s.gameView(viewer, true),
			RoundView: s.roundView(viewer, s.nextPlayer()),
			Bids:      s.Bids,
			Trump:     s.Trump,
			Tricks:    slices.Clone(s.Tricks),
			TricksWon: s.tricksWon(),
			Leader:    s.Leader,
			Plays:     slices.Clone(s.Plays),
		}
		if toActIs(viewer, v.ToAct) {
			v.Playable = slices.Clone(s.playable())
		}
		return v
	case Finished:
		return FinishedView{GameView: s.gameView(viewer, false), Winners: s.Winners()}
	case Abandoned:
		return AbandonedView{Viewer: viewer, Seats: s.Seats}
	}
	return nil
}

// gameView returns the game's part of a view. inProgress says whether the
// game can still be left and returned to.
func (g Game) gameView(viewer Viewer, inProgress bool) GameView {
	v := GameView{
		Viewer:    viewer,
		Seats:     g.Seats,
		Host:      g.Host,
		Completed: completedRounds(g.Completed),
		Totals:    g.Totals(),
	}
	if g.LastTrick != nil {
		trick := *g.LastTrick
		v.LastTrick = &trick
	}
	if !inProgress {
		return v
	}
	if seat, ok := viewer.AwayFrom(); ok {
		// Checked against the table, not taken from the viewer's word.
		ai, isAI := g.Seats[seat].(AI)
		v.CanTakeSeatBack = isAI && ai.standsIn()
	}
	if seat, ok := viewer.Seat(); ok {
		_, viewerIsHuman := g.Seats[seat].(Human)
		v.LeaveEndsGame = viewerIsHuman && humansPlaying(g.Seats) == 1
	}
	return v
}

// completedRounds returns results as a view shows them. A round's place in
// the list gives its number.
func completedRounds(results []RoundResult) []CompletedRound {
	if results == nil {
		return nil
	}
	rounds := make([]CompletedRound, len(results))
	for i, result := range results {
		number := i + 1
		// The number of a completed round is always in range.
		handSize, _ := HandSize(number)
		round := CompletedRound{
			RoundResult:  result,
			Number:       number,
			HandSize:     handSize,
			TrumpChooser: winningBidder(result.Dealer, result.Bids),
		}
		for seat := range Seats {
			round.Made[seat] = madeBid(result.Bids[seat], result.Tricks[seat])
		}
		rounds[i] = round
	}
	return rounds
}

func (r Round) roundView(viewer Viewer, toAct Seat) RoundView {
	v := RoundView{Number: r.Number, Dealer: r.Dealer, HandSize: r.HandSize(), ToAct: toAct}
	for seat, hand := range r.Hands {
		v.CardsHeld[seat] = len(hand)
	}
	if seat, ok := viewer.Seat(); ok {
		v.Hand = slices.Clone(r.Hands[seat])
	}
	return v
}

// toActIs reports whether viewer is the seat to act.
func toActIs(viewer Viewer, toAct Seat) bool {
	seat, ok := viewer.Seat()
	return ok && seat == toAct
}
