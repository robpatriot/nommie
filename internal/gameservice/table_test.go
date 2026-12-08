//go:build integration

package gameservice_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robpatriot/nommie/internal/ai"
	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/gameservice"
	"github.com/robpatriot/nommie/internal/storage"
)

func TestCreateGameSeatsTheHostInSeatZero(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	host := e.user()
	created, err := e.svc.CreateGame(t.Context(), host, "  Friday night  ")
	if err != nil {
		t.Fatal(err)
	}
	if created.Version != 1 {
		t.Fatalf("version %d, want 1", created.Version)
	}
	v := e.view(created.ID, host)
	if v.Name != "Friday night" || v.Version != 1 {
		t.Fatalf("view has name %q version %d, want the trimmed name at 1", v.Name, v.Version)
	}
	pregame, ok := v.View.(engine.PregameView)
	if !ok {
		t.Fatalf("a new game's view is %T, want a PregameView", v.View)
	}
	if pregame.Host != host {
		t.Fatalf("host %d, want %d", pregame.Host, host)
	}
	h, ok := pregame.Seats[0].(engine.Human)
	if !ok || h.Player != host {
		t.Fatalf("seat 0 holds %+v, want the host", pregame.Seats[0])
	}
	if !pregame.ViewerIsHost {
		t.Fatal("the host is not shown as host")
	}
	for s := 1; s < engine.Seats; s++ {
		if pregame.Seats[s] != nil {
			t.Fatalf("seat %d holds %+v, want it free", s, pregame.Seats[s])
		}
	}
}

