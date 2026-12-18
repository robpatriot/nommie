package ai

import (
	"math/rand/v2"
	"reflect"
	"testing"

	"github.com/robpatriot/nommie/internal/ai/reckoner"
	"github.com/robpatriot/nommie/internal/engine"
)

// faulty is a player that misbehaves in a chosen way on every decision.
type faulty struct {
	panics bool
}

func (f faulty) Bid(engine.BiddingView, *rand.Rand) int {
	if f.panics {
		panic("faulty player")
	}
	return -1
}

func (f faulty) ChooseTrump(engine.TrumpSelectionView, *rand.Rand) engine.Trump {
	if f.panics {
		panic("faulty player")
	}
	return 0
}

func (f faulty) PlayCard(engine.PlayingView, *rand.Rand) engine.Card {
	if f.panics {
		panic("faulty player")
	}
	return engine.Card{}
}

// TestFaultyPlayerNeverStopsTheGame plays whole games in which every decision
// is a panic or an illegal move. Each turn must still be taken, with a legal
// move, and must report the fault.
func TestFaultyPlayerNeverStopsTheGame(t *testing.T) {
	t.Parallel()
	for name, player := range map[string]faulty{"panics": {panics: true}, "illegal moves": {}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var seats [engine.Seats]engine.Occupant
			for i := range seats {
				seats[i] = Default()
			}
			start, _, err := engine.StartWithoutPregame(engine.Seed{1}, seats)
			if err != nil {
				t.Fatal(err)
			}
			var state engine.State = start
			for state.Phase() != engine.PhaseFinished {
				legal := engine.LegalActions(state)
				turn, err := takeTurn(state, func(engine.Seat, engine.AI) Player { return player })
				if err != nil {
					t.Fatalf("turn not taken: %v", err)
				}
				if turn.Fault == nil {
					t.Fatal("fault not reported")
				}
				seat, _ := engine.ToAct(state)
				want, events, err := engine.Apply(state, seat, legal[0])
				if err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(turn.State, want) || !reflect.DeepEqual(turn.Events, events) {
					t.Fatalf("fallback was not the first legal move %+v", legal[0])
				}
				state = turn.State
			}
		})
	}
}

// TestDecisionSeedsDiffer checks that no two decisions of a game share a
// seed, so that no two draw the same random numbers.
func TestDecisionSeedsDiffer(t *testing.T) {
	t.Parallel()
	var seats [engine.Seats]engine.Occupant
	for i := range seats {
		seats[i] = Default()
	}
	start, _, err := engine.StartWithoutPregame(engine.Seed{2}, seats)
	if err != nil {
		t.Fatal(err)
	}
	settings := reckoner.DefaultSettings()
	settings.SampleDeals = 0
	quiet := reckoner.New(settings)
	seen := map[[32]byte]bool{}
	var state engine.State = start
	for state.Phase() != engine.PhaseFinished {
		seat, _ := engine.ToAct(state)
		seed := decisionSeed(engine.Seed{2}, seat, engine.ViewFor(state, engine.SeatViewer(seat)))
		if seen[seed] {
			t.Fatalf("seed repeated in phase %v for seat %d", state.Phase(), seat)
		}
		seen[seed] = true
		// Sampling is turned off so that a whole game's decisions stay cheap.
		turn, err := takeTurn(state, func(engine.Seat, engine.AI) Player { return quiet })
		if err != nil {
			t.Fatal(err)
		}
		state = turn.State
	}
}
