package ai_test

import (
	"reflect"
	"slices"
	"testing"

	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/ai"
	"github.com/robpatriot/nommie/internal/engine"
)

func labelled(personality, difficulty string) [engine.Seats]engine.Occupant {
	var seats [engine.Seats]engine.Occupant
	for i := range seats {
		seats[i] = engine.AI{Personality: personality, Difficulty: difficulty}
	}
	return seats
}

func TestReckonerLabelSeatsTheReckonerPlayer(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		states := playQuiet(t, seedGen().Draw(t, "seed"), labelled(ai.Reckoner, ai.Strong))
		state := states[rapid.IntRange(0, len(states)-2).Draw(t, "step")]
		got, err1 := ai.TakeTurn(state)
		want, err2 := ai.TakeTurnWith(state, reckonerPlayers())
		if err1 != nil || err2 != nil {
			t.Fatalf("errors: %v, %v", err1, err2)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatal("a reckoner-labelled seat moved differently from reckoner.New(reckoner.DefaultSettings())")
		}
	})
}

// Criterion 5.
func TestUnknownLabelPlaysAsReckoner(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		seed := seedGen().Draw(t, "seed")
		// The two seatings differ only in their labels, so the quiet games
		// reach the same positions.
		known := playQuiet(t, seed, labelled(ai.Reckoner, ai.Strong))
		unknown := playQuiet(t, seed, labelled("nonsense", "nonsense"))
		step := rapid.IntRange(0, len(known)-2).Draw(t, "step")
		a, err1 := ai.TakeTurn(known[step])
		b, err2 := ai.TakeTurn(unknown[step])
		if err1 != nil || err2 != nil {
			t.Fatalf("errors: %v, %v", err1, err2)
		}
		if !reflect.DeepEqual(a.Events, b.Events) {
			t.Fatal("unknown label made a different move from reckoner")
		}
	})
}

// Criterion 1.
func TestPersonalitiesOrder(t *testing.T) {
	t.Parallel()
	got := ai.Personalities()
	want := []string{"reckoner", "strategist", "tactician", "heuristic", "random"}
	if !slices.Equal(got, want) {
		t.Fatalf("Personalities = %v, want %v", got, want)
	}
}

// Criterion 2.
func TestOffersByPersonality(t *testing.T) {
	t.Parallel()
	want := map[[2]string]bool{
		{"reckoner", "strong"}:     true,
		{"reckoner", "medium"}:     false,
		{"reckoner", "weak"}:       false,
		{"strategist", "strong"}:   true,
		{"strategist", "medium"}:   false,
		{"strategist", "weak"}:     false,
		{"strategist", ""}:         false,
		{"strategist", "nonsense"}: false,
		{"strategist", "Strong"}:   false,
		{"strategist", "strong "}:  false,
		{"strong", "strategist"}:   false,
		{"tactician", "strong"}:    true,
		{"tactician", "medium"}:    false,
		{"tactician", "weak"}:      false,
		{"tactician", ""}:          false,
		{"tactician", "nonsense"}:  false,
		{"strong", "tactician"}:    false,
		{"heuristic", "strong"}:    true,
		{"heuristic", "medium"}:    false,
		{"heuristic", "weak"}:      false,
		{"heuristic", ""}:          false,
		{"heuristic", "nonsense"}:  false,
		{"heuristic", "Strong"}:    false,
		{"heuristic", "strong "}:   false,
		{"strong", "heuristic"}:    false,
		{"random", "strong"}:       true,
		{"random", "medium"}:       true,
		{"random", "weak"}:         true,
		{"strong", "random"}:       false,
		{"strong", "reckoner"}:     false,
		{"", ""}:                   false,
		{"reckoner", ""}:           false,
		{"", "strong"}:             false,
		{"nonsense", "strong"}:     false,
	}
	for pair, ok := range want {
		if got := ai.Offers(pair[0], pair[1]); got != ok {
			t.Errorf("Offers(%q, %q) = %v, want %v", pair[0], pair[1], got, ok)
		}
	}
}

// Criterion 3.
func TestDefaultIsStrongReckoner(t *testing.T) {
	t.Parallel()
	d := ai.Default()
	if d.Personality != "reckoner" || d.Difficulty != "strong" {
		t.Fatalf("Default = %q/%q, want reckoner/strong", d.Personality, d.Difficulty)
	}
	if d.Original != (engine.Human{}) {
		t.Fatalf("Original = %+v, want zero", d.Original)
	}
	if !ai.Offers(d.Personality, d.Difficulty) {
		t.Fatal("Default is not offered")
	}
}
