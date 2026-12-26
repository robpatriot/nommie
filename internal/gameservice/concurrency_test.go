//go:build integration

package gameservice_test

import (
	"errors"
	"testing"
	"time"

	"github.com/robpatriot/nommie/internal/ai"
	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/gameservice"
)

type outcome struct {
	change gameservice.Change
	err    error
}

// requireOneWinner requires exactly one outcome to have succeeded, and every
// other to be a version conflict that names the version sent.
func requireOneWinner(t *testing.T, outs []outcome, sent int64) {
	t.Helper()
	wins := 0
	for i, o := range outs {
		if o.err == nil {
			wins++
			if len(o.change.Events) == 0 {
				t.Errorf("caller %d succeeded with no events", i)
			}
			continue
		}
		var vc gameservice.VersionConflictError
		if !errors.As(o.err, &vc) {
			t.Errorf("caller %d: got %v, want a VersionConflictError", i, o.err)
			continue
		}
		if vc.Sent != sent {
			t.Errorf("caller %d: conflict names sent version %d, want %d", i, vc.Sent, sent)
		}
	}
	if wins != 1 {
		t.Fatalf("%d callers succeeded, want exactly 1", wins)
	}
}

func TestStrangersJoiningTheLastSeatTogether(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, host := e.pregame()
	e.table(id, host, engine.AddAI{AI: ai.Default()})
	e.table(id, host, engine.AddAI{AI: ai.Default()})
	before := e.view(id, host)

	strangers := make([]engine.PlayerID, 4)
	for i := range strangers {
		strangers[i] = e.user()
	}
	outs := together(len(strangers), func(i int) outcome {
		c, err := e.svc.ChangeTable(t.Context(), id, strangers[i], before.Version, engine.Join{}, time.Now())
		return outcome{c, err}
	})
	requireOneWinner(t, outs, before.Version)

	after := e.view(id, host)
	if after.Version != before.Version+1 {
		t.Fatalf("version %d, want %d", after.Version, before.Version+1)
	}
	humans := 0
	for _, o := range seatsOf(t, after.View) {
		if _, ok := o.(engine.Human); ok {
			humans++
		}
	}
	if humans != 2 {
		t.Fatalf("%d humans seated, want the host and one winner", humans)
	}
}

func TestTheSameBidSentTwiceAtOnce(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, users := e.started(1)
	host := users[0]
	v := e.advanceToHuman(id, host)
	move := legalMove(t, v.View)

	outs := together(2, func(int) outcome {
		c, err := e.svc.Move(t.Context(), id, host, v.Version, move, time.Now())
		return outcome{c, err}
	})
	requireOneWinner(t, outs, v.Version)
	if got := e.view(id, host).Version; got != v.Version+1 {
		t.Fatalf("version %d, want %d", got, v.Version+1)
	}
}
