package engine_test

import (
	"reflect"
	"testing"

	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/engine"
)

func nameTestSeed() engine.Seed {
	var s engine.Seed
	for i := range s {
		s[i] = byte(i*7 + 3)
	}
	return s
}

func apply(t testing.TB, state engine.State, player engine.PlayerID, action engine.TableAction) (engine.State, []engine.Event) {
	t.Helper()
	next, events, err := engine.ApplyTable(state, player, action)
	if err != nil {
		t.Fatalf("player %d: %#v refused: %v", player, action, err)
	}
	return next, events
}

// seatsOf returns the seating of a game that is in its pregame or in its first
// bidding, which are the only states these tests reach.
func seatsOf(state engine.State) [engine.Seats]engine.Occupant {
	switch s := state.(type) {
	case engine.Pregame:
		return s.Seats
	case engine.Bidding:
		return s.Seats
	case engine.TrumpSelection, engine.Playing, engine.Finished, engine.Abandoned:
	}
	panic("seatsOf: a state the tests do not reach")
}

func ai(state engine.State, seat int) engine.AI {
	return seatsOf(state)[seat].(engine.AI)
}

// pregameWithAIs seats host 7 in seat 0 and AI players named "Ada", "HAL" and
// "Zen" in seats 1 to 3.
func pregameWithAIs(t testing.TB) engine.Pregame {
	t.Helper()
	pregame, err := engine.NewPregame(nameTestSeed(), 7)
	if err != nil {
		t.Fatal(err)
	}
	var state engine.State = pregame
	for _, name := range []string{"Ada", "HAL", "Zen"} {
		state, _ = apply(t, state, 7, engine.AddAI{AI: engine.AI{Personality: "p", Difficulty: "d", Name: name}})
	}
	return state.(engine.Pregame)
}

// Criterion 5, at the engine: the name the caller gave stays on the seat.
func TestAddAISeatsTheAIWithItsName(t *testing.T) {
	t.Parallel()
	state := pregameWithAIs(t)
	for seat, want := range map[int]string{1: "Ada", 2: "HAL", 3: "Zen"} {
		if got := ai(state, seat).Name; got != want {
			t.Errorf("seat %d is named %q, want %q", seat, got, want)
		}
	}
}

// Criterion 6.
func TestChangeAIKeepsTheSeatsName(t *testing.T) {
	t.Parallel()
	state := pregameWithAIs(t)
	after, events := apply(t, state, 7, engine.ChangeAI{Seat: 2, AI: engine.AI{Personality: "q", Difficulty: "e", Name: "Other"}})
	if len(events) != 1 {
		t.Fatalf("changing the personality gave %d events, want 1", len(events))
	}
	got := ai(after, 2)
	if got.Name != "HAL" || got.Personality != "q" || got.Difficulty != "e" {
		t.Errorf("seat 2 is %+v after a change, want personality q, difficulty e, name HAL", got)
	}
	// The other seats are as they were.
	for _, seat := range []int{1, 3} {
		if !reflect.DeepEqual(ai(after, seat), ai(state, seat)) {
			t.Errorf("seat %d changed with seat 2", seat)
		}
	}
}

// Criterion 6: the same labels again is no change, whatever name the action
// carries, since the name is the seat's and not the action's.
func TestChangeAIToTheSameLabelsIsNoChange(t *testing.T) {
	t.Parallel()
	state := pregameWithAIs(t)
	for _, carried := range []string{"", "HAL", "Someone else"} {
		after, events := apply(t, state, 7, engine.ChangeAI{Seat: 2, AI: engine.AI{Personality: "p", Difficulty: "d", Name: carried}})
		if len(events) != 0 {
			t.Errorf("the same labels with name %q gave events %v", carried, events)
		}
		if !reflect.DeepEqual(after, engine.State(state)) {
			t.Errorf("the same labels with name %q changed the game", carried)
		}
	}
}

func TestChangeAIKeepsTheNameWhateverLabelsAreGiven(t *testing.T) {
	t.Parallel()
	state := pregameWithAIs(t)
	rapid.Check(t, func(t *rapid.T) {
		seat := rapid.IntRange(1, 3).Draw(t, "seat")
		change := engine.AI{
			Personality: rapid.StringMatching(`[a-z]{1,4}`).Draw(t, "personality"),
			Difficulty:  rapid.StringMatching(`[a-z]{1,4}`).Draw(t, "difficulty"),
			Name:        rapid.StringMatching(`[A-Za-z]{0,6}`).Draw(t, "name"),
		}
		after, _, err := engine.ApplyTable(state, 7, engine.ChangeAI{Seat: engine.Seat(seat), AI: change})
		if err != nil {
			t.Fatal(err)
		}
		if got, want := ai(after, seat).Name, ai(state, seat).Name; got != want {
			t.Fatalf("seat %d was named %q and is named %q after a change", seat, want, got)
		}
	})
}

