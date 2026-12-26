package engine_test

import (
	"errors"
	"reflect"
	"testing"

	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/engine"
)

// Tests of games with no human playing. The rule they rest on: a game is empty
// exactly when no human is playing a seat.

func egStep(t lsT, s engine.State, p engine.PlayerID, a engine.TableAction) engine.State {
	t.Helper()
	next, _, err := engine.ApplyTable(s, p, a)
	if err != nil {
		t.Fatalf("player %d, %#v: %v", p, a, err)
	}
	return next
}

// egSeats reads who is in each seat from a spectator's view.
func egSeats(t lsT, s engine.State) [engine.Seats]engine.Occupant {
	t.Helper()
	switch v := engine.ViewFor(s, engine.Spectator()).(type) {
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
	t.Fatalf("no view of a %T", s)
	return [engine.Seats]engine.Occupant{}
}

func egCheckEmpty(t lsT, s engine.State) {
	t.Helper()
	humans := 0
	for _, o := range egSeats(t, s) {
		if _, ok := o.(engine.Human); ok {
			humans++
		}
	}
	if got := engine.Empty(s); got != (humans == 0) {
		t.Fatalf("Empty = %v in phase %v with %d humans playing", got, s.Phase(), humans)
	}
}

// Through any sequence of table changes and moves, in every phase up to the
// finished game, Empty says whether no human is playing a seat.
func TestEmptyIsNoHumanPlayingInEveryPhase(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(rt *rapid.T) {
		var seed engine.Seed
		copy(seed[:], rapid.SliceOfN(rapid.Byte(), len(seed), len(seed)).Draw(rt, "seed"))
		pregame, err := engine.NewPregame(seed, 1)
		if err != nil {
			rt.Fatal(err)
		}
		var state engine.State = pregame
		egCheckEmpty(rt, state)
		ai := engine.AI{Personality: "a", Difficulty: "b"}

		// Any table change the engine accepts before the start.
		for range rapid.IntRange(0, 12).Draw(rt, "changes before the start") {
			player := engine.PlayerID(rapid.IntRange(1, 5).Draw(rt, "player"))
			action := rapid.SampledFrom([]engine.TableAction{
				engine.Join{}, engine.Leave{StandIn: ai}, engine.TakeAISeat{},
				engine.AddAI{AI: ai}, engine.RemoveAI{Seat: 1}, engine.RemovePlayer{Player: 2},
			}).Draw(rt, "action")
			if next, _, err := engine.ApplyTable(state, player, action); err == nil {
				state = next
				egCheckEmpty(rt, state)
			}
		}
		if engine.Empty(state) {
			return
		}

		// Fill the table and start.
		host, _ := engine.HostOf(state)
		for range engine.Seats {
			if next, _, err := engine.ApplyTable(state, host, engine.AddAI{AI: ai}); err == nil {
				state = next
			}
		}
		for p := engine.PlayerID(1); p <= 5; p++ {
			if next, _, err := engine.ApplyTable(state, p, engine.SetReady{Ready: true}); err == nil {
				state = next
			}
		}
		state = egStep(rt, state, host, engine.StartGame{})
		egCheckEmpty(rt, state)

		for steps := 0; state.Phase() != engine.PhaseFinished; steps++ {
			if steps > 5000 {
				rt.Fatal("the game did not finish")
			}
			if rapid.IntRange(0, 15).Draw(rt, "table change") == 0 {
				player := engine.PlayerID(rapid.IntRange(1, 5).Draw(rt, "player"))
				action := rapid.SampledFrom([]engine.TableAction{
					engine.Leave{StandIn: ai}, engine.TakeSeatBack{},
				}).Draw(rt, "action")
				if next, _, err := engine.ApplyTable(state, player, action); err == nil {
					state = next
					egCheckEmpty(rt, state)
					continue
				}
			}
			state = lcMove(rt, state)
			egCheckEmpty(rt, state)
		}
	})
}

// egTable returns round 1 of a game hosted by player 1, with player 2 and two
// AI players the host added. Player 2 has left, so player 1 is the last human.
func egTable(t lsT) engine.State {
	t.Helper()
	pregame, err := engine.NewPregame(engine.Seed{3}, 1)
	if err != nil {
		t.Fatalf("NewPregame: %v", err)
	}
	var s engine.State = pregame
	s = egStep(t, s, 2, engine.Join{})
	ai := engine.AI{Personality: "added", Difficulty: "x"}
	s = egStep(t, s, 1, engine.AddAI{AI: ai})
	s = egStep(t, s, 1, engine.AddAI{AI: ai})
	s = egStep(t, s, 1, engine.SetReady{Ready: true})
	s = egStep(t, s, 2, engine.SetReady{Ready: true})
	s = egStep(t, s, 1, engine.StartGame{})
	return egStep(t, s, 2, engine.Leave{StandIn: lcStandIn(2)})
}

// egLaterPhases returns that game in each in-progress phase of its third round,
// with completed rounds behind it.
func egLaterPhases(t lsT) []lcCase {
	t.Helper()
	s := egTable(t)
	var out []lcCase
	for _, c := range []struct {
		name  string
		phase engine.Phase
	}{
		{"bidding", engine.PhaseBidding},
		{"trump selection", engine.PhaseTrumpSelection},
		{"playing", engine.PhasePlaying},
	} {
		s = lcAdvance(t, s, func(s engine.State) bool {
			g, _ := lcGameOf(s)
			return len(g.Completed) >= 2 && s.Phase() == c.phase
		})
		out = append(out, lcCase{c.name, s})
	}
	return out
}

