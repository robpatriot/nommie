package engine_test

import (
	"errors"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"

	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/engine"
)

// Tests of leaving and returning in a started game against decisions D-24 and
// D-25 (with D-12 and D-22 for context). Every expected value comes from the
// decisions, not from the code.
//
// The games here have four humans, players 1 to 4, who joined in that order,
// so player n sits in seat n-1 and player 1 is the host.

// lcStandIn is the AI the caller supplies when player p leaves. Each player
// gets different labels so that a mix-up between seats shows.
func lcStandIn(p engine.PlayerID) engine.AI {
	return engine.AI{Personality: "standin", Difficulty: string(rune('a' + int(p)))}
}

// lcGame returns round 1 of a started game of four humans, from the lobby.
func lcGame(t lsT) engine.State {
	t.Helper()
	l := lsJoin(t, lsNew(t, 1), 2, 3, 4)
	for p := engine.PlayerID(1); p <= 4; p++ {
		l, _ = lsDo(t, l, p, engine.SetReady{Ready: true})
	}
	state, _, err := engine.ApplyTable(l, 1, engine.StartGame{})
	if err != nil {
		t.Fatalf("StartGame: %v", err)
	}
	return state
}

// lcGameOf returns the part every started phase carries.
func lcGameOf(s engine.State) (engine.Game, bool) {
	switch s := s.(type) {
	case engine.Bidding:
		return s.Game, true
	case engine.TrumpSelection:
		return s.Game, true
	case engine.Playing:
		return s.Game, true
	case engine.Finished:
		return s.Game, true
	case engine.Abandoned:
		return s.Game, true
	case engine.Lobby:
		return engine.Game{}, false
	}
	return engine.Game{}, false
}

func lcInProgress(s engine.State) bool {
	switch s.Phase() {
	case engine.PhaseBidding, engine.PhaseTrumpSelection, engine.PhasePlaying:
		return true
	case engine.PhaseLobby, engine.PhaseFinished, engine.PhaseAbandoned:
	}
	return false
}

// lcSansTable returns the state with the seating and host blanked, so that two
// states compare equal when only who sits where differs.
func lcSansTable(s engine.State) engine.State {
	switch s := s.(type) {
	case engine.Bidding:
		s.Seats, s.Host = [engine.Seats]engine.Occupant{}, 0
		return s
	case engine.TrumpSelection:
		s.Seats, s.Host = [engine.Seats]engine.Occupant{}, 0
		return s
	case engine.Playing:
		s.Seats, s.Host = [engine.Seats]engine.Occupant{}, 0
		return s
	case engine.Finished:
		s.Seats, s.Host = [engine.Seats]engine.Occupant{}, 0
		return s
	case engine.Abandoned:
		s.Seats, s.Host = [engine.Seats]engine.Occupant{}, 0
		return s
	case engine.Lobby:
		return s
	}
	return s
}

// lcHands returns the cards each seat holds in a round in progress.
func lcHands(s engine.State) (engine.Hands, bool) {
	switch s := s.(type) {
	case engine.Bidding:
		return s.Hands, true
	case engine.TrumpSelection:
		return s.Hands, true
	case engine.Playing:
		return s.Hands, true
	case engine.Lobby, engine.Finished, engine.Abandoned:
	}
	return engine.Hands{}, false
}

// lcMove makes the first legal move of the seat to act, by that seat.
func lcMove(t lsT, s engine.State) engine.State {
	t.Helper()
	seat, ok := engine.ToAct(s)
	legal := engine.LegalActions(s)
	if !ok || len(legal) == 0 {
		t.Fatalf("no move due in %T", s)
	}
	next, _, err := engine.Apply(s, seat, legal[0])
	if err != nil {
		t.Fatalf("seat %d, %#v: %v", seat, legal[0], err)
	}
	return next
}

// lcAdvance makes moves until the state satisfies until.
func lcAdvance(t lsT, s engine.State, until func(engine.State) bool) engine.State {
	t.Helper()
	for range 2000 {
		if until(s) {
			return s
		}
		s = lcMove(t, s)
	}
	t.Fatalf("condition not reached")
	return s
}

type lcCase struct {
	name  string
	state engine.State
}

// lcPhases returns states of a game in progress, one for each in-progress
// phase and one part-way through a trick.
func lcPhases(t lsT) []lcCase {
	t.Helper()
	start := lcGame(t)
	isPhase := func(p engine.Phase) func(engine.State) bool {
		return func(s engine.State) bool { return s.Phase() == p }
	}
	trump := lcAdvance(t, start, isPhase(engine.PhaseTrumpSelection))
	playing := lcAdvance(t, trump, isPhase(engine.PhasePlaying))
	mid := lcAdvance(t, playing, func(s engine.State) bool {
		p, ok := s.(engine.Playing)
		return ok && len(p.Tricks) == 1 && len(p.Plays) == 2
	})
	return []lcCase{{"bidding", start}, {"trump selection", trump}, {"playing", playing}, {"mid trick", mid}}
}

// lcHuman returns the human who is player p in the state.
func lcHuman(t lsT, s engine.State, p engine.PlayerID) engine.Human {
	t.Helper()
	g, _ := lcGameOf(s)
	for _, o := range g.Seats {
		if h, ok := o.(engine.Human); ok && h.Player == p {
			return h
		}
	}
	t.Fatalf("player %d is not a seated human", p)
	return engine.Human{}
}

