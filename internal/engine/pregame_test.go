package engine

import (
	"errors"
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