// The last human leaving gives a state of the same phase, with their seat held
// by the stand-in, the round and completed rounds unchanged, no host, and
// nothing offered that would bring anyone back.
func TestTheLastHumanLeavingEmptiesTheGameInItsPhase(t *testing.T) {
	t.Parallel()
	for _, c := range egLaterPhases(t) {
		t.Run(c.name, func(t *testing.T) {
			if engine.Empty(c.state) {
				t.Fatal("the game is empty with a human playing")
			}
			orig := lcHuman(t, c.state, 1)
			before, _ := lcGameOf(c.state)
			after, _ := lcLeave(t, c.state, 1)

			if after.Phase() != c.state.Phase() {
				t.Fatalf("phase %v, was %v", after.Phase(), c.state.Phase())
			}
			if !reflect.DeepEqual(lcSansTable(after), lcSansTable(c.state)) {
				t.Errorf("more than the table changed:\n%+v\nwas\n%+v", after, c.state)
			}
			g, _ := lcGameOf(after)
			want := lcStandIn(1)
			want.Original = orig
			if g.Seats[0] != engine.Occupant(want) {
				t.Errorf("seat 0 = %v, want %v", g.Seats[0], want)
			}
			if !reflect.DeepEqual(g.Seats[1:], before.Seats[1:]) {
				t.Errorf("other seats %v, were %v", g.Seats[1:], before.Seats[1:])
			}
			if host, ok := engine.HostOf(after); ok || g.Host != 0 {
				t.Errorf("host %d, %v (field %d), want none", host, ok, g.Host)
			}
			if !engine.Empty(after) {
				t.Error("Empty = false with no human playing")
			}
			for _, p := range []engine.PlayerID{1, 2, 3} {
				gv := lcGV(t, lcViewOf(t, after, p))
				if gv.CanTakeSeatBack || gv.LeaveDeletesGame {
					t.Errorf("player %d: CanTakeSeatBack %v, LeaveDeletesGame %v on an empty game", p, gv.CanTakeSeatBack, gv.LeaveDeletesGame)
				}
			}
		})
	}
}

func TestEveryTableActionOnAnEmptyGameIsRefusedAsClosed(t *testing.T) {
	t.Parallel()
	pregame, err := engine.NewPregame(engine.Seed{4}, 1)
	if err != nil {
		t.Fatal(err)
	}
	var unstarted engine.State = pregame
	unstarted = egStep(t, unstarted, 1, engine.AddAI{AI: engine.AI{Personality: "a", Difficulty: "b"}})
	unstarted = egStep(t, unstarted, 1, engine.Leave{})

	cases := []lcCase{{"pregame", unstarted}}
	for _, c := range egLaterPhases(t) {
		left, _ := lcLeave(t, c.state, 1)
		cases = append(cases, lcCase{c.name, left})
	}

	ai := engine.AI{Personality: "a", Difficulty: "b"}
	actions := []engine.TableAction{
		engine.Join{}, engine.TakeAISeat{}, engine.Leave{StandIn: ai}, engine.TakeSeatBack{},
		engine.SetReady{Ready: true}, engine.AddAI{AI: ai}, engine.RemoveAI{Seat: 2},
		engine.ChangeAI{Seat: 2, AI: ai}, engine.RemovePlayer{Player: 2}, engine.StartGame{},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if !engine.Empty(c.state) {
				t.Fatal("the game is not empty")
			}
			// The last to leave, one who left before, and a stranger.
			for _, p := range []engine.PlayerID{1, 2, 9} {
				for _, a := range actions {
					next, events, err := engine.ApplyTable(c.state, p, a)
					if _, ok := errors.AsType[engine.GameClosedError](err); !ok {
						t.Errorf("player %d, %#v: %v, want GameClosedError", p, a, err)
					}
					if next != nil || len(events) != 0 {
						t.Errorf("player %d, %#v: a refusal returned %v, %v", p, a, next, events)
					}
				}
			}
		})
	}
}

// Moves are not refused in a game with no human: one is played by Apply from
// its first bid to the finish.
func TestAGameWithNoHumanPlaysToTheFinish(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(rt *rapid.T) {
		var seed engine.Seed
		copy(seed[:], rapid.SliceOfN(rapid.Byte(), len(seed), len(seed)).Draw(rt, "seed"))
		ai := engine.AI{Personality: "a", Difficulty: "b"}
		start, _, err := engine.StartWithoutPregame(seed, [engine.Seats]engine.Occupant{ai, ai, ai, ai})
		if err != nil {
			rt.Fatal(err)
		}
		var state engine.State = start
		for steps := 0; state.Phase() != engine.PhaseFinished; steps++ {
			if steps > 5000 {
				rt.Fatal("the game did not finish")
			}
			if !engine.Empty(state) {
				rt.Fatalf("Empty = false in phase %v of a game of AI players", state.Phase())
			}
			seat, ok := engine.ToAct(state)
			legal := engine.LegalActions(state)
			if !ok || len(legal) == 0 {
				rt.Fatalf("no move due in phase %v", state.Phase())
			}
			next, _, err := engine.Apply(state, seat, rapid.SampledFrom(legal).Draw(rt, "move"))
			if err != nil {
				rt.Fatalf("a legal move refused in phase %v: %v", state.Phase(), err)
			}
			state = next
		}
		if !engine.Empty(state) {
			rt.Fatal("Empty = false for a finished game of AI players")
		}
	})
}
