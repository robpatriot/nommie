//go:build integration

package gameservice_test

import (
	"errors"
	"testing"
	"time"

	"github.com/robpatriot/nommie/internal/ai"
	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/gameservice"
	"github.com/robpatriot/nommie/internal/storage"
)

func TestChangeWithoutAVersionIsRefused(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, users := e.started(1)
	host := users[0]
	before := e.view(id, host)

	_, err := e.svc.ChangeTable(t.Context(), id, host, 0, engine.SetReady{Ready: false}, time.Now())
	if !errors.Is(err, gameservice.ErrNoVersion) {
		t.Fatalf("ChangeTable: got %v, want ErrNoVersion", err)
	}
	_, err = e.svc.Move(t.Context(), id, host, 0, engine.Bid{Tricks: 0}, time.Now())
	if !errors.Is(err, gameservice.ErrNoVersion) {
		t.Fatalf("Move: got %v, want ErrNoVersion", err)
	}
	sameGame(t, e.view(id, host), before)
}

func TestEveryOtherVersionConflicts(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, host := e.pregame()
	for range 3 {
		e.table(id, host, engine.AddAI{AI: ai.Default()})
	}
	before := e.view(id, host)
	if before.Version != 4 {
		t.Fatalf("version %d, want 4", before.Version)
	}
	for _, sent := range []int64{1, 2, 3, 5, 6, 1000, -1} {
		_, err := e.svc.ChangeTable(t.Context(), id, host, sent, engine.SetReady{Ready: true}, time.Now())
		var vc gameservice.VersionConflictError
		if !errors.As(err, &vc) {
			t.Fatalf("version %d: got %v, want a VersionConflictError", sent, err)
		}
		if vc.Sent != sent || vc.Current != before.Version {
			t.Fatalf("version %d: error is %+v, want Sent %d Current %d", sent, vc, sent, before.Version)
		}
		sameGame(t, e.view(id, host), before)
	}

	// The same holds for a move.
	e.table(id, host, engine.SetReady{Ready: true})
	e.table(id, host, engine.StartGame{})
	started := e.view(id, host)
	for _, sent := range []int64{1, started.Version - 1, started.Version + 1} {
		_, err := e.svc.Move(t.Context(), id, host, sent, engine.Bid{Tricks: 0}, time.Now())
		var vc gameservice.VersionConflictError
		if !errors.As(err, &vc) {
			t.Fatalf("move at version %d: got %v, want a VersionConflictError", sent, err)
		}
		if vc.Sent != sent || vc.Current != started.Version {
			t.Fatalf("move at version %d: error is %+v", sent, vc)
		}
		sameGame(t, e.view(id, host), started)
	}
}

