//go:build integration

package gameservice_test

import (
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/robpatriot/nommie/internal/ai"
	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/gameservice"
	"github.com/robpatriot/nommie/internal/storage"
)

// stored applies the actions of one player to a game through the engine and
// storage alone, so that they reach the database exactly as given, as a game
// saved by an earlier deployment would. The game service stamps nothing here.
func (e *env) stored(id storage.GameID, player engine.PlayerID, actions ...engine.TableAction) {
	e.t.Helper()
	err := pgx.BeginFunc(e.t.Context(), e.pool, func(tx pgx.Tx) error {
		g, err := storage.LoadForUpdate(e.t.Context(), tx, id)
		if err != nil {
			return err
		}
		for _, action := range actions {
			after, events, err := engine.ApplyTable(g.State, player, action)
			if err != nil {
				return err
			}
			g, err = storage.Save(e.t.Context(), tx, g, after, events, time.Now())
			if err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		e.t.Fatalf("storing %+v: %v", actions, err)
	}
}

func aiSeats(e *env, id storage.GameID, host engine.PlayerID) [engine.Seats]engine.Occupant {
	e.t.Helper()
	return seatsOf(e.t, e.view(id, host).View)
}

func TestAddAIStampsTheCurrentVersion(t *testing.T) {
	want, ok := ai.Version(ai.Reckoner)
	if !ok {
		t.Fatal("Reckoner has no version")
	}
	for _, carried := range []engine.AIVersion{{}, {Major: 9, Minor: 9}, want} {
		e := newEnv(t)
		id, host := e.pregame()
		e.table(id, host, engine.AddAI{AI: engine.AI{Personality: ai.Reckoner, Difficulty: ai.Strong, Version: carried}})
		got, ok := aiSeats(e, id, host)[1].(engine.AI)
		if !ok {
			t.Fatalf("seat 1 holds %T, want an AI", aiSeats(e, id, host)[1])
		}
		if got.Version != want {
			t.Errorf("carried %+v: the seat's version is %+v, want %+v", carried, got.Version, want)
		}
	}
}

func TestChangeAIStampsTheNewPersonalitysVersion(t *testing.T) {
	want, ok := ai.Version(ai.Random)
	if !ok {
		t.Fatal("Random has no version")
	}
	for _, carried := range []engine.AIVersion{{}, {Major: 9, Minor: 9}} {
		e := newEnv(t)
		id, host := e.pregame()
		e.table(id, host, engine.AddAI{AI: ai.Default()})
		e.table(id, host, engine.ChangeAI{Seat: 1, AI: engine.AI{Personality: ai.Random, Difficulty: ai.Strong, Version: carried}})
		got, ok := aiSeats(e, id, host)[1].(engine.AI)
		if !ok {
			t.Fatalf("seat 1 holds %T, want an AI", aiSeats(e, id, host)[1])
		}
		if got.Personality != ai.Random || got.Version != want {
			t.Errorf("carried %+v: the seat is %+v, want Random at %+v", carried, got, want)
		}
	}
}

func TestAHumanWhoLeavesAStartedGameIsReplacedByTheDefaultAtItsVersion(t *testing.T) {
	e := newEnv(t)
	id, users := e.started(2)
	leaver := users[1]
	// The action's own stand-in has neither the default's labels nor a version.
	e.table(id, leaver, engine.Leave{StandIn: engine.AI{Personality: ai.Random, Difficulty: ai.Strong}})

	def := ai.Default()
	var found bool
	for _, occupant := range aiSeats(e, id, users[0]) {
		a, ok := occupant.(engine.AI)
		if !ok || a.Original.Player != leaver {
			continue
		}
		found = true
		if a.Personality != def.Personality || a.Difficulty != def.Difficulty || a.Version != def.Version {
			t.Errorf("the stand-in is %+v, want the default %+v", a, def)
		}
	}
	if !found {
		t.Fatal("no AI stands in for the human who left")
	}
}

func TestStartGameStampsEveryAISeatWithTheCurrentVersion(t *testing.T) {
	e := newEnv(t)
	id, host := e.pregame()
	// Seated by storage with versions that differ from the code's.
	e.stored(id, host,
		engine.AddAI{AI: engine.AI{Personality: ai.Reckoner, Difficulty: ai.Strong, Version: engine.AIVersion{Major: 7, Minor: 3}, Name: "HAL"}},
		engine.AddAI{AI: engine.AI{Personality: ai.Random, Difficulty: ai.Strong, Version: engine.AIVersion{Major: 2, Minor: 10}, Name: "Ada"}},
		engine.AddAI{AI: engine.AI{Personality: ai.Reckoner, Difficulty: ai.Strong, Version: engine.AIVersion{Major: 1, Minor: 99}, Name: "Zen"}},
	)
	before := aiSeats(e, id, host)
	if got := before[1].(engine.AI).Version; got != (engine.AIVersion{Major: 7, Minor: 3}) {
		t.Fatalf("the stored seat has version %+v, want 7.3", got)
	}
	e.table(id, host, engine.SetReady{Ready: true})
	e.table(id, host, engine.StartGame{})

	view := e.view(id, host).View
	if _, started := view.(engine.PregameView); started {
		t.Fatal("the game did not start")
	}
	for seat, occupant := range aiSeats(e, id, host) {
		a, ok := occupant.(engine.AI)
		if !ok {
			continue
		}
		want, ok := ai.Version(a.Personality)
		if !ok {
			t.Fatalf("seat %d: no version for %q", seat, a.Personality)
		}
		if a.Version != want {
			t.Errorf("seat %d is at %+v, want %+v", seat, a.Version, want)
		}
	}
}

// unofferedTable returns a pregame whose host is ready, with an offered AI in
// seat 1, an AI that is not offered in seat 2 and one in seat 3, so that only
// the host's seat is a human's.
func unofferedTable(e *env) (storage.GameID, engine.PlayerID) {
	e.t.Helper()
	id, host := e.pregame()
	gone := func(personality, difficulty string) engine.AI {
		if ai.Offers(personality, difficulty) {
			e.t.Fatalf("%q at %q is offered; the test needs one that is not", personality, difficulty)
		}
		return engine.AI{Personality: personality, Difficulty: difficulty, Version: engine.AIVersion{Major: 1}, Name: "Ada"}
	}
	e.stored(id, host,
		engine.AddAI{AI: engine.AI{Personality: ai.Reckoner, Difficulty: ai.Strong, Version: engine.AIVersion{Major: 1}, Name: "HAL"}},
		engine.AddAI{AI: gone("retired", ai.Strong)},
		engine.AddAI{AI: gone(ai.Reckoner, "impossible")},
		engine.SetReady{Ready: true},
	)
	return id, host
}

func TestStartGameIsRefusedForAnAIThatIsNotOffered(t *testing.T) {
	e := newEnv(t)
	id, host := unofferedTable(e)
	before := e.view(id, host)

	_, err := e.svc.ChangeTable(e.t.Context(), id, host, before.Version, engine.StartGame{}, time.Now())
	if !errors.As(err, new(gameservice.AINotOfferedError)) {
		t.Fatalf("starting gave %v, want AINotOfferedError", err)
	}
	sameGame(t, e.view(id, host), before)
	if _, ok := before.View.(engine.PregameView); !ok {
		t.Fatalf("the view is a %T, want a pregame", before.View)
	}
	v, err := e.svc.Version(e.t.Context(), id)
	if err != nil || v != before.Version {
		t.Errorf("the game's version is %d (%v), want %d", v, err, before.Version)
	}
}

func TestStartGameStartsOnceTheUnofferedSeatsAreRemoved(t *testing.T) {
	e := newEnv(t)
	id, host := unofferedTable(e)
	e.table(id, host, engine.RemoveAI{Seat: 2})
	e.table(id, host, engine.RemoveAI{Seat: 3})
	e.table(id, host, engine.AddAI{AI: ai.Default()})
	e.table(id, host, engine.AddAI{AI: ai.Default()})
	e.table(id, host, engine.StartGame{})
	if _, pregame := e.view(id, host).View.(engine.PregameView); pregame {
		t.Fatal("the game did not start")
	}
}

func TestTheEnginesRefusalsComeBeforeTheUnofferedSeatRefusal(t *testing.T) {
	t.Run("not the host", func(t *testing.T) {
		e := newEnv(t)
		id, host := unofferedTable(e)
		// The unoffered seats fill the table; free a seat for a second human.
		e.table(id, host, engine.RemoveAI{Seat: 1})
		guest := e.user()
		e.table(id, guest, engine.Join{})
		v := e.view(id, host).Version
		_, err := e.svc.ChangeTable(e.t.Context(), id, guest, v, engine.StartGame{}, time.Now())
		if !errors.As(err, new(engine.NotHostError)) {
			t.Fatalf("a guest starting gave %v, want NotHostError", err)
		}
	})
	t.Run("a free seat", func(t *testing.T) {
		e := newEnv(t)
		id, host := unofferedTable(e)
		e.table(id, host, engine.RemoveAI{Seat: 1})
		v := e.view(id, host).Version
		_, err := e.svc.ChangeTable(e.t.Context(), id, host, v, engine.StartGame{}, time.Now())
		if !errors.As(err, new(engine.CannotStartError)) {
			t.Fatalf("starting with a free seat gave %v, want CannotStartError", err)
		}
	})
	t.Run("a human not ready", func(t *testing.T) {
		e := newEnv(t)
		id, host := unofferedTable(e)
		e.table(id, host, engine.SetReady{Ready: false})
		v := e.view(id, host).Version
		_, err := e.svc.ChangeTable(e.t.Context(), id, host, v, engine.StartGame{}, time.Now())
		if !errors.As(err, new(engine.CannotStartError)) {
			t.Fatalf("starting with a human not ready gave %v, want CannotStartError", err)
		}
	})
}

func TestAStartedGameWithAnUnofferedSeatStillPlaysIt(t *testing.T) {
	e := newEnv(t)
	id, host := e.pregame()
	gone := engine.AI{Personality: "retired", Difficulty: ai.Strong, Version: engine.AIVersion{Major: 1}, Name: "Ada"}
	reckoner := engine.AI{Personality: ai.Reckoner, Difficulty: ai.Strong, Version: engine.AIVersion{Major: 1}, Name: "HAL"}
	e.stored(id, host,
		engine.AddAI{AI: gone},
		engine.AddAI{AI: reckoner},
		engine.AddAI{AI: reckoner},
		engine.SetReady{Ready: true},
		engine.StartGame{Versions: [engine.Seats]engine.AIVersion{{}, {Major: 1}, {Major: 1}, {Major: 1}}},
	)
	const goneSeat = engine.Seat(1)
	e.advanceUntil(id, host, func(v engine.View) bool {
		seat, ok := toAct(v)
		return ok && seat == goneSeat
	})
	c := e.aiMove(id, host)
	if len(c.Events) == 0 {
		t.Fatal("the AI turn of the seat that is not offered made no move")
	}
}
