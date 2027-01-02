package engine_test

import (
	"errors"
	"testing"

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

func TestEveryTableActionOnAnEmptyGameIsRefusedAsClosed(t *testing.T) {
	t.Parallel()
	pregame, err := engine.NewPregame(engine.Seed{4}, 1)
	if err != nil {
		t.Fatal(err)
	}
	var unstarted engine.State = pregame
	unstarted = egStep(t, unstarted, 1, engine.AddAI{AI: engine.AI{Personality: "a", Difficulty: "b"}})
	unstarted = egStep(t, unstarted, 1, engine.Leave{})

	if got := engine.ViewFor(unstarted, engine.Spectator()).(engine.PregameView).Join; got != engine.JoinClosed {
		t.Errorf("a closed game offers join option %d, want JoinClosed", got)
	}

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
