package engine_test

import (
	"reflect"
	"testing"

	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/engine"
)

// Tests of one invariant: an accepted call returns events exactly when it
// changed the state, because the caller stores a change only when there are
// events. A refused call returns no state and no events.

// neCheck checks the invariant for one call, given the state passed in, what
// came back and the error.
func neCheck(t lsT, call string, before, after engine.State, events []engine.Event, err error) {
	t.Helper()
	if err != nil {
		if after != nil || len(events) != 0 {
			t.Fatalf("%s: refused but returned state %#v and events %#v", call, after, events)
		}
		return
	}
	same := reflect.DeepEqual(before, after)
	if same && len(events) != 0 {
		t.Fatalf("%s: state unchanged but events %#v", call, events)
	}
	if !same && len(events) == 0 {
		t.Fatalf("%s: state changed with no events\nbefore %#v\nafter  %#v", call, before, after)
	}
}

func neTable(t lsT, s engine.State, player engine.PlayerID, a engine.TableAction) engine.State {
	t.Helper()
	next, events, err := engine.ApplyTable(s, player, a)
	neCheck(t, "ApplyTable", s, next, events, err)
	if err != nil {
		return s
	}
	return next
}

func neMove(t lsT, s engine.State, seat engine.Seat, a engine.Action) engine.State {
	t.Helper()
	next, events, err := engine.Apply(s, seat, a)
	neCheck(t, "Apply", s, next, events, err)
	if err != nil {
		return s
	}
	return next
}

func neDrawTable(t *rapid.T, label string) (engine.PlayerID, engine.TableAction) {
	player := engine.PlayerID(rapid.IntRange(0, 6).Draw(t, label+"player"))
	seat := engine.Seat(rapid.IntRange(0, 4).Draw(t, label+"seat"))
	ai := lsAI(
		rapid.SampledFrom([]string{"", "a", "b"}).Draw(t, label+"personality"),
		rapid.SampledFrom([]string{"", "x", "y"}).Draw(t, label+"difficulty"),
	)
	action := rapid.SampledFrom([]engine.TableAction{
		engine.Join{},
		engine.TakeAISeat{},
		engine.Leave{StandIn: ai},
		engine.TakeSeatBack{},
		engine.SetReady{Ready: true},
		engine.SetReady{Ready: false},
		engine.AddAI{AI: ai},
		engine.RemoveAI{Seat: seat},
		engine.ChangeAI{Seat: seat, AI: ai},
		engine.RemovePlayer{Player: engine.PlayerID(rapid.IntRange(0, 6).Draw(t, label+"target"))},
		engine.StartGame{},
	}).Draw(t, label+"action")
	return player, action
}

// neStep makes one generated call on s: a table action, a legal move by the
// seat to act, or a move by any seat that is probably refused.
func neStep(t *rapid.T, s engine.State, i int) engine.State {
	label := "step" + string(rune('A'+i%26)) + "_"
	switch rapid.IntRange(0, 5).Draw(t, label+"kind") {
	case 0, 1, 2:
		player, action := neDrawTable(t, label)
		return neTable(t, s, player, action)
	case 3, 4:
		if seat, ok := engine.ToAct(s); ok {
			if legal := engine.LegalActions(s); len(legal) > 0 {
				a := rapid.SampledFrom(legal).Draw(t, label+"legal")
				return neMove(t, s, seat, a)
			}
		}
		return s
	default:
		seat := engine.Seat(rapid.IntRange(0, 4).Draw(t, label+"anyseat"))
		a := rapid.SampledFrom([]engine.Action{
			engine.Bid{Tricks: rapid.IntRange(-1, 14).Draw(t, label+"bid")},
			engine.ChooseTrump{Trump: engine.Trump(rapid.IntRange(0, 6).Draw(t, label+"trump"))},
			engine.PlayCard{Card: engine.Card{
				Rank: engine.Rank(rapid.IntRange(0, 15).Draw(t, label+"rank")),
				Suit: engine.Suit(rapid.IntRange(0, 5).Draw(t, label+"suit")),
			}},
		}).Draw(t, label+"action")
		return neMove(t, s, seat, a)
	}
}