func lcLeave(t lsT, s engine.State, p engine.PlayerID) (engine.State, []engine.Event) {
	t.Helper()
	next, events, err := engine.ApplyTable(s, p, engine.Leave{StandIn: lcStandIn(p)})
	if err != nil {
		t.Fatalf("player %d leaving: %v", p, err)
	}
	return next, events
}

func lcReturn(t lsT, s engine.State, p engine.PlayerID) (engine.State, []engine.Event) {
	t.Helper()
	next, events, err := engine.ApplyTable(s, p, engine.TakeSeatBack{})
	if err != nil {
		t.Fatalf("player %d returning: %v", p, err)
	}
	return next, events
}

func lcHost(s engine.State) engine.PlayerID {
	g, _ := lcGameOf(s)
	return g.Host
}

func lcHostChanged(events []engine.Event) (engine.HostChanged, bool) {
	for _, e := range events {
		if h, ok := e.(engine.HostChanged); ok {
			return h, true
		}
	}
	return engine.HostChanged{}, false
}

// lcViewOf returns the view the player has of the state.
func lcViewOf(t lsT, s engine.State, p engine.PlayerID) engine.View {
	t.Helper()
	return engine.ViewFor(s, engine.ViewerFor(s, p))
}

func lcGV(t lsT, v engine.View) engine.GameView {
	t.Helper()
	gv, ok := lsGameView(v)
	if !ok {
		t.Fatalf("view is %T, want one of a started game", v)
	}
	return gv
}

// --- worked examples ---

// D-25: the seat is taken over by the AI the caller supplies, recording the
// original human, and the AI inherits the hand, bid and score: nothing but the
// seating changes (D-25).
func TestLifecycleSpecLeaveGivesSeatToStandIn(t *testing.T) {
	t.Parallel()
	for _, c := range lcPhases(t) {
		t.Run(c.name, func(t *testing.T) {
			orig := lcHuman(t, c.state, 2)
			after, events := lcLeave(t, c.state, 2)
			before, _ := lcGameOf(c.state)
			g, _ := lcGameOf(after)
			if after.Phase() != c.state.Phase() {
				t.Fatalf("phase %v after a leave, was %v", after.Phase(), c.state.Phase())
			}
			want := engine.AI{Personality: "standin", Difficulty: lcStandIn(2).Difficulty, Original: orig}
			if g.Seats[1] != engine.Occupant(want) {
				t.Errorf("seat 1 = %v, want %v", g.Seats[1], want)
			}
			for _, i := range []int{0, 2, 3} {
				if g.Seats[i] != before.Seats[i] {
					t.Errorf("seat %d changed to %v", i, g.Seats[i])
				}
			}
			if !lsHas(events, engine.PlayerLeft{Player: 2, Seat: 1}) {
				t.Errorf("events %v lack PlayerLeft", events)
			}
			if _, ok := lcHostChanged(events); ok || g.Host != 1 {
				t.Errorf("host %d, events %v: a non-host's leave changed the host", g.Host, events)
			}
			if _, ok := engine.SeatOf(after, 2); ok {
				t.Error("a player who left is still playing a seat")
			}
			for p := engine.PlayerID(1); p <= 4; p++ {
				if seat, ok := engine.SeatOf(after, p); p != 2 && (!ok || seat != engine.Seat(p-1)) {
					t.Errorf("SeatOf(%d) = %d, %v", p, seat, ok)
				}
			}
			if !reflect.DeepEqual(lcSansTable(after), lcSansTable(c.state)) {
				t.Error("leaving changed more than the seating")
			}
		})
	}
}

// Each leaver's stand-in carries the labels the caller supplied for them.
func TestLifecycleSpecEachStandInKeepsItsOwnLabels(t *testing.T) {
	t.Parallel()
	state := lcGame(t)
	for _, p := range []engine.PlayerID{4, 2, 3} {
		state, _ = lcLeave(t, state, p)
	}
	g, _ := lcGameOf(state)
	for _, p := range []engine.PlayerID{2, 3, 4} {
		ai, ok := g.Seats[p-1].(engine.AI)
		if !ok || ai.Personality != "standin" || ai.Difficulty != lcStandIn(p).Difficulty || ai.Original.Player != p {
			t.Errorf("seat %d = %v", p-1, g.Seats[p-1])
		}
	}
}

// Play continues after a leave, and the stand-in's seat can be acted for,
// including when it is that seat's turn at the moment of leaving (D-25).
func TestLifecycleSpecPlayContinuesForStandIn(t *testing.T) {
	t.Parallel()
	for _, c := range lcPhases(t) {
		t.Run(c.name, func(t *testing.T) {
			seat, ok := engine.ToAct(c.state)
			if !ok {
				t.Fatal("nobody to act")
			}
			g, _ := lcGameOf(c.state)
			player := g.Seats[seat].(engine.Human).Player
			state, _ := lcLeave(t, c.state, player)
			if got, ok := engine.ToAct(state); !ok || got != seat {
				t.Fatalf("ToAct = %d, %v after the leave, want seat %d", got, ok, seat)
			}
			if !reflect.DeepEqual(engine.LegalActions(state), engine.LegalActions(c.state)) {
				t.Error("a leave changed the legal actions")
			}
			acted := 0
			for range 60 {
				toAct, _ := engine.ToAct(state)
				if toAct == seat {
					acted++
				}
				state = lcMove(t, state)
			}
			if acted == 0 {
				t.Error("the stand-in's seat never acted")
			}
			after, _ := lcGameOf(state)
			if ai, ok := after.Seats[seat].(engine.AI); !ok || ai.Original.Player != player {
				t.Errorf("seat %d = %v after play", seat, after.Seats[seat])
			}
		})
	}
}

