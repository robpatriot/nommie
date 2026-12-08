package engine

import (
	"errors"
	"reflect"
	"testing"
)

// A call that is malformed is a fault in the caller. It must not come back as
// a RuleError, which would be reported to a player as a refused change.
func TestMalformedTableCallsAreFaults(t *testing.T) {
	pregame, err := NewPregame(pinnedSeed(), 7)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name   string
		state  State
		player PlayerID
		action TableAction
	}{
		{"nil state", nil, 7, Join{}},
		{"nil action", pregame, 7, nil},
		{"pointer to an action", pregame, 7, &Leave{}},
		{"player id zero", pregame, 0, Join{}},
		{"negative player id", pregame, -3, Join{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			next, events, err := ApplyTable(tt.state, tt.player, tt.action)
			if err == nil || next != nil || events != nil {
				t.Fatalf("ApplyTable = %v, %v, %v; want only an error", next, events, err)
			}
			if _, isRule := errors.AsType[RuleError](err); isRule {
				t.Errorf("error %v is a RuleError", err)
			}
		})
	}

	for _, host := range []PlayerID{0, -1} {
		if _, err := NewPregame(pinnedSeed(), host); err == nil {
			t.Errorf("NewPregame accepted player id %d", host)
		}
	}
	if _, ok := SeatOf(nil, 7); ok {
		t.Error("a player has a seat in a nil state")
	}
}

func TestStartWithoutPregameNeedsEverySeatOccupied(t *testing.T) {
	seats := aiTable()
	seats[2] = nil
	if _, _, err := StartWithoutPregame(pinnedSeed(), seats); err == nil {
		t.Error("StartWithoutPregame accepted a free seat")
	}
	start, _, err := StartWithoutPregame(pinnedSeed(), aiTable())
	if err != nil {
		t.Fatal(err)
	}
	if start.Seats != aiTable() || start.Host != 0 {
		t.Errorf("StartWithoutPregame gave seats %v and host %d", start.Seats, start.Host)
	}
}

// ApplyTable returns a new state and leaves the one it was given as it was.
func TestApplyTableLeavesItsInputUnchanged(t *testing.T) {
	pregame, _ := NewPregame(pinnedSeed(), 7)
	var state State = pregame
	steps := []struct {
		player PlayerID
		action TableAction
	}{
		{8, Join{}},
		{7, AddAI{AI: AI{Personality: "a", Difficulty: "b"}}},
		{8, SetReady{Ready: true}},
		{7, ChangeAI{Seat: 2, AI: AI{Personality: "c", Difficulty: "b"}}},
		{7, AddAI{}},
		{9, TakeAISeat{}},
		{7, RemovePlayer{Player: 8}},
		{7, RemoveAI{Seat: 3}},
		{7, Leave{}},
	}
	for i, step := range steps {
		before := state
		next, _, err := ApplyTable(state, step.player, step.action)
		if err != nil {
			t.Fatalf("step %d (%#v): %v", i, step.action, err)
		}
		if !reflect.DeepEqual(state, before) {
			t.Fatalf("step %d (%#v) changed the state it was given", i, step.action)
		}
		if reflect.DeepEqual(next, state) {
			t.Fatalf("step %d (%#v) changed nothing", i, step.action)
		}
		state = next
	}
}

// The seating and host chosen in the pregame stay with the game through every
// round to the end.
func TestSeatingAndHostLastTheWholeGame(t *testing.T) {
	seats := [Seats]Occupant{Human{Player: 7, Joined: 1}, AI{Personality: "a", Difficulty: "b"}, Human{Player: 9, Joined: 2}, AI{Personality: "c", Difficulty: "d"}}
	var state State = Pregame{Seed: pinnedSeed(), Host: 7, Seats: seats, Ready: [Seats]bool{true, false, true, false}}
	state, _, err := ApplyTable(state, 7, StartGame{})
	if err != nil {
		t.Fatal(err)
	}
	finished, _ := playOut(t, state)
	if finished.Seats != seats || finished.Host != 7 {
		t.Errorf("finished game has seats %v and host %d", finished.Seats, finished.Host)
	}
	if seat, ok := SeatOf(finished, 9); !ok || seat != 2 {
		t.Errorf("SeatOf(player 9) = %d, %v; want seat 2", seat, ok)
	}
}

