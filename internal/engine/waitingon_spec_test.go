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

func woSeed() engine.Seed {
	var s engine.Seed
	for i := range s {
		s[i] = byte(i*5 + 3)
	}
	return s
}

func woStep(t fataler, state engine.State, player engine.PlayerID, action engine.TableAction) engine.State {
	t.Helper()
	next, _, err := engine.ApplyTable(state, player, action)
	if err != nil {
		t.Fatalf("player %d: %T refused: %v", player, action, err)
	}
	return next
}

func woMove(t fataler, state engine.State, seat engine.Seat, action engine.Action) engine.State {
	t.Helper()
	next, _, err := engine.Apply(state, seat, action)
	if err != nil {
		t.Fatalf("seat %d: %#v refused: %v", seat, action, err)
	}
	return next
}

// woPregame returns an unstarted game created by players[0], with the others
// seated after them in order.
func woPregame(t fataler, players ...engine.PlayerID) engine.State {
	t.Helper()
	pregame, err := engine.NewPregame(woSeed(), players[0])
	if err != nil {
		t.Fatalf("NewPregame: %v", err)
	}
	var state engine.State = pregame
	for _, p := range players[1:] {
		state = woStep(t, state, p, engine.Join{})
	}
	return state
}

// woStarted returns a started game of four humans, players 1 to 4 in seats 0
// to 3, in bidding.
func woStarted(t fataler) engine.State {
	t.Helper()
	state := woPregame(t, 1, 2, 3, 4)
	for p := engine.PlayerID(1); p <= 4; p++ {
		state = woStep(t, state, p, engine.SetReady{Ready: true})
	}
	return woStep(t, state, 1, engine.StartGame{})
}