// Only the original player may take the seat back, and they get their own
// seat, with the seat otherwise exactly as it was (D-25).
func TestLifecycleSpecOnlyOriginalPlayerTakesSeatBack(t *testing.T) {
	t.Parallel()
	for _, c := range lcPhases(t) {
		t.Run(c.name, func(t *testing.T) {
			orig := lcHuman(t, c.state, 2)
			left, _ := lcLeave(t, c.state, 2)
			// Another seated player and a stranger cannot take it.
			if err := lsRefused(t, left, 3, engine.TakeSeatBack{}); !errors.As(err, new(engine.AlreadySeatedError)) {
				t.Errorf("seated player's TakeSeatBack gave %T", err)
			}
			if err := lsRefused(t, left, 9, engine.TakeSeatBack{}); !errors.As(err, new(engine.NoSeatToTakeBackError)) {
				t.Errorf("stranger's TakeSeatBack gave %T", err)
			}
			// Nor can anyone sit in it with the lobby's actions.
			for _, a := range []engine.TableAction{engine.Join{}, engine.TakeAISeat{}} {
				for _, p := range []engine.PlayerID{9, 3} {
					_ = lsRefused(t, left, p, a)
				}
			}

			back, events := lcReturn(t, left, 2)
			g, _ := lcGameOf(back)
			if h, ok := g.Seats[1].(engine.Human); !ok || h.Player != orig.Player {
				t.Errorf("seat 1 = %v, want player 2", g.Seats[1])
			}
			if !lsHas(events, engine.PlayerReturned{Player: 2, Seat: 1}) {
				t.Errorf("events %v lack PlayerReturned", events)
			}
			if _, ok := lcHostChanged(events); ok {
				t.Errorf("events %v report a host change on a return", events)
			}
			if seat, ok := engine.SeatOf(back, 2); !ok || seat != 1 {
				t.Errorf("SeatOf(2) = %d, %v", seat, ok)
			}
			if !reflect.DeepEqual(lcSansTable(back), lcSansTable(c.state)) {
				t.Error("returning changed more than the seating")
			}
			if err := lsRefused(t, back, 2, engine.TakeSeatBack{}); !errors.As(err, new(engine.AlreadySeatedError)) {
				t.Errorf("a second TakeSeatBack gave %T", err)
			}
		})
	}
}

// With two seats given up, each player gets back their own seat, whichever
// returns first.
func TestLifecycleSpecReturnsGoToOwnSeats(t *testing.T) {
	t.Parallel()
	state := lcGame(t)
	state, _ = lcLeave(t, state, 2)
	state, _ = lcLeave(t, state, 3)
	state, _ = lcReturn(t, state, 3)
	g, _ := lcGameOf(state)
	if h, ok := g.Seats[2].(engine.Human); !ok || h.Player != 3 {
		t.Errorf("seat 2 = %v, want player 3", g.Seats[2])
	}
	if ai, ok := g.Seats[1].(engine.AI); !ok || ai.Original.Player != 2 {
		t.Errorf("seat 1 = %v, want still a stand-in for player 2", g.Seats[1])
	}
}

// A seat an AI holds that the host put there has no original human, so nobody
// can take it back (D-25: only the original player may).
func TestLifecycleSpecHostAddedAISeatCannotBeTaken(t *testing.T) {
	t.Parallel()
	seats := [engine.Seats]engine.Occupant{engine.Human{Player: 1, Joined: 1}, engine.AI{}, engine.AI{}, engine.AI{}}
	bidding, _, err := engine.StartWithoutLobby(lsSeed(), seats)
	if err != nil {
		t.Fatal(err)
	}
	var state engine.State = bidding
	for _, p := range []engine.PlayerID{1, 2} {
		if err := lsRefused(t, state, p, engine.TakeSeatBack{}); p == 2 && !errors.As(err, new(engine.NoSeatToTakeBackError)) {
			t.Errorf("player %d's TakeSeatBack gave %T", p, err)
		}
	}
}

// A player may leave and return any number of times, in any phase (D-25).
func TestLifecycleSpecLeaveAndReturnAnyNumberOfTimes(t *testing.T) {
	t.Parallel()
	for _, c := range lcPhases(t) {
		t.Run(c.name, func(t *testing.T) {
			state := c.state
			for i := range 4 {
				p := engine.PlayerID(2 + i%3)
				state, _ = lcLeave(t, state, p)
				state, _ = lcReturn(t, state, p)
			}
			if seat, ok := engine.SeatOf(state, 3); !ok || seat != 2 {
				t.Errorf("SeatOf(3) = %d, %v", seat, ok)
			}
			if !reflect.DeepEqual(lcSansTable(state), lcSansTable(c.state)) {
				t.Error("repeated leaving and returning changed more than the seating")
			}
			g, _ := lcGameOf(state)
			for i, o := range g.Seats {
				if h, ok := o.(engine.Human); !ok || h.Player != engine.PlayerID(i+1) {
					t.Errorf("seat %d = %v, want player %d", i, o, i+1)
				}
			}
		})
	}
}

// lcJoinedOrder reports whether the humans, and the originals of the seats
// that stand-ins hold, are ordered by when they sat down as players 1 to 4.
func lcJoinedOrder(s engine.State) bool {
	g, _ := lcGameOf(s)
	last := -1
	for _, o := range g.Seats {
		var j int
		switch o := o.(type) {
		case engine.Human:
			j = o.Joined
		case engine.AI:
			j = o.Original.Joined
		case nil:
			return false
		}
		if j <= last {
			return false
		}
		last = j
	}
	return true
}

