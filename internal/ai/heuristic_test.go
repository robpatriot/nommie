package ai_test

import (
	"reflect"
	"slices"
	"testing"

	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/ai"
	"github.com/robpatriot/nommie/internal/engine"
)

const heuristic = "heuristic"

// Criterion 2.
func TestHeuristicIsOfferedAtStrongOnly(t *testing.T) {
	t.Parallel()
	if !ai.Offers(heuristic, "strong") {
		t.Error(`Offers("heuristic", "strong") = false`)
	}
	for _, d := range []string{"medium", "weak", "", "nonsense", "Strong", "strong "} {
		if ai.Offers(heuristic, d) {
			t.Errorf("Offers(%q, %q) = true", heuristic, d)
		}
	}
}

// Criterion 3.
func TestHeuristicIsAtVersion1Point1AndOthersAreUnchanged(t *testing.T) {
	t.Parallel()
	want := map[string]engine.AIVersion{
		heuristic:  {Major: 1, Minor: 1},
		strategist: {Major: 1, Minor: 3},
		tactician:  {Major: 1, Minor: 4},
		"reckoner": {Major: 1, Minor: 0},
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

// Criterion 4: whole games finish after every round, with only legal moves.
func TestHeuristicGamesAreCompleteAndLegal(t *testing.T) {
	t.Parallel()
	for _, seed := range fixedSeeds {
		states := play(t, start(t, seed, labelled(heuristic, ai.Strong)), true)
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
func TestHeuristicGamesReplayIdentically(t *testing.T) {
	t.Parallel()
	for _, seed := range fixedSeeds {
		a := playOut(t, start(t, seed, labelled(heuristic, ai.Strong)))
		b := playOut(t, start(t, seed, labelled(heuristic, ai.Strong)))
		if !reflect.DeepEqual(a, b) {
			t.Fatalf("seed %v: same seed and seating gave different games", seed[0])
		}
	}
}

// Criterion 6: four different personalities, heuristic one of them, the other
// three and the order generated.
func TestMixedSeatsWithHeuristicFinish(t *testing.T) {
	t.Parallel()
	others := []string{ai.Reckoner, strategist, tactician, ai.Random}
	rapid.Check(t, func(t *rapid.T) {
		skipped := rapid.IntRange(0, len(others)-1).Draw(t, "left out")
		labels := []string{heuristic}
		for i, label := range others {
			if i != skipped {
				labels = append(labels, label)
			}
		}
		order := rapid.Permutation(labels).Draw(t, "order")
		var seats [engine.Seats]engine.Occupant
		for i, label := range order {
			seats[i] = engine.AI{Personality: label, Difficulty: ai.Strong}
		}
		if !slices.Contains(order, heuristic) || len(order) != engine.Seats {
			t.Fatalf("bad line-up %v", order)
		}
		states := playOut(t, start(t, seedGen().Draw(t, "seed"), seats))
		if _, ok := states[len(states)-1].(engine.Finished); !ok {
			t.Fatalf("game did not finish")
		}
	})
}

// Criterion 7.
func TestHeuristicTurnDoesNotChangeItsInput(t *testing.T) {
	t.Parallel()
	seats := labelled(heuristic, ai.Strong)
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
			t.Fatal("a heuristic turn changed the state it was given")
		}
	})
}

func TestPlayerOfHeuristic(t *testing.T) {
	t.Parallel()
	if p, ok := ai.PlayerOf(heuristic); !ok || p == nil {
		t.Fatalf("PlayerOf(%q) = %v, %v", heuristic, p, ok)
	}
}
