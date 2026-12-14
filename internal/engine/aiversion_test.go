package engine_test

import (
	"slices"
	"testing"

	"github.com/robpatriot/nommie/internal/engine"
)

const versionHost engine.PlayerID = 11

// versionTable returns a pregame of the host in seat 0 and AI players in the
// other three, all ready, with the AI labels given.
func versionTable(t *testing.T, ais [3]engine.AI) engine.Pregame {
	t.Helper()
	var seed engine.Seed
	seed[0] = 9
	state, err := engine.NewPregame(seed, versionHost)
	if err != nil {
		t.Fatalf("new pregame: %v", err)
	}
	var current engine.State = state
	for _, a := range ais {
		current, _, err = engine.ApplyTable(current, versionHost, engine.AddAI{AI: a})
		if err != nil {
			t.Fatalf("adding %+v: %v", a, err)
		}
	}
	current, _, err = engine.ApplyTable(current, versionHost, engine.SetReady{Ready: true})
	if err != nil {
		t.Fatalf("setting ready: %v", err)
	}
	return current.(engine.Pregame)
}

func TestStartGameCopiesEachSeatsVersionOntoItsAI(t *testing.T) {
	ais := [3]engine.AI{
		{Personality: "a", Difficulty: "strong", Version: engine.AIVersion{Major: 1}},
		{Personality: "b", Difficulty: "medium", Version: engine.AIVersion{Major: 2, Minor: 3}},
		{Personality: "c", Difficulty: "weak", Version: engine.AIVersion{Major: 1}},
	}
	pregame := versionTable(t, ais)

	start := engine.StartGame{Versions: [engine.Seats]engine.AIVersion{
		{Major: 40, Minor: 41}, // the host's seat: ignored
		{Major: 5, Minor: 6},
		{Major: 7, Minor: 10},
		{Major: 8, Minor: 0},
	}}
	after, _, err := engine.ApplyTable(pregame, versionHost, start)
	if err != nil {
		t.Fatalf("starting: %v", err)
	}
	bidding, ok := after.(engine.Bidding)
	if !ok {
		t.Fatalf("the started game is a %T, want Bidding", after)
	}

	if bidding.Seats[0] != pregame.Seats[0] {
		t.Errorf("the human's seat is %+v, want %+v", bidding.Seats[0], pregame.Seats[0])
	}
	for i := 1; i < engine.Seats; i++ {
		got, ok := bidding.Seats[i].(engine.AI)
		if !ok {
			t.Fatalf("seat %d holds %T, want an AI", i, bidding.Seats[i])
		}
		want := ais[i-1]
		want.Version = start.Versions[i]
		if got != want {
			t.Errorf("seat %d is %+v, want %+v", i, got, want)
		}
	}
}

func TestStartGameLeavesTheHumanSeatAHumanWhateverVersionIsCarried(t *testing.T) {
	pregame := versionTable(t, [3]engine.AI{
		{Personality: "a", Difficulty: "strong"},
		{Personality: "a", Difficulty: "strong"},
		{Personality: "a", Difficulty: "strong"},
	})
	after, _, err := engine.ApplyTable(pregame, versionHost, engine.StartGame{
		Versions: [engine.Seats]engine.AIVersion{{}, {Major: 3}, {Major: 3}, {Major: 3}},
	})
	if err != nil {
		t.Fatal(err)
	}
	for i, occupant := range after.(engine.Bidding).Seats {
		if _, human := occupant.(engine.Human); human != (i == 0) {
			t.Errorf("seat %d holds %T", i, occupant)
		}
	}
}

func TestChangeAIWithTheSameLabelsAndVersionChangesNothing(t *testing.T) {
	ai := engine.AI{Personality: "a", Difficulty: "strong", Version: engine.AIVersion{Major: 1, Minor: 2}}
	pregame := versionTable(t, [3]engine.AI{ai, ai, ai})

	after, events, err := engine.ApplyTable(pregame, versionHost, engine.ChangeAI{Seat: 1, AI: ai})
	if err != nil {
		t.Fatalf("changing: %v", err)
	}
	if len(events) != 0 {
		t.Errorf("events %+v, want none", events)
	}
	got := after.(engine.Pregame)
	if got.Seats != pregame.Seats {
		t.Errorf("seats changed: %+v", got.Seats)
	}
}

func TestChangeAIToAnotherVersionChangesTheSeat(t *testing.T) {
	ai := engine.AI{Personality: "a", Difficulty: "strong", Version: engine.AIVersion{Major: 1, Minor: 2}}
	pregame := versionTable(t, [3]engine.AI{ai, ai, ai})

	for _, version := range []engine.AIVersion{{Major: 1, Minor: 3}, {Major: 2, Minor: 2}, {}} {
		changed := ai
		changed.Version = version
		after, events, err := engine.ApplyTable(pregame, versionHost, engine.ChangeAI{Seat: 2, AI: changed})
		if err != nil {
			t.Fatalf("changing to %+v: %v", version, err)
		}
		if !slices.Equal(events, []engine.Event{engine.AIChanged{}}) {
			t.Errorf("events for %+v are %+v, want one AIChanged", version, events)
		}
		if got := after.(engine.Pregame).Seats[2]; got != engine.Occupant(changed) {
			t.Errorf("seat 2 is %+v, want %+v", got, changed)
		}
	}
}