// D-24 and D-25: when the host leaves the role passes to the longest-seated
// human still playing; a returning player keeps their original place in that
// order; a returning former host does not get the role back.
func TestLifecycleSpecHostPassesInSeatedLongestOrder(t *testing.T) {
	t.Parallel()
	state := lcGame(t)
	if !lcJoinedOrder(state) {
		t.Fatal("the lobby did not number the humans in the order they sat down")
	}
	// Player 2 leaves and returns: if the return counted as sitting down anew,
	// player 3 would now be longer seated.
	state, _ = lcLeave(t, state, 2)
	state, _ = lcReturn(t, state, 2)
	if !lcJoinedOrder(state) {
		t.Error("returning changed the order of who has been seated longest")
	}

	state, events := lcLeave(t, state, 1)
	if h, ok := lcHostChanged(events); !ok || h.Host != 2 || lcHost(state) != 2 {
		t.Errorf("host %d, events %v; want the host passed to player 2", lcHost(state), events)
	}
	if !lsHas(events, engine.PlayerLeft{Player: 1, Seat: 0}) {
		t.Errorf("events %v lack PlayerLeft", events)
	}

	state, events = lcReturn(t, state, 1)
	if _, ok := lcHostChanged(events); ok || lcHost(state) != 2 {
		t.Errorf("host %d, events %v; the former host got the role back", lcHost(state), events)
	}

	// Player 1 is again the longest seated of those playing, so when player 2
	// leaves, the role passes to player 1.
	state, events = lcLeave(t, state, 2)
	if h, ok := lcHostChanged(events); !ok || h.Host != 1 || lcHost(state) != 1 {
		t.Errorf("host %d, events %v; want the role to pass to player 1", lcHost(state), events)
	}
	state, _ = lcReturn(t, state, 2)
	if lcHost(state) != 1 {
		t.Errorf("host %d after a return, want 1", lcHost(state))
	}
}

// A human who has left is not playing, so the role skips them however long
// they were seated.
func TestLifecycleSpecHostSkipsAwayHumans(t *testing.T) {
	t.Parallel()
	state := lcGame(t)
	state, _ = lcLeave(t, state, 2)
	state, events := lcLeave(t, state, 1)
	if h, ok := lcHostChanged(events); !ok || h.Host != 3 || lcHost(state) != 3 {
		t.Errorf("host %d, events %v; want player 3, the longest seated still playing", lcHost(state), events)
	}
	// A player who is not the host leaving changes nothing about the host.
	state, events = lcLeave(t, state, 4)
	if _, ok := lcHostChanged(events); ok || lcHost(state) != 3 {
		t.Errorf("host %d, events %v after a non-host left", lcHost(state), events)
	}
}

// The game is abandoned exactly when the last human still playing leaves,
// even though humans who left could have returned (D-24).
func TestLifecycleSpecAbandonedWhenLastPlayingHumanLeaves(t *testing.T) {
	t.Parallel()
	state := lcGame(t)
	for _, p := range []engine.PlayerID{2, 3, 4} {
		state, _ = lcLeave(t, state, p)
		if !lcInProgress(state) {
			t.Fatalf("game ended when player %d left, with a human still playing", p)
		}
	}
	// The last human playing is told so, and nobody else is.
	for p := engine.PlayerID(1); p <= 5; p++ {
		got := lcGV(t, lcViewOf(t, state, p)).LeaveEndsGame
		if got != (p == 1) {
			t.Errorf("player %d: LeaveEndsGame = %v", p, got)
		}
	}
	before, _ := lcGameOf(state)

	state, events := lcLeave(t, state, 1)
	ab, ok := state.(engine.Abandoned)
	if !ok || state.Phase() != engine.PhaseAbandoned || ab.Phase() != engine.PhaseAbandoned {
		t.Fatalf("state is %T, want Abandoned", state)
	}
	if !lsHas(events, engine.GameAbandoned{}) || !lsHas(events, engine.PlayerLeft{Player: 1, Seat: 0}) {
		t.Errorf("events %v lack GameAbandoned or PlayerLeft", events)
	}
	if !reflect.DeepEqual(ab.Completed, before.Completed) || ab.Seed != before.Seed {
		t.Error("abandoning changed the record of the rounds played")
	}
	if _, ok := engine.ToAct(state); ok {
		t.Error("an abandoned game has a seat to act")
	}
	if len(engine.LegalActions(state)) != 0 {
		t.Error("an abandoned game offers legal actions")
	}
}