func woWant(t fataler, state engine.State, want ...engine.PlayerID) {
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

func TestWaitingOnPregameHostAloneNotReady(t *testing.T) {
	t.Parallel()
	woWant(t, woPregame(t, 1))
}

func TestWaitingOnPregameHostAloneReadyWithFreeSeats(t *testing.T) {
	t.Parallel()
	state := woStep(t, woPregame(t, 1), 1, engine.SetReady{Ready: true})
	woWant(t, state)
}

func TestWaitingOnPregameWaitsOnNobodyWhoeverIsUnready(t *testing.T) {
	t.Parallel()
	state := woPregame(t, 10, 5, 7)
	woWant(t, state)

	state = woStep(t, state, 5, engine.SetReady{Ready: true})
	woWant(t, state)

	state = woStep(t, state, 10, engine.SetReady{Ready: true})
	woWant(t, state)

	state = woStep(t, state, 5, engine.SetReady{Ready: false})
	woWant(t, state)
}

func TestWaitingOnPregameAIPlayersAreNeverWaitedOn(t *testing.T) {
	t.Parallel()
	state := woPregame(t, 1)
	for range 3 {
		state = woStep(t, state, 1, engine.AddAI{AI: woStandIn})
	}
	woWant(t, state)

	state = woStep(t, state, 1, engine.SetReady{Ready: true})
	// Every seat is taken and the only human is ready: still nobody is waited on.
	woWant(t, state)
}

func TestWaitingOnPregameFullAndAllReadyWaitsOnNobodyNotEvenTheHost(t *testing.T) {
	t.Parallel()
	state := woPregame(t, 1, 2, 3, 4)
	for p := engine.PlayerID(2); p <= 4; p++ {
		state = woStep(t, state, p, engine.SetReady{Ready: true})
	}
	woWant(t, state)

	state = woStep(t, state, 1, engine.SetReady{Ready: true})
	woWant(t, state)
}

func TestWaitingOnPregameFreeSeatAndEveryoneReadyWaitsOnNobody(t *testing.T) {
	t.Parallel()
	state := woPregame(t, 1, 2, 3)
	for p := engine.PlayerID(1); p <= 3; p++ {
		state = woStep(t, state, p, engine.SetReady{Ready: true})
	}
	woWant(t, state)
}

func TestWaitingOnPregameAfterTheHostRolePassed(t *testing.T) {
	t.Parallel()
	state := woPregame(t, 1, 2, 3)
	state = woStep(t, state, 1, engine.Leave{}) // seat 0 free; host is now 2
	woWant(t, state)

	state = woStep(t, state, 2, engine.SetReady{Ready: true})
	state = woStep(t, state, 3, engine.SetReady{Ready: true})
	woWant(t, state)

	// Player 4 takes seat 0, below the host's seat 1. Ready marks are cleared
	// by the line-up change.
	state = woStep(t, state, 4, engine.Join{})
	woWant(t, state)

	// Everyone ready again.
	for _, p := range []engine.PlayerID{2, 3, 4} {
		state = woStep(t, state, p, engine.SetReady{Ready: true})
	}
	woWant(t, state) // seat 3 is free

	state = woStep(t, state, 2, engine.AddAI{AI: woStandIn})
	for _, p := range []engine.PlayerID{2, 3, 4} {
		state = woStep(t, state, p, engine.SetReady{Ready: true})
	}
	if host, ok := engine.HostOf(state); !ok || host != 2 {
		t.Fatalf("HostOf = %d, %v, want 2", host, ok)
	}
	// Every seat taken, everyone ready, host role passed: nobody is waited on.
	woWant(t, state)
}

// The first state after a start waits on the human due to bid, or on nobody
// if that seat holds an AI.
func TestWaitingOnFirstStateAfterStart(t *testing.T) {
	t.Parallel()

	t.Run("human to bid", func(t *testing.T) {
		t.Parallel()
		state := woStarted(t)
		seat, ok := engine.ToAct(state)
		if !ok {
			t.Fatalf("nobody to act after the start")
		}
		woWant(t, state, engine.PlayerID(seat)+1)
	})

	t.Run("AI to bid or human to bid", func(t *testing.T) {
		t.Parallel()
		state := woPregame(t, 1)
		for range 3 {
			state = woStep(t, state, 1, engine.AddAI{AI: woStandIn})
		}
		state = woStep(t, state, 1, engine.SetReady{Ready: true})
		state = woStep(t, state, 1, engine.StartGame{})
		seat, ok := engine.ToAct(state)
		if !ok {
			t.Fatalf("nobody to act after the start")
		}
		if seat == 0 {
			woWant(t, state, 1)
		} else {
			woWant(t, state)
		}
	})
}

// Each phase of a started game waits on the human whose move it is, here
// player seat+1.
func TestWaitingOnStartedGameWaitsOnTheHumanToAct(t *testing.T) {
	t.Parallel()
	state := woStarted(t)
	seen := map[engine.Phase]bool{}
	for step := 0; ; step++ {
		if step > 5000 {
			t.Fatalf("game not finished")
		}
		seat, ok := engine.ToAct(state)
		if !ok {
			break
		}
		seen[state.Phase()] = true
		woWant(t, state, engine.PlayerID(seat)+1)
		legal := engine.LegalActions(state)
		state = woMove(t, state, seat, legal[0])
	}
	for _, p := range []engine.Phase{engine.PhaseBidding, engine.PhaseTrumpSelection, engine.PhasePlaying} {
		if !seen[p] {
			t.Fatalf("phase %v never reached", p)
		}
	}
	woWant(t, state)
}

func TestWaitingOnFinishedGameIsNobody(t *testing.T) {
	t.Parallel()
	state := woStarted(t)
	for step := 0; ; step++ {
		if step > 5000 {
			t.Fatalf("game not finished")
		}
		seat, ok := engine.ToAct(state)
		if !ok {
			break
		}
		state = woMove(t, state, seat, engine.LegalActions(state)[0])
	}
	if state.Phase() != engine.PhaseFinished {
		t.Fatalf("phase %v, want finished", state.Phase())
	}
	woWant(t, state)
}

func TestWaitingOnGameEveryHumanLeftIsNobody(t *testing.T) {
	t.Parallel()
	state := woPregame(t, 1)
	for range 3 {
		state = woStep(t, state, 1, engine.AddAI{AI: woStandIn})
	}
	state = woStep(t, state, 1, engine.SetReady{Ready: true})
	state = woStep(t, state, 1, engine.StartGame{})
	state = woStep(t, state, 1, engine.Leave{StandIn: woStandIn})
	if !engine.Empty(state) {
		t.Fatalf("the last human left, and the game is not empty: %+v", state)
	}
	woWant(t, state)
}

// A seat the host gave to an AI player waits on nobody when it is to act, and
// the human seat in seat 0 is waited on when it is theirs.
func TestWaitingOnHostAddedAIWaitsOnNobody(t *testing.T) {
	t.Parallel()
	state := woPregame(t, 1)
	for range 3 {
		state = woStep(t, state, 1, engine.AddAI{AI: woStandIn})
	}
	state = woStep(t, state, 1, engine.SetReady{Ready: true})
	state = woStep(t, state, 1, engine.StartGame{})

	human, ai := 0, 0
	for step := 0; ; step++ {
		if step > 5000 {
			t.Fatalf("game not finished")
		}
		seat, ok := engine.ToAct(state)
		if !ok {
			break
		}
		if seat == 0 {
			woWant(t, state, 1)
			human++
		} else {
			woWant(t, state)
			ai++
		}
		state = woMove(t, state, seat, engine.LegalActions(state)[0])
	}
	if human == 0 || ai == 0 {
		t.Fatalf("saw %d human and %d AI moves", human, ai)
	}
}

// A human who left is not waited on while an AI plays their seat, and is again
// once they take it back and it is their move.
func TestWaitingOnPlayerWhoLeftAndReturned(t *testing.T) {
	t.Parallel()

	t.Run("leaves and returns on their own move", func(t *testing.T) {
		t.Parallel()
		state := woStarted(t)
		seat, _ := engine.ToAct(state)
		player := engine.PlayerID(seat) + 1
		woWant(t, state, player)

		state = woStep(t, state, player, engine.Leave{StandIn: woStandIn})
		if got, ok := engine.ToAct(state); !ok || got != seat {
			t.Fatalf("ToAct = %d, %v, want %d", got, ok, seat)
		}
		woWant(t, state)

		state = woStep(t, state, player, engine.TakeSeatBack{})
		woWant(t, state, player)
	})

	t.Run("leaves out of turn and returns on their own move", func(t *testing.T) {
		t.Parallel()
		state := woStarted(t)
		first, _ := engine.ToAct(state)
		// The human who bids last leaves now.
		leaver := engine.PlayerID(first.Next().Next().Next()) + 1
		leaverSeat, _ := engine.SeatOf(state, leaver)
		state = woStep(t, state, leaver, engine.Leave{StandIn: woStandIn})
		if _, ok := engine.SeatOf(state, leaver); ok {
			t.Fatalf("player %d still plays a seat after leaving", leaver)
		}

		for step := 0; ; step++ {
			seat, ok := engine.ToAct(state)
			if !ok {
				t.Fatalf("game ended before the leaver's seat was to act")
			}
			if seat == leaverSeat {
				break
			}
			woWant(t, state, engine.PlayerID(seat)+1)
			state = woMove(t, state, seat, engine.LegalActions(state)[0])
		}
		woWant(t, state)

		state = woStep(t, state, leaver, engine.TakeSeatBack{})
		woWant(t, state, leaver)
	})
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
