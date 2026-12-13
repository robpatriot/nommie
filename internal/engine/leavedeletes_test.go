package engine_test

import (
	"testing"

	"github.com/robpatriot/nommie/internal/engine"
)

// leaveDeletes reads the flag in the pregame view the viewer has of state.
func leaveDeletes(t *testing.T, state engine.State, viewer engine.Viewer) bool {
	t.Helper()
	view, ok := engine.ViewFor(state, viewer).(engine.PregameView)
	if !ok {
		t.Fatalf("the view is a %T, want a PregameView", engine.ViewFor(state, viewer))
	}
	return view.LeaveDeletesGame
}

func table(t *testing.T, steps ...func(engine.State) engine.State) engine.State {
	t.Helper()
	pregame, err := engine.NewPregame(engine.Seed{1}, 7)
	if err != nil {
		t.Fatal(err)
	}
	var state engine.State = pregame
	for _, step := range steps {
		state = step(state)
	}
	return state
}

func do(t *testing.T, player engine.PlayerID, action engine.TableAction) func(engine.State) engine.State {
	return func(s engine.State) engine.State {
		t.Helper()
		next, _, err := engine.ApplyTable(s, player, action)
		if err != nil {
			t.Fatalf("player %d, %T: %v", player, action, err)
		}
		return next
	}
}

// A seated viewer who is the only human gets the flag, however many AI
// players share the table; with a second human, or with no seat, nobody does.
func TestLeaveDeletesGameInThePregameView(t *testing.T) {
	ai := engine.AI{Personality: "a", Difficulty: "b"}

	alone := table(t)
	if !leaveDeletes(t, alone, engine.ViewerFor(alone, 7)) {
		t.Error("the only human alone at the table: flag false, want true")
	}

	withAI := table(t, do(t, 7, engine.AddAI{AI: ai}), do(t, 7, engine.AddAI{AI: ai}), do(t, 7, engine.AddAI{AI: ai}))
	if !leaveDeletes(t, withAI, engine.ViewerFor(withAI, 7)) {
		t.Error("the only human among three AI players: flag false, want true")
	}
	if leaveDeletes(t, withAI, engine.ViewerFor(withAI, 99)) {
		t.Error("a visitor to a table with one human: flag true, want false")
	}
	if leaveDeletes(t, withAI, engine.Spectator()) {
		t.Error("a spectator: flag true, want false")
	}

	two := table(t, do(t, 8, engine.Join{}))
	for _, p := range []engine.PlayerID{7, 8} {
		if leaveDeletes(t, two, engine.ViewerFor(two, p)) {
			t.Errorf("player %d at a table of two humans: flag true, want false", p)
		}
	}
	if leaveDeletes(t, two, engine.ViewerFor(two, 99)) {
		t.Error("a visitor to a table of two humans: flag true, want false")
	}

	// When the other human leaves, the one who stays is the last.
	left := table(t, do(t, 8, engine.Join{}), do(t, 8, engine.Leave{}))
	if !leaveDeletes(t, left, engine.ViewerFor(left, 7)) {
		t.Error("the last human after another left: flag false, want true")
	}
	if leaveDeletes(t, left, engine.ViewerFor(left, 8)) {
		t.Error("a human who left: flag true, want false")
	}

	// A human in an AI's seat is still one of two humans.
	full := table(t,
		do(t, 7, engine.AddAI{AI: ai}), do(t, 7, engine.AddAI{AI: ai}), do(t, 7, engine.AddAI{AI: ai}),
		do(t, 8, engine.TakeAISeat{}))
	for _, p := range []engine.PlayerID{7, 8} {
		if leaveDeletes(t, full, engine.ViewerFor(full, p)) {
			t.Errorf("player %d at a full table of two humans and two AI players: flag true, want false", p)
		}
	}
}