// An abandoned game cannot be left or rejoined by anyone, the last human and
// those who had left included; it is a game over, not a finished game.
func TestLifecycleSpecAbandonedGameRefusesLeaveAndReturn(t *testing.T) {
	t.Parallel()
	state := lcGame(t)
	for _, p := range []engine.PlayerID{2, 3, 4, 1} {
		state, _ = lcLeave(t, state, p)
	}
	for p := engine.PlayerID(1); p <= 5; p++ {
		for _, a := range []engine.TableAction{engine.Leave{StandIn: lcStandIn(p)}, engine.TakeSeatBack{}} {
			err := lsRefused(t, state, p, a)
			if e, ok := errors.AsType[engine.GameOverError](err); !ok || e.Phase != engine.PhaseAbandoned {
				t.Errorf("player %d, %#v on an abandoned game gave %v", p, a, err)
			}
		}
		v, ok := engine.ViewFor(state, engine.ViewerFor(state, p)).(engine.AbandonedView)
		if !ok {
			t.Fatalf("player %d's view of an abandoned game is %T", p, engine.ViewFor(state, engine.ViewerFor(state, p)))
		}
		if v.Phase() != engine.PhaseAbandoned {
			t.Errorf("view phase %v", v.Phase())
		}
		g, _ := lcGameOf(state)
		if v.Seats != g.Seats {
			t.Errorf("abandoned view seats %v, want %v", v.Seats, g.Seats)
		}
	}
	if _, ok := engine.ViewFor(state, engine.Spectator()).(engine.AbandonedView); !ok {
		t.Error("a spectator's view of an abandoned game is not an AbandonedView")
	}
}

// A game with one human and AIs the host added is abandoned when that human
// leaves, and the host's AIs do not count as humans.
func TestLifecycleSpecOneHumanAmongAIsAbandonsOnLeave(t *testing.T) {
	t.Parallel()
	seats := [engine.Seats]engine.Occupant{engine.Human{Player: 1, Joined: 1}, engine.AI{}, engine.AI{}, engine.AI{}}
	bidding, _, err := engine.StartWithoutLobby(lsSeed(), seats)
	if err != nil {
		t.Fatal(err)
	}
	var state engine.State = bidding
	if !lcGV(t, lcViewOf(t, state, 1)).LeaveEndsGame {
		t.Error("the only human is not told that leaving ends the game")
	}
	state, events := lcLeave(t, state, 1)
	if state.Phase() != engine.PhaseAbandoned || !lsHas(events, engine.GameAbandoned{}) {
		t.Errorf("phase %v, events %v", state.Phase(), events)
	}
}

// A finished game is read-only: nobody may leave it or return to it, even a
// player who left part-way (D-22, D-25).
func TestLifecycleSpecFinishedGameRefusesLeaveAndReturn(t *testing.T) {
	t.Parallel()
	state := lcGame(t)
	state, _ = lcLeave(t, state, 2)
	state = lcAdvance(t, state, func(s engine.State) bool { return s.Phase() == engine.PhaseFinished })
	for p := engine.PlayerID(1); p <= 5; p++ {
		for _, a := range []engine.TableAction{engine.Leave{StandIn: lcStandIn(p)}, engine.TakeSeatBack{}} {
			err := lsRefused(t, state, p, a)
			if e, ok := errors.AsType[engine.GameOverError](err); !ok || e.Phase != engine.PhaseFinished {
				t.Errorf("player %d, %#v on a finished game gave %v", p, a, err)
			}
		}
		gv := lcGV(t, lcViewOf(t, state, p))
		if gv.CanTakeSeatBack || gv.LeaveEndsGame {
			t.Errorf("player %d is offered a leave or return in a finished game: %+v", p, gv)
		}
	}
}

// A player who has left sees the game as a spectator does: no hand and none
// of the choices, even when it is their seat's turn; the one difference is
// that they are offered the seat back (D-25).
func TestLifecycleSpecAwayViewMatchesSpectator(t *testing.T) {
	t.Parallel()
	for _, c := range lcPhases(t) {
		t.Run(c.name, func(t *testing.T) {
			seat, _ := engine.ToAct(c.state)
			g, _ := lcGameOf(c.state)
			player := g.Seats[seat].(engine.Human).Player
			state, _ := lcLeave(t, c.state, player)

			viewer := engine.ViewerFor(state, player)
			if s, ok := viewer.Seat(); ok {
				t.Errorf("the viewer plays seat %d", s)
			}
			if a, ok := viewer.AwayFrom(); !ok || a != seat {
				t.Errorf("AwayFrom = %d, %v, want seat %d", a, ok, seat)
			}
			away := engine.ViewFor(state, viewer)
			spec := engine.ViewFor(state, engine.Spectator())
			if gv := lcGV(t, away); !gv.CanTakeSeatBack || gv.LeaveEndsGame || gv.Viewer != viewer {
				t.Errorf("away view: %+v", gv)
			}
			if gv := lcGV(t, spec); gv.CanTakeSeatBack || gv.LeaveEndsGame {
				t.Errorf("spectator view: %+v", gv)
			}
			if len(lcHandOf(away)) != 0 || lcChoices(away) != 0 {
				t.Errorf("away view has a hand or choices: %+v", away)
			}
			if !reflect.DeepEqual(lcAsSpectator(away), lcAsSpectator(spec)) {
				t.Errorf("away view differs from the spectator's:\n away %+v\n spec %+v", away, spec)
			}

			// Back in the seat, the player has their hand and choices again.
			back, _ := lcReturn(t, state, player)
			bv := engine.ViewFor(back, engine.ViewerFor(back, player))
			hands, _ := lcHands(back)
			if !slices.Equal(lcHandOf(bv), hands[seat]) || lcChoices(bv) == 0 {
				t.Errorf("returned player's view: hand %v, %d choices", lcHandOf(bv), lcChoices(bv))
			}
			if gv := lcGV(t, bv); gv.CanTakeSeatBack {
				t.Error("a seated player is offered their seat back")
			}
		})
	}
}

func lcNilIfEmpty[T any](s []T) []T {
	if len(s) == 0 {
		return nil
	}
	return s
}

