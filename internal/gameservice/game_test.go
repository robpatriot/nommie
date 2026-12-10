//go:build integration

package gameservice_test

import (
	"testing"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/gameservice"
)

func TestAWholeGameThroughTheService(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, users := e.started(1)
	host := users[0]

	v := e.view(id, host)
	version := v.Version
	const limit = 5000
	for range limit {
		if v.Version != version {
			t.Fatalf("View reports version %d, want %d", v.Version, version)
		}
		if _, done := v.View.(engine.FinishedView); done {
			break
		}
		seat, ok := toAct(v.View)
		if !ok {
			t.Fatalf("no one is to act in a %T", v.View)
		}
		if mine, _ := viewerOf(v.View).Seat(); mine == seat {
			// The host's own turn: AIMove changes nothing, and the host moves.
			if c := e.aiMove(id, host); len(c.Events) != 0 {
				t.Fatalf("AIMove made a move on the host's turn")
			}
		}
		var c gameservice.Change
		c, v = e.step(id, host, v)
		if len(c.Events) == 0 {
			t.Fatal("a move returned no events")
		}
		version++
		if c.Version != version {
			t.Fatalf("change reports version %d, want %d", c.Version, version)
		}
	}

	end := e.view(id, host)
	fin, ok := end.View.(engine.FinishedView)
	if !ok {
		t.Fatalf("the game did not finish in %d steps; view is %T", limit, end.View)
	}
	if len(fin.Completed) != engine.Rounds {
		t.Fatalf("%d rounds completed, want %d", len(fin.Completed), engine.Rounds)
	}
	if end.Version != version {
		t.Fatalf("final version %d, want %d", end.Version, version)
	}

	// A finished game takes no more AI moves.
	c := e.aiMove(id, host)
	if len(c.Events) != 0 || c.Version != version {
		t.Fatalf("AIMove on a finished game gave %+v", c)
	}
}
