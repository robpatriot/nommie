package ai_test

import (
	"reflect"
	"testing"

	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/ai"
	"github.com/robpatriot/nommie/internal/engine"
)

const strategist = "strategist"

// Criterion 4: whole games finish after every round, with only legal moves.
func TestStrategistGamesAreCompleteAndLegal(t *testing.T) {
	t.Parallel()
	for _, seed := range fixedSeeds {
		states := play(t, start(t, seed, labelled(strategist, ai.Strong)), true)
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
func TestStrategistGamesReplayIdentically(t *testing.T) {
	t.Parallel()
	for _, seed := range fixedSeeds {
		a := playOut(t, start(t, seed, labelled(strategist, ai.Strong)))
		b := playOut(t, start(t, seed, labelled(strategist, ai.Strong)))
		if !reflect.DeepEqual(a, b) {
			t.Fatalf("seed %v: same seed and seating gave different games", seed[0])
		}
	}
}

// Criterion 6: every seat of the game is one of the three players, and all
// three are seated.
func TestMixedSeatsOfEveryPersonalityFinish(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		labels := []string{ai.Reckoner, strategist, ai.Random}
		labels = append(labels, rapid.SampledFrom(labels).Draw(t, "fourth"))
		order := rapid.Permutation(labels).Draw(t, "order")
		var seats [engine.Seats]engine.Occupant
		for i, label := range order {
			seats[i] = engine.AI{Personality: label, Difficulty: ai.Strong}
		}
		states := playOut(t, start(t, seedGen().Draw(t, "seed"), seats))
		if _, ok := states[len(states)-1].(engine.Finished); !ok {
			t.Fatalf("game did not finish")
		}
	})
}

// Criterion 7.
func TestStrategistTurnDoesNotChangeItsInput(t *testing.T) {
	t.Parallel()
	seats := labelled(strategist, ai.Strong)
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
			t.Fatal("a strategist turn changed the state it was given")
		}
	})
}

// PlayerOf gives a player for the label.
func TestPlayerOfStrategist(t *testing.T) {
	t.Parallel()
	if p, ok := ai.PlayerOf(strategist); !ok || p == nil {
		t.Fatalf("PlayerOf(%q) = %v, %v", strategist, p, ok)
	}
}