func lcHandOf(v engine.View) []engine.Card {
	switch v := v.(type) {
	case engine.BiddingView:
		return v.Hand
	case engine.TrumpSelectionView:
		return v.Hand
	case engine.PlayingView:
		return v.Hand
	case engine.LobbyView, engine.FinishedView, engine.AbandonedView:
	}
	return nil
}

// lcChoices counts the legal bids, trumps or playable cards a view offers.
func lcChoices(v engine.View) int {
	switch v := v.(type) {
	case engine.BiddingView:
		return len(v.Options)
	case engine.TrumpSelectionView:
		return len(v.Choices)
	case engine.PlayingView:
		return len(v.Playable)
	case engine.LobbyView, engine.FinishedView, engine.AbandonedView:
	}
	return 0
}

// lcAsSpectator blanks what may differ between an away player's view and a
// spectator's, so that the rest can be compared.
func lcAsSpectator(v engine.View) engine.View {
	switch v := v.(type) {
	case engine.BiddingView:
		v.Viewer, v.CanTakeSeatBack = engine.Spectator(), false
		v.Hand, v.Options = lcNilIfEmpty(v.Hand), lcNilIfEmpty(v.Options)
		return v
	case engine.TrumpSelectionView:
		v.Viewer, v.CanTakeSeatBack = engine.Spectator(), false
		v.Hand, v.Choices = lcNilIfEmpty(v.Hand), lcNilIfEmpty(v.Choices)
		return v
	case engine.PlayingView:
		v.Viewer, v.CanTakeSeatBack = engine.Spectator(), false
		v.Hand, v.Playable = lcNilIfEmpty(v.Hand), lcNilIfEmpty(v.Playable)
		return v
	case engine.LobbyView, engine.FinishedView, engine.AbandonedView:
	}
	return v
}

// A player with no seat and no seat left cannot leave or take a seat back,
// and is a plain spectator (D-24, D-25: spectators are not players).
func TestLifecycleSpecSpectatorCannotLeaveOrReturn(t *testing.T) {
	t.Parallel()
	for _, c := range lcPhases(t) {
		t.Run(c.name, func(t *testing.T) {
			err := lsRefused(t, c.state, 9, engine.Leave{StandIn: lcStandIn(9)})
			if e, ok := errors.AsType[engine.NotSeatedError](err); !ok || e.Player != 9 {
				t.Errorf("a stranger's Leave gave %v", err)
			}
			err = lsRefused(t, c.state, 9, engine.TakeSeatBack{})
			if !errors.As(err, new(engine.NoSeatToTakeBackError)) {
				t.Errorf("a stranger's TakeSeatBack gave %v", err)
			}
			viewer := engine.ViewerFor(c.state, 9)
			if _, ok := viewer.Seat(); ok {
				t.Error("a stranger plays a seat")
			}
			if _, ok := viewer.AwayFrom(); ok {
				t.Error("a stranger is away from a seat")
			}
			if gv := lcGV(t, engine.ViewFor(c.state, viewer)); gv.CanTakeSeatBack || gv.LeaveEndsGame {
				t.Errorf("a stranger is offered a leave or return: %+v", gv)
			}
			if _, ok := engine.SeatOf(c.state, 9); ok {
				t.Error("a stranger has a seat")
			}
		})
	}
}

// A player who has left cannot leave a second time.
func TestLifecycleSpecAwayPlayerCannotLeaveAgain(t *testing.T) {
	t.Parallel()
	state, _ := lcLeave(t, lcGame(t), 2)
	_ = lsRefused(t, state, 2, engine.Leave{StandIn: lcStandIn(2)})
}

// --- the property ---

// lcModel is the lifecycle as the decisions describe it, for players 1 to 4
// who joined in that order.
type lcModel struct {
	away map[engine.PlayerID]bool
	host engine.PlayerID
	over bool // abandoned
}

// playing lists the humans still playing, longest seated first.
func (m *lcModel) playing() []engine.PlayerID {
	var out []engine.PlayerID
	for p := engine.PlayerID(1); p <= 4; p++ {
		if !m.away[p] {
			out = append(out, p)
		}
	}
	return out
}