// Once its last human has left, an unstarted game is closed for good: nobody
// may sit down at a table that has no host, and nothing else may be done to it.
func TestAnEmptyPregameIsClosed(t *testing.T) {
	pregame, _ := NewPregame(pinnedSeed(), 7)
	state, _, err := ApplyTable(pregame, 7, AddAI{})
	if err != nil {
		t.Fatal(err)
	}
	state, _, err = ApplyTable(state, 7, Leave{})
	if err != nil {
		t.Fatal(err)
	}
	closed := state.(Pregame)
	if !closed.Empty() || closed.Host != 0 {
		t.Fatalf("after the last human left: Empty = %v, host = %d", closed.Empty(), closed.Host)
	}

	actions := []TableAction{
		Join{}, TakeAISeat{}, Leave{}, SetReady{Ready: true}, AddAI{},
		RemoveAI{Seat: 1}, ChangeAI{Seat: 1}, RemovePlayer{Player: 8}, StartGame{},
	}
	for _, player := range []PlayerID{7, 8} {
		for _, action := range actions {
			next, events, err := ApplyTable(closed, player, action)
			if _, ok := errors.AsType[PregameClosedError](err); !ok || next != nil || events != nil {
				t.Errorf("player %d, %#v: got %v, %v, %v; want PregameClosedError", player, action, next, events, err)
			}
		}
	}
	if got := ViewFor(closed, Spectator()).(PregameView).Join; got != JoinClosed {
		t.Errorf("a closed game offers join option %d, want JoinClosed", got)
	}
}

// Asking for the ready flag a player already has is not an event.
func TestSettingTheSameReadyFlagAgainIsNotAnEvent(t *testing.T) {
	pregame, _ := NewPregame(pinnedSeed(), 7)
	ready, events, err := ApplyTable(pregame, 7, SetReady{Ready: true})
	if err != nil || len(events) != 1 {
		t.Fatalf("first SetReady: events %v, error %v", events, err)
	}
	again, events, err := ApplyTable(ready, 7, SetReady{Ready: true})
	if err != nil || events != nil || !reflect.DeepEqual(again, ready) {
		t.Errorf("second SetReady: state changed = %v, events %v, error %v",
			!reflect.DeepEqual(again, ready), events, err)
	}
	if _, events, _ := ApplyTable(pregame, 7, SetReady{Ready: false}); events != nil {
		t.Errorf("SetReady(false) on a player who is not ready gave events %v", events)
	}
}

// Only leaving a started game gives an AI seat an original human. A caller
// that supplies one itself has made a mistake, which must not seat an AI that
// some player could then "take back".
func TestAnActionCannotSupplyAnOriginalHuman(t *testing.T) {
	pregame, _ := NewPregame(pinnedSeed(), 7)
	withAI, _, err := ApplyTable(pregame, 7, AddAI{})
	if err != nil {
		t.Fatal(err)
	}
	planted := AI{Original: Human{Player: 8, Joined: 5}}
	for _, action := range []TableAction{
		AddAI{AI: planted},
		ChangeAI{Seat: 1, AI: planted},
		Leave{StandIn: planted},
	} {
		next, events, err := ApplyTable(withAI, 7, action)
		if err == nil || next != nil || events != nil {
			t.Fatalf("%#v: got %v, %v, %v; want only an error", action, next, events, err)
		}
		if _, isRule := errors.AsType[RuleError](err); isRule {
			t.Errorf("%#v: error %v is a RuleError", action, err)
		}
	}
}

// Leaving and returning give new states and leave the old ones as they were.
func TestTableChangesInAStartedGameLeaveTheirInputUnchanged(t *testing.T) {
	seats := [Seats]Occupant{Human{Player: 7, Joined: 1}, AI{}, Human{Player: 9, Joined: 2}, AI{}}
	start, _, err := StartWithoutPregame(pinnedSeed(), seats)
	if err != nil {
		t.Fatal(err)
	}
	var state State = start
	for i, step := range []struct {
		player PlayerID
		action TableAction
	}{
		{7, Leave{StandIn: AI{Personality: "a", Difficulty: "b"}}},
		{7, TakeSeatBack{}},
		{9, Leave{}},
		{7, Leave{}},
	} {
		before := deepCopy(state)
		next, _, err := ApplyTable(state, step.player, step.action)
		if err != nil {
			t.Fatalf("step %d (%#v): %v", i, step.action, err)
		}
		if !reflect.DeepEqual(state, before) {
			t.Fatalf("step %d (%#v) changed the state it was given", i, step.action)
		}
		state = next
	}
	if _, ok := state.(Abandoned); !ok {
		t.Errorf("after every human left the state is %T", state)
	}
}

// A viewer cannot claim a seat by saying they left it: the table decides.
func TestAwayViewerIsCheckedAgainstTheTable(t *testing.T) {
	start, _, _ := StartWithoutPregame(pinnedSeed(), [Seats]Occupant{Human{Player: 7, Joined: 1}, AI{}, AI{}, AI{}})
	forged := Viewer{seat: 1, away: true}
	v := ViewFor(start, forged).(BiddingView)
	if v.CanTakeSeatBack || len(v.Hand) != 0 {
		t.Errorf("a forged away viewer is offered the seat (%v) or shown a hand (%v)", v.CanTakeSeatBack, v.Hand)
	}
	if got := ViewerFor(nil, 7); got != Spectator() {
		t.Errorf("ViewerFor(nil) = %+v", got)
	}
}