func TestCreateGameNameLength(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	tests := []struct {
		name    string
		input   string
		invalid bool
		length  int // characters of the trimmed name, when invalid
		want    string
	}{
		{"one character", "x", false, 0, "x"},
		{"40 ASCII", strings.Repeat("a", 40), false, 0, strings.Repeat("a", 40)},
		{"41 ASCII", strings.Repeat("a", 41), true, 41, ""},
		{"40 multi-byte characters", strings.Repeat("界", 40), false, 0, strings.Repeat("界", 40)},
		{"41 multi-byte characters", strings.Repeat("界", 41), true, 41, ""},
		{"40 after trimming", "  " + strings.Repeat("b", 40) + "  ", false, 0, strings.Repeat("b", 40)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			host := e.user()
			created, err := e.svc.CreateGame(t.Context(), host, tc.input)
			if tc.invalid {
				var inv gameservice.InvalidNameError
				if !errors.As(err, &inv) {
					t.Fatalf("got %v, want an InvalidNameError", err)
				}
				if inv.Length != tc.length {
					t.Fatalf("length %d, want %d", inv.Length, tc.length)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := e.view(created.ID, host).Name; got != tc.want {
				t.Fatalf("name %q, want %q", got, tc.want)
			}
		})
	}
}

func TestViewHands(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, users := e.started(2)
	host, guest := users[0], users[1]
	stranger := e.user()

	if len(handOf(e.view(id, host).View)) == 0 {
		t.Fatal("a seated player's view has no hand")
	}
	if len(handOf(e.view(id, stranger).View)) != 0 {
		t.Fatal("a stranger's view has a hand")
	}
	e.table(id, guest, engine.Leave{})
	v := e.view(id, guest)
	if len(handOf(v.View)) != 0 {
		t.Fatal("the view of a player who left has a hand")
	}
	if _, away := viewerOf(v.View).AwayFrom(); !away {
		t.Fatal("a player who left is not shown as away from their seat")
	}
}

func TestViewMissingGame(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	_, err := e.svc.View(t.Context(), missingGame, e.user())
	if !errors.Is(err, storage.ErrNoGame) {
		t.Fatalf("got %v, want ErrNoGame", err)
	}
}

func TestAddAndChangeAIRefuseUnknownAI(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, host := e.pregame()
	unknown := engine.AI{Personality: "no-such", Difficulty: "no-such"}
	if ai.Offers(unknown.Personality, unknown.Difficulty) {
		t.Fatal("the test's unknown AI is offered")
	}
	e.table(id, host, engine.AddAI{AI: ai.Default()})

	before := e.view(id, host)
	for _, action := range []engine.TableAction{
		engine.AddAI{AI: unknown},
		engine.ChangeAI{Seat: 1, AI: unknown},
	} {
		// The version is checked first, then the game's existence, and only
		// then the action.
		_, err := e.svc.ChangeTable(t.Context(), id, host, 0, action, time.Now())
		if !errors.Is(err, gameservice.ErrNoVersion) {
			t.Fatalf("%T with no version: got %v, want ErrNoVersion", action, err)
		}
		_, err = e.svc.ChangeTable(t.Context(), id, host, before.Version-1, action, time.Now())
		var vc gameservice.VersionConflictError
		if !errors.As(err, &vc) {
			t.Fatalf("%T with a stale version: got %v, want a VersionConflictError", action, err)
		}
		_, err = e.svc.ChangeTable(t.Context(), missingGame, host, before.Version, action, time.Now())
		if !errors.Is(err, storage.ErrNoGame) {
			t.Fatalf("%T on a missing game: got %v, want ErrNoGame", action, err)
		}
		sameGame(t, e.view(id, host), before)

		_, err = e.svc.ChangeTable(t.Context(), id, host, before.Version, action, time.Now())
		var u gameservice.UnknownAIError
		if !errors.As(err, &u) {
			t.Fatalf("%T: got %v, want an UnknownAIError", action, err)
		}
		if u.Personality != unknown.Personality || u.Difficulty != unknown.Difficulty {
			t.Fatalf("%T: error names %+v", action, u)
		}
		sameGame(t, e.view(id, host), before)
	}
}

func TestLeaveStartedGameSeatsTheDefaultAI(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, users := e.started(2)
	host, guest := users[0], users[1]

	// Whatever stand-in the action carries, the default player is seated.
	other := engine.AI{Personality: "no-such", Difficulty: "no-such"}
	c := e.table(id, guest, engine.Leave{StandIn: other})
	if len(c.Events) == 0 {
		t.Fatal("leaving produced no events")
	}
	var standIns []engine.AI
	for _, o := range seatsOf(t, e.view(id, host).View) {
		if a, ok := o.(engine.AI); ok && a.Original.Player == guest {
			standIns = append(standIns, a)
		}
	}
	if len(standIns) != 1 {
		t.Fatalf("%d seats are held for the guest by an AI, want 1", len(standIns))
	}
	if d := ai.Default(); standIns[0].Personality != d.Personality || standIns[0].Difficulty != d.Difficulty {
		t.Fatalf("stand-in is %+v, want the default %+v", standIns[0], d)
	}
}

func TestLastHumanLeavingAPregameDeletesTheGame(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, host := e.pregame()
	version := e.view(id, host).Version

	c, err := e.svc.ChangeTable(t.Context(), id, host, version, engine.Leave{}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !c.Deleted || c.Version != 0 {
		t.Fatalf("got Deleted %v Version %d, want true and 0", c.Deleted, c.Version)
	}
	if !slices.ContainsFunc(c.Events, func(ev engine.Event) bool { _, ok := ev.(engine.PlayerLeft); return ok }) {
		t.Fatalf("events %+v lack the leave", c.Events)
	}

	ctx := t.Context()
	_, viewErr := e.svc.View(ctx, id, host)
	_, tableErr := e.svc.ChangeTable(ctx, id, host, version, engine.Join{}, time.Now())
	_, moveErr := e.svc.Move(ctx, id, host, version, engine.Bid{Tricks: 0}, time.Now())
	_, aiErr := e.svc.AIMove(ctx, id, time.Now())
	for name, err := range map[string]error{"View": viewErr, "ChangeTable": tableErr, "Move": moveErr, "AIMove": aiErr} {
		if !errors.Is(err, storage.ErrNoGame) {
			t.Errorf("%s on a deleted game: got %v, want ErrNoGame", name, err)
		}
	}
}

func TestPregameWithAnotherHumanIsNotDeletedWhenOneLeaves(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, host := e.pregame()
	guest := e.user()
	e.table(id, guest, engine.Join{})
	c := e.table(id, host, engine.Leave{})
	if c.Deleted || c.Version == 0 {
		t.Fatalf("got %+v, want the game kept", c)
	}
	if _, ok := e.view(id, guest).View.(engine.PregameView); !ok {
		t.Fatal("the game is gone")
	}
}

func TestLastHumanLeavingAStartedGameAbandonsIt(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, users := e.started(1)
	host := users[0]
	before := e.view(id, host).Version

	c := e.table(id, host, engine.Leave{})
	if c.Deleted {
		t.Fatal("a started game was deleted")
	}
	if c.Version != before+1 {
		t.Fatalf("version %d, want %d", c.Version, before+1)
	}
	v := e.view(id, host)
	if _, ok := v.View.(engine.AbandonedView); !ok {
		t.Fatalf("view is %T, want an AbandonedView", v.View)
	}
	if v.Version != before+1 {
		t.Fatalf("view version %d, want %d", v.Version, before+1)
	}
}

func TestSettingTheSameThingChangesNothing(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, host := e.pregame()
	e.table(id, host, engine.AddAI{AI: ai.Default()})
	e.table(id, host, engine.SetReady{Ready: true})
	// Seat 1 holds ai.Default(), and the host is ready.
	same := map[string]engine.TableAction{
		"SetReady": engine.SetReady{Ready: true},
		"ChangeAI": engine.ChangeAI{Seat: 1, AI: ai.Default()},
	}
	for name, action := range same {
		t.Run(name, func(t *testing.T) {
			before := e.view(id, host)
			c, err := e.svc.ChangeTable(t.Context(), id, host, before.Version, action, time.Now())
			if err != nil {
				t.Fatal(err)
			}
			if len(c.Events) != 0 || c.Version != before.Version || c.Deleted {
				t.Fatalf("got %+v, want no events at version %d", c, before.Version)
			}
			sameGame(t, e.view(id, host), before)

			// A stale version is refused even though nothing would change.
			_, err = e.svc.ChangeTable(t.Context(), id, host, before.Version-1, action, time.Now())
			var vc gameservice.VersionConflictError
			if !errors.As(err, &vc) {
				t.Fatalf("a stale no-op: got %v, want a VersionConflictError", err)
			}
		})
	}
}

func TestEveryChangeMovesTheVersionByOne(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, host := e.pregame()
	guest := e.user()
	version := int64(1)
	steps := []struct {
		player engine.PlayerID
		action engine.TableAction
	}{
		{guest, engine.Join{}},
		{host, engine.AddAI{AI: ai.Default()}},
		{guest, engine.SetReady{Ready: true}},
		{guest, engine.SetReady{Ready: false}},
		{host, engine.RemoveAI{Seat: 2}},
		{host, engine.RemovePlayer{Player: guest}},
	}
	for _, s := range steps {
		c, err := e.svc.ChangeTable(t.Context(), id, s.player, version, s.action, time.Now())
		if err != nil {
			t.Fatalf("%T: %v", s.action, err)
		}
		if len(c.Events) == 0 {
			t.Fatalf("%T: no events", s.action)
		}
		version++
		if c.Version != version {
			t.Fatalf("%T: version %d, want %d", s.action, c.Version, version)
		}
		if got := e.view(id, host).Version; got != version {
			t.Fatalf("%T: View reports %d, want %d", s.action, got, version)
		}
	}
}