// lcCheckAll checks the invariants of the lifecycle and every player's view
// against the model and against what ApplyTable then does.
func lcCheckAll(t lsT, state engine.State, m *lcModel) {
	t.Helper()
	if (state.Phase() == engine.PhaseAbandoned) != m.over {
		t.Fatalf("phase %v with %d humans playing", state.Phase(), len(m.playing()))
	}
	if m.over != (len(m.playing()) == 0) {
		t.Fatalf("abandoned = %v with %d humans playing", m.over, len(m.playing()))
	}
	g, _ := lcGameOf(state)
	progress := lcInProgress(state)

	// Each player holds at most one seat, as a human or as the original of an
	// AI, and the seats are the players' own in the order they sat down.
	owner := map[engine.PlayerID]int{}
	last := -1
	for i, o := range g.Seats {
		var h engine.Human
		switch o := o.(type) {
		case engine.Human:
			h = o
		case engine.AI:
			h = o.Original
			if want := lcStandIn(engine.PlayerID(i + 1)); !m.over && (o.Personality != want.Personality || o.Difficulty != want.Difficulty) {
				t.Fatalf("seat %d stand-in is %v, want the labels supplied", i, o)
			}
		case nil:
			t.Fatalf("seat %d is free in a started game", i)
		}
		if h.Player != 0 {
			if prev, dup := owner[h.Player]; dup {
				t.Fatalf("player %d holds seats %d and %d", h.Player, prev, i)
			}
			owner[h.Player] = i
		}
		if m.over {
			continue
		}
		p := engine.PlayerID(i + 1)
		if m.away[p] {
			ai, ok := g.Seats[i].(engine.AI)
			if !ok || ai.Original.Player != p {
				t.Fatalf("seat %d = %v, want a stand-in for player %d", i, g.Seats[i], p)
			}
		} else if hh, ok := g.Seats[i].(engine.Human); !ok || hh.Player != p {
			t.Fatalf("seat %d = %v, want player %d", i, g.Seats[i], p)
		}
		if h.Joined <= last {
			t.Fatalf("seat %d: seated-longest order broken (%d after %d)", i, h.Joined, last)
		}
		last = h.Joined
	}
	if progress {
		if g.Host != m.host {
			t.Fatalf("host %d, want %d", g.Host, m.host)
		}
		if m.away[g.Host] || g.Host < 1 || g.Host > 4 {
			t.Fatalf("host %d is not a human playing", g.Host)
		}
	}

	hands, hasHands := lcHands(state)
	for p := engine.PlayerID(0); p <= 5; p++ {
		playing := p >= 1 && p <= 4 && !m.away[p]
		away := p >= 1 && p <= 4 && m.away[p]
		viewer := engine.Spectator()
		if p != 0 {
			viewer = engine.ViewerFor(state, p)
		}
		v := engine.ViewFor(state, viewer)
		if m.over {
			if _, ok := v.(engine.AbandonedView); !ok {
				t.Fatalf("player %d: view of an abandoned game is %T", p, v)
			}
			continue
		}
		if p != 0 {
			if seat, ok := engine.SeatOf(state, p); ok != playing || (ok && seat != engine.Seat(p-1)) {
				t.Fatalf("SeatOf(%d) = %d, %v; playing = %v", p, seat, ok, playing)
			}
		}
		seat, sok := viewer.Seat()
		away2, aok := viewer.AwayFrom()
		if sok != playing || (sok && seat != engine.Seat(p-1)) {
			t.Fatalf("player %d: Seat() = %d, %v; playing = %v", p, seat, sok, playing)
		}
		if progress && (aok != away || (aok && away2 != engine.Seat(p-1))) {
			t.Fatalf("player %d: AwayFrom() = %d, %v; away = %v", p, away2, aok, away)
		}
		gv := lcGV(t, v)
		if gv.Host != g.Host || gv.Seats != g.Seats {
			t.Fatalf("player %d: view shows host %d seats %v", p, gv.Host, gv.Seats)
		}
		if wantBack := away && progress; gv.CanTakeSeatBack != wantBack {
			t.Fatalf("player %d: CanTakeSeatBack = %v, want %v", p, gv.CanTakeSeatBack, wantBack)
		}
		if wantEnd := playing && progress && len(m.playing()) == 1; gv.LeaveEndsGame != wantEnd {
			t.Fatalf("player %d: LeaveEndsGame = %v, want %v", p, gv.LeaveEndsGame, wantEnd)
		}

		// Nobody sees a hand but their own.
		hand := lcHandOf(v)
		if playing && hasHands {
			if !slices.Equal(hand, hands[p-1]) {
				t.Fatalf("player %d's hand %v, want %v", p, hand, hands[p-1])
			}
			if pv, ok := v.(engine.PlayingView); ok {
				for _, c := range pv.Playable {
					if !slices.Contains(hand, c) {
						t.Fatalf("player %d is offered %v, not in their hand", p, c)
					}
				}
			}
		} else if len(hand) != 0 || lcChoices(v) != 0 {
			t.Fatalf("player %d (not playing) sees a hand %v or %d choices", p, hand, lcChoices(v))
		}
		if p == 0 {
			continue
		}

		// The view's offers agree with what ApplyTable does.
		_, _, err := engine.ApplyTable(state, p, engine.TakeSeatBack{})
		if (err == nil) != gv.CanTakeSeatBack {
			t.Fatalf("player %d: CanTakeSeatBack = %v but TakeSeatBack gave %v", p, gv.CanTakeSeatBack, err)
		}
		next, _, err := engine.ApplyTable(state, p, engine.Leave{StandIn: lcStandIn(p)})
		if (err == nil) != (playing && progress) {
			t.Fatalf("player %d: Leave gave %v, playing = %v", p, err, playing)
		}
		if ends := err == nil && next.Phase() == engine.PhaseAbandoned; ends != gv.LeaveEndsGame {
			t.Fatalf("player %d: LeaveEndsGame = %v but Leave gave phase %v, %v", p, gv.LeaveEndsGame, next, err)
		}
	}
}

// lcRefusedOver checks that a game that is over refuses every leave and
// return, with the phase it is in.
func lcRefusedOver(t lsT, state engine.State) {
	t.Helper()
	if _, ok := engine.ToAct(state); ok {
		t.Fatalf("a game that is over has a seat to act")
	}
	for p := engine.PlayerID(1); p <= 5; p++ {
		for _, a := range []engine.TableAction{engine.Leave{StandIn: lcStandIn(p)}, engine.TakeSeatBack{}} {
			err := lsRefused(t, state, p, a)
			if e, ok := errors.AsType[engine.GameOverError](err); !ok || e.Phase != state.Phase() {
				t.Fatalf("player %d, %#v on a game in phase %v gave %v", p, a, state.Phase(), err)
			}
		}
	}
}