func TestNoEventsPregameSequences(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		var s engine.State = lsNew(t, 1)
		for i := range rapid.IntRange(1, 60).Draw(t, "steps") {
			s = neStep(t, s, i)
		}
	})
}

// An unstarted game that fills up and is ready, so that StartGame and the moves
// of a started game are reached.
func TestNoEventsStartedGameSequences(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		s := lcGame(t)
		for i := range rapid.IntRange(1, 80).Draw(t, "steps") {
			s = neStep(t, s, i)
		}
	})
}

func TestNoEventsFullPregameSequences(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		l := lsJoin(t, lsNew(t, 1), 2, 3, 4)
		var s engine.State = l
		for i := range rapid.IntRange(1, 60).Draw(t, "steps") {
			s = neStep(t, s, i)
		}
	})
}

func TestNoEventsSetReadyToCurrentValue(t *testing.T) {
	t.Parallel()
	l := lsNew(t, 1)
	// Not ready at the start: setting false changes nothing.
	next, events, err := engine.ApplyTable(l, 1, engine.SetReady{Ready: false})
	if err != nil {
		t.Fatalf("SetReady false: %v", err)
	}
	if len(events) != 0 || !reflect.DeepEqual(next, engine.State(l)) {
		t.Errorf("SetReady false on a not-ready player: events %#v, state changed %v", events, !reflect.DeepEqual(next, engine.State(l)))
	}

	ready, events := lsDo(t, l, 1, engine.SetReady{Ready: true})
	if len(events) == 0 || reflect.DeepEqual(ready, l) {
		t.Errorf("SetReady true: events %#v, state %#v", events, ready)
	}
	next, events, err = engine.ApplyTable(ready, 1, engine.SetReady{Ready: true})
	if err != nil {
		t.Fatalf("second SetReady true: %v", err)
	}
	if len(events) != 0 || !reflect.DeepEqual(next, engine.State(ready)) {
		t.Errorf("SetReady true on a ready player: events %#v", events)
	}

	unready, events := lsDo(t, ready, 1, engine.SetReady{Ready: false})
	if len(events) == 0 || reflect.DeepEqual(unready, ready) {
		t.Errorf("SetReady false on a ready player: events %#v", events)
	}
}

func TestNoEventsChangeAIToCurrentLabels(t *testing.T) {
	t.Parallel()
	ai := lsAI("bold", "hard")
	l, _ := lsDo(t, lsNew(t, 1), 1, engine.AddAI{AI: ai})
	next, events, err := engine.ApplyTable(l, 1, engine.ChangeAI{Seat: 1, AI: ai})
	if err != nil {
		t.Fatalf("ChangeAI to the same labels: %v", err)
	}
	if len(events) != 0 || !reflect.DeepEqual(next, engine.State(l)) {
		t.Errorf("ChangeAI to the same labels: events %#v", events)
	}

	for _, other := range []engine.AI{lsAI("bold", "easy"), lsAI("careful", "hard")} {
		changed, events := lsDo(t, l, 1, engine.ChangeAI{Seat: 1, AI: other})
		if len(events) == 0 || reflect.DeepEqual(changed, l) {
			t.Errorf("ChangeAI to %#v: events %#v", other, events)
		}
	}
}

func TestNoEventsCardGameMovesChangeState(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		s := lcGame(t)
		for i := range rapid.IntRange(1, 120).Draw(t, "moves") {
			seat, ok := engine.ToAct(s)
			if !ok {
				return
			}
			a := rapid.SampledFrom(engine.LegalActions(s)).Draw(t, "legal"+string(rune('A'+i%26)))
			next, events, err := engine.Apply(s, seat, a)
			if err != nil {
				t.Fatalf("legal %#v by seat %d refused: %v", a, seat, err)
			}
			if len(events) == 0 || reflect.DeepEqual(next, s) {
				t.Fatalf("legal %#v by seat %d changed nothing: events %#v", a, seat, events)
			}
			s = next
		}
	})
}