// Criterion 7, at the engine: an emptied seat keeps nothing, so the name on
// the next AddAI is the one given.
func TestAddAIAfterRemoveAIUsesTheNewName(t *testing.T) {
	t.Parallel()
	state := pregameWithAIs(t)
	var after engine.State = state
	after, _ = apply(t, after, 7, engine.RemoveAI{Seat: 2})
	after, _ = apply(t, after, 7, engine.AddAI{AI: engine.AI{Personality: "p", Difficulty: "d", Name: "Orac"}})
	if got := ai(after, 2).Name; got != "Orac" {
		t.Errorf("the seat is named %q, want Orac", got)
	}
}

// startedGame returns a started game: host 7 in seat 0, a second human in seat
// 1, and AI players named "Ada" and "HAL" in seats 2 and 3.
func startedGame(t testing.TB) engine.State {
	t.Helper()
	pregame, err := engine.NewPregame(nameTestSeed(), 7)
	if err != nil {
		t.Fatal(err)
	}
	var state engine.State = pregame
	state, _ = apply(t, state, 8, engine.Join{})
	state, _ = apply(t, state, 7, engine.AddAI{AI: engine.AI{Personality: "p", Difficulty: "d", Name: "Ada"}})
	state, _ = apply(t, state, 7, engine.AddAI{AI: engine.AI{Personality: "q", Difficulty: "d", Name: "HAL"}})
	state, _ = apply(t, state, 7, engine.SetReady{Ready: true})
	state, _ = apply(t, state, 8, engine.SetReady{Ready: true})
	var start engine.StartGame
	start.Versions[2] = engine.AIVersion{Major: 1, Minor: 2}
	start.Versions[3] = engine.AIVersion{Major: 3, Minor: 4}
	state, _ = apply(t, state, 7, start)
	return state
}

// Criterion 10.
func TestStartGameLeavesEveryAISeatsName(t *testing.T) {
	t.Parallel()
	state := startedGame(t)
	if got := ai(state, 2); got.Name != "Ada" || got.Version != (engine.AIVersion{Major: 1, Minor: 2}) {
		t.Errorf("seat 2 is %+v after the start, want name Ada", got)
	}
	if got := ai(state, 3); got.Name != "HAL" || got.Version != (engine.AIVersion{Major: 3, Minor: 4}) {
		t.Errorf("seat 3 is %+v after the start, want name HAL", got)
	}
}

// Criterion 8, at the engine: the stand-in carries the name it was given and
// names the leaver as its original, and the leaver takes the seat back.
func TestAStandInCarriesItsNameAndTheSeatCanBeTakenBack(t *testing.T) {
	t.Parallel()
	state := startedGame(t)
	leaver := seatsOf(state)[1].(engine.Human)

	left, _ := apply(t, state, 8, engine.Leave{StandIn: engine.AI{Personality: "p", Difficulty: "d", Name: "Orac"}})
	got := ai(left, 1)
	if got.Name != "Orac" {
		t.Errorf("the stand-in is named %q, want Orac", got.Name)
	}
	if got.Original != leaver {
		t.Errorf("the stand-in's original is %+v, want %+v", got.Original, leaver)
	}
	for seat, want := range map[int]string{2: "Ada", 3: "HAL"} {
		if name := ai(left, seat).Name; name != want {
			t.Errorf("seat %d is named %q after the leave, want %q", seat, name, want)
		}
	}

	back, _ := apply(t, left, 8, engine.TakeSeatBack{})
	if human, ok := seatsOf(back)[1].(engine.Human); !ok || human != leaver {
		t.Errorf("seat 1 is %+v after taking it back, want %+v", seatsOf(back)[1], leaver)
	}
}

// Criterion 9, at the engine: leaving an unstarted game frees the seat.
func TestLeavingAnUnstartedGameFreesTheSeat(t *testing.T) {
	t.Parallel()
	pregame, err := engine.NewPregame(nameTestSeed(), 7)
	if err != nil {
		t.Fatal(err)
	}
	var state engine.State = pregame
	state, _ = apply(t, state, 8, engine.Join{})
	state, _ = apply(t, state, 8, engine.Leave{StandIn: engine.AI{Personality: "p", Difficulty: "d", Name: "Orac"}})
	if seat := seatsOf(state)[1]; seat != nil {
		t.Errorf("seat 1 holds %+v after its player left an unstarted game, want it free", seat)
	}
}
