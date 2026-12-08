package engine_test

import (
	"math/rand/v2"
	"testing"

	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/engine"
)

// The host HostOf reports is the player who created the game, then the human seated longest among those still
// playing, and nobody once every human has left.

type fataler interface {
	Helper()
	Fatalf(format string, args ...any)
}

var hostStandIn = engine.AI{Personality: "random", Difficulty: "strong"}

func hostSeed() engine.Seed {
	var s engine.Seed
	for i := range s {
		s[i] = byte(i*7 + 1)
	}
	return s
}

func hostStep(t fataler, state engine.State, player engine.PlayerID, action engine.TableAction) engine.State {
	t.Helper()
	next, _, err := engine.ApplyTable(state, player, action)
	if err != nil {
		t.Fatalf("player %d: %T refused: %v", player, action, err)
	}
	return next
}

func hostIs(t fataler, state engine.State, want engine.PlayerID) {
	t.Helper()
	got, ok := engine.HostOf(state)
	if !ok || got != want {
		t.Fatalf("HostOf(%T) = %d, %v, want %d, true", state, got, ok, want)
	}
}

func hostNone(t fataler, state engine.State) {
	t.Helper()
	if got, ok := engine.HostOf(state); ok || got != 0 {
		t.Fatalf("HostOf(%T) = %d, %v, want no host", state, got, ok)
	}
}

// hostPregame returns an unstarted game that player 1 created, with players 2
// to n seated after them, in that order.
func hostPregame(t fataler, seed engine.Seed, n int) engine.State {
	t.Helper()
	pregame, err := engine.NewPregame(seed, 1)
	if err != nil {
		t.Fatalf("NewPregame: %v", err)
	}
	var state engine.State = pregame
	for p := 2; p <= n; p++ {
		state = hostStep(t, state, engine.PlayerID(p), engine.Join{})
	}
	return state
}

// hostGame returns a started game of four humans, players 1 to 4, seated in
// that order, player 1 having created it.
func hostGame(t fataler, seed engine.Seed) engine.State {
	t.Helper()
	state := hostPregame(t, seed, engine.Seats)
	for p := 1; p <= engine.Seats; p++ {
		state = hostStep(t, state, engine.PlayerID(p), engine.SetReady{Ready: true})
	}
	return hostStep(t, state, 1, engine.StartGame{})
}

func TestHostOfANewPregameIsItsCreator(t *testing.T) {
	t.Parallel()
	hostIs(t, hostPregame(t, hostSeed(), 1), 1)
	hostIs(t, hostPregame(t, hostSeed(), 3), 1)
}

func TestHostOfAPregamePassesToTheHumanSeatedLongest(t *testing.T) {
	t.Parallel()
	state := hostPregame(t, hostSeed(), 3) // 1, 2 and 3 in seats 0, 1 and 2
	state = hostStep(t, state, 1, engine.AddAI{AI: hostStandIn})
	// The host leaves: the next human to have sat down takes the role, and an
	// AI player never does.
	state = hostStep(t, state, 1, engine.Leave{})
	hostIs(t, state, 2)

	// Player 4 takes the lowest free seat, which is seat 0, but sat down last:
	// seat numbers do not decide who has been seated longest.
	state = hostStep(t, state, 4, engine.Join{})
	state = hostStep(t, state, 2, engine.Leave{})
	hostIs(t, state, 3)
	// Joining later never takes the role.
	hostIs(t, hostStep(t, state, 5, engine.Join{}), 3)
}

func TestHostOfAPregameWithNoHumanIsNone(t *testing.T) {
	t.Parallel()
	state := hostPregame(t, hostSeed(), 1)
	state = hostStep(t, state, 1, engine.AddAI{AI: hostStandIn})
	state = hostStep(t, state, 1, engine.Leave{})
	hostNone(t, state)
}

func TestHostOfAStartedGame(t *testing.T) {
	t.Parallel()
	state := hostGame(t, hostSeed())
	if state.Phase() != engine.PhaseBidding {
		t.Fatalf("a started game is in phase %v", state.Phase())
	}
	hostIs(t, state, 1)
}

// When the host leaves a game in progress the role passes to the human seated
// longest among those still playing. A former host who takes their seat back
// does not get the role back at once; they keep their original place in the
// order of who has been seated longest.
func TestHostOfAGameInProgressPassesOnWhenTheHostLeaves(t *testing.T) {
	t.Parallel()
	state := hostGame(t, hostSeed())
	state = hostStep(t, state, 1, engine.Leave{StandIn: hostStandIn})
	hostIs(t, state, 2)

	state = hostStep(t, state, 1, engine.TakeSeatBack{})
	hostIs(t, state, 2)

	// Player 1 sat down first of those playing, so the role goes to them.
	state = hostStep(t, state, 2, engine.Leave{StandIn: hostStandIn})
	hostIs(t, state, 1)

	// Players 1 and 2 are away; 3 and 4 are playing.
	state = hostStep(t, state, 1, engine.Leave{StandIn: hostStandIn})
	hostIs(t, state, 3)
	hostIs(t, hostStep(t, state, 2, engine.TakeSeatBack{}), 3)

	state = hostStep(t, state, 3, engine.Leave{StandIn: hostStandIn})
	hostIs(t, state, 4)
}

func TestHostOfAnAbandonedGameIsNone(t *testing.T) {
	t.Parallel()
	pregame := hostPregame(t, hostSeed(), 1)
	state := pregame
	for range engine.Seats - 1 {
		state = hostStep(t, state, 1, engine.AddAI{AI: hostStandIn})
	}
	state = hostStep(t, state, 1, engine.SetReady{Ready: true})
	state = hostStep(t, state, 1, engine.StartGame{})
	hostIs(t, state, 1)
	state = hostStep(t, state, 1, engine.Leave{StandIn: hostStandIn})
	if state.Phase() != engine.PhaseAbandoned {
		t.Fatalf("the last human left, and the game is in phase %v, want abandoned", state.Phase())
	}
	hostNone(t, state)
}

// Whatever cards are played, the host stays the host from the first bid to the
// last trick, and in the finished game.
func TestHostIsConstantThroughTheCardGame(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		seedBytes := rapid.SliceOfN(rapid.Byte(), len(engine.Seed{}), len(engine.Seed{})).Draw(rt, "seed")
		var seed engine.Seed
		copy(seed[:], seedBytes)
		rng := rand.New(rand.NewPCG(rapid.Uint64().Draw(rt, "pick 1"), rapid.Uint64().Draw(rt, "pick 2")))

		state := hostGame(rt, seed)
		for step := 0; ; step++ {
			if step > 5000 {
				rt.Fatalf("the game did not finish")
			}
			hostIs(rt, state, 1)
			seat, ok := engine.ToAct(state)
			if !ok {
				break
			}
			legal := engine.LegalActions(state)
			next, _, err := engine.Apply(state, seat, legal[rng.IntN(len(legal))])
			if err != nil {
				rt.Fatalf("a legal action was refused: %v", err)
			}
			state = next
		}
		if state.Phase() != engine.PhaseFinished {
			rt.Fatalf("the game ended in phase %v", state.Phase())
		}
	})
}