func TestRepeatedRequestIsNotAppliedTwice(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, host := e.pregame()
	guest := e.user()
	c, err := e.svc.ChangeTable(t.Context(), id, guest, 1, engine.Join{}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	after := e.view(id, host)
	if after.Version != c.Version {
		t.Fatalf("version %d, want %d", after.Version, c.Version)
	}
	_, err = e.svc.ChangeTable(t.Context(), id, guest, 1, engine.Join{}, time.Now())
	var vc gameservice.VersionConflictError
	if !errors.As(err, &vc) {
		t.Fatalf("got %v, want a VersionConflictError", err)
	}
	sameGame(t, e.view(id, host), after)
}

func TestRepeatedMoveIsNotAppliedTwice(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, users := e.started(1)
	host := users[0]
	v := e.advanceToHuman(id, host)
	move := legalMove(t, v.View)
	if _, err := e.svc.Move(t.Context(), id, host, v.Version, move, time.Now()); err != nil {
		t.Fatal(err)
	}
	after := e.view(id, host)
	_, err := e.svc.Move(t.Context(), id, host, v.Version, move, time.Now())
	var vc gameservice.VersionConflictError
	if !errors.As(err, &vc) {
		t.Fatalf("got %v, want a VersionConflictError", err)
	}
	sameGame(t, e.view(id, host), after)
}

func TestRefusedChangeLeavesTheGameAsItWas(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, host := e.pregame()
	guest := e.user()
	e.table(id, guest, engine.Join{})
	before := e.view(id, host)

	// Only the host may add an AI player.
	_, err := e.svc.ChangeTable(t.Context(), id, guest, before.Version, engine.AddAI{AI: ai.Default()}, time.Now())
	var rule engine.RuleError
	if !errors.As(err, &rule) {
		t.Fatalf("got %v, want a rule error", err)
	}
	sameGame(t, e.view(id, host), before)
}

func TestMoveRuleErrorsPassThrough(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, users := e.started(1)
	host := users[0]
	before := e.view(id, host)

	// A bid no one may make, whoever is to act: out of turn, or out of range.
	_, err := e.svc.Move(t.Context(), id, host, before.Version, engine.Bid{Tricks: 99}, time.Now())
	var rule engine.RuleError
	if !errors.As(err, &rule) {
		t.Fatalf("got %v, want a rule error", err)
	}
	sameGame(t, e.view(id, host), before)

	// A card in the bidding phase belongs to another phase.
	_, err = e.svc.Move(t.Context(), id, host, before.Version, engine.PlayCard{Card: engine.Card{Rank: engine.Ace, Suit: engine.Spades}}, time.Now())
	if !errors.As(err, &rule) {
		t.Fatalf("a card in the bidding: got %v, want a rule error", err)
	}
	sameGame(t, e.view(id, host), before)
}

func TestMoveOutOfTurn(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, users := e.started(1)
	host := users[0]
	// Play on until an AI player is to act, so that the host moves out of turn.
	v := e.advanceUntil(id, host, func(v engine.View) bool {
		seat, ok := toAct(v)
		mine, _ := viewerOf(v).Seat()
		return ok && seat != mine
	})
	var action engine.Action
	switch view := v.View.(type) {
	case engine.BiddingView:
		action = engine.Bid{Tricks: 0}
	case engine.TrumpSelectionView:
		action = engine.ChooseTrump{Trump: engine.TrumpClubs}
	case engine.PlayingView:
		action = engine.PlayCard{Card: view.Hand[0]}
	case engine.PregameView, engine.FinishedView, engine.AbandonedView:
		t.Fatalf("unexpected view %T", v.View)
	}
	_, err := e.svc.Move(t.Context(), id, host, v.Version, action, time.Now())
	var rule engine.RuleError
	if !errors.As(err, &rule) {
		t.Fatalf("got %v, want a rule error", err)
	}
	if _, playing := v.View.(engine.PlayingView); !playing {
		var out engine.OutOfTurnError
		if !errors.As(err, &out) {
			t.Fatalf("got %v, want an OutOfTurnError", err)
		}
	}
	sameGame(t, e.view(id, host), v)
}

func TestMoveByANonMemberIsNotSeated(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, users := e.started(2)
	guest := users[1]
	stranger := e.user()
	before := e.view(id, users[0])

	for _, player := range []engine.PlayerID{stranger} {
		_, err := e.svc.Move(t.Context(), id, player, before.Version, engine.Bid{Tricks: 0}, time.Now())
		var ns engine.NotSeatedError
		if !errors.As(err, &ns) || ns.Player != player {
			t.Fatalf("stranger: got %v, want NotSeatedError for %d", err, player)
		}
	}
	// Someone who left their seat to an AI is not seated either.
	e.table(id, guest, engine.Leave{})
	left := e.view(id, users[0])
	_, err := e.svc.Move(t.Context(), id, guest, left.Version, engine.Bid{Tricks: 0}, time.Now())
	var ns engine.NotSeatedError
	if !errors.As(err, &ns) {
		t.Fatalf("a player who left: got %v, want a NotSeatedError", err)
	}
	sameGame(t, e.view(id, users[0]), left)
}

func TestMissingGameIsNotAVersionConflict(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	player := e.user()
	ctx := t.Context()
	_, tableErr := e.svc.ChangeTable(ctx, missingGame, player, 7, engine.Join{}, time.Now())
	_, moveErr := e.svc.Move(ctx, missingGame, player, 7, engine.Bid{Tricks: 0}, time.Now())
	_, aiErr := e.svc.AIMove(ctx, missingGame, time.Now())
	for name, err := range map[string]error{"ChangeTable": tableErr, "Move": moveErr, "AIMove": aiErr} {
		if !errors.Is(err, storage.ErrNoGame) {
			t.Errorf("%s: got %v, want ErrNoGame", name, err)
		}
		var vc gameservice.VersionConflictError
		if errors.As(err, &vc) {
			t.Errorf("%s: got a version conflict", name)
		}
	}
}

func TestAIMoveWhereNoAIIsToAct(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, host := e.pregame()

	check := func(label string) {
		t.Helper()
		before := e.view(id, host)
		c, err := e.svc.AIMove(t.Context(), id, time.Now())
		if err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		if len(c.Events) != 0 || c.Version != before.Version || c.Deleted {
			t.Fatalf("%s: got %+v, want no events at version %d", label, c, before.Version)
		}
		sameGame(t, e.view(id, host), before)
	}
	check("pregame")

	id, users := e.started(1)
	host = users[0]
	e.advanceToHuman(id, host)
	check("a human's turn")
}