// Over random games in which players leave and return between moves, the
// lifecycle holds after every step. One case in four plays a whole game, which
// is slow; the others make a short run with many leaves and returns. A run
// may now and then play no whole game; the runs before and after it do.
func TestLifecycleSpecPropertyLeaveAndReturn(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(rt *rapid.T) {
		full := rapid.IntRange(0, 3).Draw(rt, "one case in four plays a game") == 0
		cardWeight, maxSteps := 3, 60
		if full {
			cardWeight, maxSteps = 8, 5000
		}
		rng := rand.New(rand.NewPCG(rapid.Uint64().Draw(rt, "pick seed 1"), rapid.Uint64().Draw(rt, "pick seed 2")))
		state := lcGame(rt)
		m := &lcModel{away: map[engine.PlayerID]bool{}, host: 1}
		lcCheckAll(rt, state, m)

		for step := 0; step < maxSteps && lcInProgress(state); step++ {
			k := rapid.IntRange(0, 9).Draw(rt, "operation")
			if k < cardWeight {
				seat, ok := engine.ToAct(state)
				legal := engine.LegalActions(state)
				if !ok || len(legal) == 0 {
					rt.Fatalf("no move due in %T", state)
				}
				action := pick(rng, state, legal)
				next, _, err := engine.Apply(state, seat, action)
				if err != nil {
					rt.Fatalf("seat %d, legal %#v refused: %v", seat, action, err)
				}
				state = next
				if full && step%25 != 0 && lcInProgress(state) {
					continue
				}
			} else {
				p := engine.PlayerID(rapid.IntRange(1, 5).Draw(rt, "player"))
				if (k-cardWeight)%2 == 0 {
					state = lcTryLeave(rt, state, m, p)
				} else {
					state = lcTryReturn(rt, state, m, p)
				}
			}
			lcCheckAll(rt, state, m)
			if m.over {
				lcRefusedOver(rt, state)
				return
			}
		}
		lcCheckAll(rt, state, m)
		if state.Phase() == engine.PhaseFinished {
			lcRefusedOver(rt, state)
		}
	})
}

func lcTryLeave(t lsT, state engine.State, m *lcModel, p engine.PlayerID) engine.State {
	t.Helper()
	next, events, err := engine.ApplyTable(state, p, engine.Leave{StandIn: lcStandIn(p)})
	if p > 4 || m.away[p] {
		if err == nil || !isRuleError(err) || next != nil || events != nil {
			t.Fatalf("player %d (not playing) leaving gave %v, %v, %v", p, next, events, err)
		}
		if _, ok := errors.AsType[engine.NotSeatedError](err); p > 4 && !ok {
			t.Fatalf("a stranger leaving gave %T", err)
		}
		return state
	}
	if err != nil {
		t.Fatalf("player %d leaving: %v", p, err)
	}
	if !lsHas(events, engine.PlayerLeft{Player: p, Seat: engine.Seat(p - 1)}) {
		t.Fatalf("events %v lack PlayerLeft for player %d", events, p)
	}
	oldHost := m.host
	m.away[p] = true
	playing := m.playing()
	if len(playing) == 0 {
		m.over = true
		ab, ok := next.(engine.Abandoned)
		if !ok || !lsHas(events, engine.GameAbandoned{}) {
			t.Fatalf("the last human left and the game is %T, events %v", next, events)
		}
		before, _ := lcGameOf(state)
		if !reflect.DeepEqual(ab.Completed, before.Completed) {
			t.Fatalf("abandoning changed the completed rounds")
		}
		return next
	}
	if lsHas(events, engine.GameAbandoned{}) || next.Phase() != state.Phase() {
		t.Fatalf("player %d left with humans still playing: phase %v, events %v", p, next.Phase(), events)
	}
	h, changed := lcHostChanged(events)
	if p == oldHost {
		m.host = playing[0]
		if !changed || h.Host != m.host {
			t.Fatalf("the host left: events %v, want the role to pass to player %d", events, m.host)
		}
	} else if changed {
		t.Fatalf("a non-host left but events %v change the host", events)
	}
	if !reflect.DeepEqual(lcSansTable(next), lcSansTable(state)) {
		t.Fatalf("player %d leaving changed more than the seating", p)
	}
	return next
}

func lcTryReturn(t lsT, state engine.State, m *lcModel, p engine.PlayerID) engine.State {
	t.Helper()
	next, events, err := engine.ApplyTable(state, p, engine.TakeSeatBack{})
	if p > 4 || !m.away[p] {
		if err == nil || !isRuleError(err) || next != nil || events != nil {
			t.Fatalf("player %d (not away) returning gave %v, %v, %v", p, next, events, err)
		}
		if p > 4 {
			if _, ok := errors.AsType[engine.NoSeatToTakeBackError](err); !ok {
				t.Fatalf("a stranger returning gave %T", err)
			}
		} else if _, ok := errors.AsType[engine.AlreadySeatedError](err); !ok {
			t.Fatalf("a seated player returning gave %T", err)
		}
		return state
	}
	if err != nil {
		t.Fatalf("player %d returning: %v", p, err)
	}
	if !lsHas(events, engine.PlayerReturned{Player: p, Seat: engine.Seat(p - 1)}) {
		t.Fatalf("events %v lack PlayerReturned for player %d", events, p)
	}
	if _, changed := lcHostChanged(events); changed {
		t.Fatalf("a return changed the host: %v", events)
	}
	m.away[p] = false
	if !reflect.DeepEqual(lcSansTable(next), lcSansTable(state)) {
		t.Fatalf("player %d returning changed more than the seating", p)
	}
	return next
}
