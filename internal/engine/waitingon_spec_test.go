package engine_test

import (
	"math/rand/v2"
	"slices"
	"testing"

	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/engine"
)

// WaitingOn is checked against the rules of docs/live-updates.md ("When a game
// waits on someone") and the doc comment of engine.WaitingOn. Expected values
// are written out from those, never taken from the function.

var woStandIn = engine.AI{Personality: "p", Difficulty: "d"}

func woStep(t lsT, state engine.State, player engine.PlayerID, action engine.TableAction) engine.State {
	t.Helper()
	next, _, err := engine.ApplyTable(state, player, action)
	if err != nil {
		t.Fatalf("player %d: %T refused: %v", player, action, err)
	}
	return next
}

func woMove(t lsT, state engine.State, seat engine.Seat, action engine.Action) engine.State {
	t.Helper()
	next, _, err := engine.Apply(state, seat, action)
	if err != nil {
		t.Fatalf("seat %d: %#v refused: %v", seat, action, err)
	}
	return next
}

func woWant(t lsT, state engine.State, want ...engine.PlayerID) {
	t.Helper()
	got := engine.WaitingOn(state)
	if len(got) == 0 && len(want) == 0 {
		return
	}
	if !slices.Equal(got, want) {
		t.Fatalf("WaitingOn(%T) = %v, want %v", state, got, want)
	}
}

// woSeats returns who sits where, read through the public view.
func woSeats(state engine.State) [engine.Seats]engine.Occupant {
	switch v := engine.ViewFor(state, engine.Spectator()).(type) {
	case engine.PregameView:
		return v.Seats
	case engine.BiddingView:
		return v.Seats
	case engine.TrumpSelectionView:
		return v.Seats
	case engine.PlayingView:
		return v.Seats
	case engine.FinishedView:
		return v.Seats
	}
	return [engine.Seats]engine.Occupant{}
}

// woInvariants checks WaitingOn of one state against the specification.
func woInvariants(t *rapid.T, state engine.State) {
	t.Helper()
	got := engine.WaitingOn(state)
	seats := woSeats(state)

	seatOfHuman := map[engine.PlayerID]int{}
	for s, occ := range seats {
		if h, ok := occ.(engine.Human); ok {
			seatOfHuman[h.Player] = s
		}
	}
	for i, p := range got {
		if _, ok := seatOfHuman[p]; !ok {
			t.Fatalf("%T: waiting on %d, who is not a human at the table", state, p)
		}
		if slices.Contains(got[:i], p) {
			t.Fatalf("%T: %d returned twice in %v", state, p, got)
		}
		if i > 0 && seatOfHuman[got[i-1]] >= seatOfHuman[p] {
			t.Fatalf("%T: %v not in seat order", state, got)
		}
	}

	switch engine.ViewFor(state, engine.Spectator()).(type) {
	case engine.PregameView:
		woWant(t, state)
	case engine.BiddingView, engine.TrumpSelectionView, engine.PlayingView:
		seat, ok := engine.ToAct(state)
		if !ok {
			t.Fatalf("%T: nobody to act", state)
		}
		if h, human := seats[seat].(engine.Human); human {
			if len(got) != 1 || got[0] != h.Player {
				t.Fatalf("%T: seat %d to act holds human %d, WaitingOn = %v", state, seat, h.Player, got)
			}
			if ps, ok := engine.SeatOf(state, h.Player); !ok || ps != seat {
				t.Fatalf("%T: waited-on %d does not play seat %d", state, h.Player, seat)
			}
		} else if len(got) != 0 {
			t.Fatalf("%T: seat %d to act holds an AI, WaitingOn = %v", state, seat, got)
		}
	case engine.FinishedView:
		if len(got) != 0 {
			t.Fatalf("%T: WaitingOn = %v, want nobody", state, got)
		}
	}
}

// TestWaitingOnProperty builds an unstarted game, starts it and plays the game
// out with humans leaving and returning, checking WaitingOn at every state
// reached.
func TestWaitingOnProperty(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(rt *rapid.T) {
		ids := rapid.SliceOfNDistinct(rapid.Int64Range(1, 1000), 1, engine.Seats, func(v int64) int64 { return v }).Draw(rt, "players")
		players := make([]engine.PlayerID, len(ids))
		for i, id := range ids {
			players[i] = engine.PlayerID(id)
		}
		seed := drawSeed(rt)
		rng := rand.New(rand.NewPCG(rapid.Uint64().Draw(rt, "pick 1"), rapid.Uint64().Draw(rt, "pick 2")))

		pregame, err := engine.NewPregame(seed, players[0])
		if err != nil {
			rt.Fatalf("NewPregame: %v", err)
		}
		var state engine.State = pregame
		woInvariants(rt, state)
		for _, p := range players[1:] {
			state = woStep(rt, state, p, engine.Join{})
			woInvariants(rt, state)
		}
		for _, p := range players {
			if rapid.Bool().Draw(rt, "ready") {
				state = woStep(rt, state, p, engine.SetReady{Ready: true})
				woInvariants(rt, state)
			}
		}
		for range engine.Seats - len(players) {
			state = woStep(rt, state, players[0], engine.AddAI{AI: woStandIn})
			woInvariants(rt, state)
		}
		for _, p := range players {
			state = woStep(rt, state, p, engine.SetReady{Ready: true})
			woInvariants(rt, state)
		}
		state = woStep(rt, state, players[0], engine.StartGame{})
		woInvariants(rt, state)

		for step := 0; ; step++ {
			if step > 5000 {
				rt.Fatalf("game not finished")
			}
			// A finished game refuses leaving and returning, though it still
			// shows who had left, so the game's end is checked first. A game
			// every human left refuses a return, and plays on without them.
			if _, live := engine.ToAct(state); !live {
				break
			}
			if rng.IntN(25) == 0 {
				p := players[rng.IntN(len(players))]
				viewer := engine.ViewerFor(state, p)
				if _, playing := viewer.Seat(); playing {
					state = woStep(rt, state, p, engine.Leave{StandIn: woStandIn})
					woInvariants(rt, state)
				} else if _, away := viewer.AwayFrom(); away && !engine.Empty(state) {
					state = woStep(rt, state, p, engine.TakeSeatBack{})
					woInvariants(rt, state)
				}
			}
			seat, ok := engine.ToAct(state)
			if !ok {
				break
			}
			legal := engine.LegalActions(state)
			state = woMove(rt, state, seat, legal[rng.IntN(len(legal))])
			woInvariants(rt, state)
		}
		if p := state.Phase(); p != engine.PhaseFinished {
			rt.Fatalf("game ended in phase %v", p)
		}
	})
}
