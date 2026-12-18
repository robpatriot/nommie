package ai_test

import (
	"reflect"
	"testing"

	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/ai"
	"github.com/robpatriot/nommie/internal/engine"
)

const tactician = "tactician"

// Criterion 3.
func TestTacticianIsAtVersion1Point4AndOthersAreUnchanged(t *testing.T) {
	t.Parallel()
	want := map[string]engine.AIVersion{
		tactician:  {Major: 1, Minor: 4},
		strategist: {Major: 1, Minor: 3},
		"reckoner": {Major: 2, Minor: 0},
		"random":   {Major: 1, Minor: 0},
	}
	for label, v := range want {
		if got, ok := ai.Version(label); !ok || got != v {
			t.Errorf("Version(%q) = %+v, %v; want %+v", label, got, ok, v)
		}
	}
	d := ai.Default()
	if d.Personality != "reckoner" || d.Difficulty != ai.Strong {
		t.Errorf("Default = %q/%q, want reckoner/strong", d.Personality, d.Difficulty)
	}
}

// Criterion 2.
func TestTacticianIsOfferedAtStrongOnly(t *testing.T) {
	t.Parallel()
	if !ai.Offers(tactician, "strong") {
		t.Error(`Offers("tactician", "strong") = false`)
	}
	for _, d := range []string{"medium", "weak", "", "nonsense", "Strong", "strong "} {
		if ai.Offers(tactician, d) {
			t.Errorf("Offers(%q, %q) = true", tactician, d)
		}
	}
}

// Criterion 4: whole games finish after every round, with only legal moves.
func TestTacticianGamesAreCompleteAndLegal(t *testing.T) {
	t.Parallel()
	for _, seed := range fixedSeeds {
		states := play(t, start(t, seed, labelled(tactician, ai.Strong)), true)
		fin, ok := states[len(states)-1].(engine.Finished)
		if !ok {
			t.Fatalf("seed %v: last state is %T", seed[0], states[len(states)-1])
		}
		if len(fin.Completed) != engine.Rounds {
			t.Fatalf("seed %v: completed rounds = %d, want %d", seed[0], len(fin.Completed), engine.Rounds)
		}
	}
}

// Criterion 5.
func TestTacticianGamesReplayIdentically(t *testing.T) {
	t.Parallel()
	for _, seed := range fixedSeeds {
		a := playOut(t, start(t, seed, labelled(tactician, ai.Strong)))
		b := playOut(t, start(t, seed, labelled(tactician, ai.Strong)))
		if !reflect.DeepEqual(a, b) {
			t.Fatalf("seed %v: same seed and seating gave different games", seed[0])
		}
	}
}

// Criterion 7.
func TestTacticianTurnDoesNotChangeItsInput(t *testing.T) {
	t.Parallel()
	seats := labelled(tactician, ai.Strong)
	rapid.Check(t, func(t *rapid.T) {
		seed := seedGen().Draw(t, "seed")
		all := playOut(t, start(t, seed, seats))
		step := rapid.IntRange(0, len(all)-2).Draw(t, "step")
		// A second copy, built independently, shares no memory with the first.
		other := playOut(t, start(t, seed, seats))
		state, want := all[step], other[step]
		if _, err := ai.TakeTurn(state); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(state, want) {
			t.Fatal("a tactician turn changed the state it was given")
		}
	})
}

func TestPlayerOfTactician(t *testing.T) {
	t.Parallel()
	if p, ok := ai.PlayerOf(tactician); !ok || p == nil {
		t.Fatalf("PlayerOf(%q) = %v, %v", tactician, p, ok)
	}
}
