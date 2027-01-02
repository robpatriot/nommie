package ai_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/robpatriot/nommie/internal/ai"
	"github.com/robpatriot/nommie/internal/ai/reckoner"
	"github.com/robpatriot/nommie/internal/engine"
)

// start returns the first position of a game with occupant in all four seats.
func start(t *testing.T, occupant engine.Occupant) engine.State {
	t.Helper()
	state, _, err := engine.StartWithoutPregame(engine.Seed{1}, [engine.Seats]engine.Occupant{occupant, occupant, occupant, occupant})
	if err != nil {
		t.Fatal(err)
	}
	return state
}

// takeTwice takes the turn twice from one position, which must succeed
// without a fault and give the same move both times.
func takeTwice(t *testing.T, state engine.State, take func(engine.State) (ai.Turn, error)) ai.Turn {
	t.Helper()
	turn, err := take(state)
	if err != nil {
		t.Fatalf("turn not taken: %v", err)
	}
	if turn.Fault != nil {
		t.Fatalf("fault: %v", turn.Fault)
	}
	again, err := take(state)
	if err != nil || !reflect.DeepEqual(again, turn) {
		t.Fatalf("the same position gave another turn (error %v):\n%+v\n%+v", err, turn.Events, again.Events)
	}
	return turn
}

// Every personality takes every turn of a whole game with a move of its own,
// and the same position always gives the same move.
func TestEveryPersonalityPlaysAWholeGame(t *testing.T) {
	t.Parallel()
	for _, label := range ai.Personalities() {
		t.Run(label, func(t *testing.T) {
			t.Parallel()
			version, ok := ai.Version(label)
			if !ok {
				t.Fatalf("no version for %q", label)
			}
			take := ai.TakeTurn
			if label == ai.Reckoner {
				// A whole sampled game takes seconds, so the game is played
				// unsampled and sampling is tried at cards along it.
				set := reckoner.DefaultSettings()
				set.SampleDeals = 0
				player := reckoner.New(set)
				take = func(s engine.State) (ai.Turn, error) {
					return ai.TakeTurnWith(s, [engine.Seats]ai.Player{player, player, player, player})
				}
			}
			sampled := map[[2]int]bool{}
			state := start(t, engine.AI{Personality: label, Difficulty: ai.Strong, Version: version})
			for state.Phase() != engine.PhaseFinished {
				// For each hand size, one card led and one played second,
				// third and last, from the middle of a round on. Reckoner
				// samples only where it has a choice.
				if s, ok := state.(engine.Playing); ok && label == ai.Reckoner {
					at := [2]int{s.HandSize(), len(s.Plays)}
					if !sampled[at] && len(s.Tricks) >= (s.HandSize()-1)/2 && len(engine.LegalActions(s)) > 1 {
						sampled[at] = true
						takeTwice(t, state, ai.TakeTurn)
					}
				}
				state = takeTwice(t, state, take).State
			}
		})
	}
}

// A turn is taken only when an AI player is to act.
func TestTakeTurnRefusesWhenNoAIIsToAct(t *testing.T) {
	t.Parallel()
	unstarted, err := engine.NewPregame(engine.Seed{1}, 1)
	if err != nil {
		t.Fatal(err)
	}
	finished := start(t, ai.Default())
	for finished.Phase() != engine.PhaseFinished {
		seat, _ := engine.ToAct(finished)
		if finished, _, err = engine.Apply(finished, seat, engine.LegalActions(finished)[0]); err != nil {
			t.Fatal(err)
		}
	}
	for name, state := range map[string]engine.State{
		"a human to act": start(t, engine.Human{Player: 1}),
		"unstarted":      unstarted,
		"finished":       finished,
	} {
		if _, err := ai.TakeTurn(state); !errors.Is(err, ai.ErrNotAITurn) {
			t.Errorf("%s: error %v, want ErrNotAITurn", name, err)
		}
	}
}

// A stored game may name a personality that has since gone. Its seat is still
// played.
func TestUnknownPersonalityStillMoves(t *testing.T) {
	t.Parallel()
	turn, err := ai.TakeTurn(start(t, engine.AI{Personality: "retired", Difficulty: ai.Strong}))
	if err != nil || turn.Fault != nil {
		t.Fatalf("error %v, fault %v", err, turn.Fault)
	}
}
