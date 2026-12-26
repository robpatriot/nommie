//go:build integration

package gameservice_test

import (
	"crypto/rand"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/robpatriot/nommie/internal/ai"
	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/storage"
)

// userNamed creates a user with the given display name.
func (e *env) userNamed(displayName string) engine.PlayerID {
	e.t.Helper()
	var id engine.PlayerID
	err := pgx.BeginFunc(e.t.Context(), e.pool, func(tx pgx.Tx) error {
		subject := rand.Text()
		user, err := storage.CreateUser(e.t.Context(), tx, storage.NewUser{
			Subject:     subject,
			Email:       subject + "@example.test",
			DisplayName: displayName,
		})
		id = user.ID
		return err
	})
	if err != nil {
		e.t.Fatalf("creating a user named %q: %v", displayName, err)
	}
	return id
}

// aiSeats returns the AI players of the game as the player sees them, by seat.
func (e *env) aiSeats(id storage.GameID, viewer engine.PlayerID) map[int]engine.AI {
	e.t.Helper()
	out := map[int]engine.AI{}
	for seat, occupant := range seatsOf(e.t, e.view(id, viewer).View) {
		if a, ok := occupant.(engine.AI); ok {
			out[seat] = a
		}
	}
	return out
}

func requireFreshNames(t *testing.T, what string, names []string, avoid ...string) {
	t.Helper()
	pool := ai.Names()
	for i, name := range names {
		if !slices.Contains(pool, name) {
			t.Errorf("%s: %q is not a name from the pool", what, name)
		}
		for _, other := range names[i+1:] {
			if strings.EqualFold(name, other) {
				t.Errorf("%s: %q and %q are the same name", what, name, other)
			}
		}
		for _, a := range avoid {
			if strings.EqualFold(name, a) {
				t.Errorf("%s: %q clashes with %q", what, name, a)
			}
		}
	}
}

// Criterion 5: an AI added by the host is named from the pool, and not like
// another AI seat or a person seated, whatever the case. The people's names
// are pool names in lower case, so that a draw that ignored them would
// clash in some of the games.
func TestAddAINamesTheSeatFromThePoolAndAvoidsTheTable(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	for range 40 {
		host := e.userNamed("ada")
		created, err := e.svc.CreateGame(t.Context(), host, "table", false)
		if err != nil {
			t.Fatalf("creating a game: %v", err)
		}
		id := created.ID
		guest := e.userNamed("hal")
		e.table(id, guest, engine.Join{})
		e.table(id, host, engine.AddAI{AI: ai.Default()})
		e.table(id, host, engine.AddAI{AI: ai.Default()})

		var names []string
		for _, a := range e.aiSeats(id, host) {
			names = append(names, a.Name)
		}
		if len(names) != 2 {
			t.Fatalf("%d AI seats, want 2", len(names))
		}
		requireFreshNames(t, "two AI players added", names, "ada", "hal")
	}
}

// Criterion 5: with three AI players at the table, none shares a name.
func TestThreeAddedAIPlayersHaveDifferentNames(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	for range 30 {
		id, host := e.pregame()
		for range 3 {
			e.table(id, host, engine.AddAI{AI: ai.Default()})
		}
		var names []string
		for _, a := range e.aiSeats(id, host) {
			names = append(names, a.Name)
		}
		if len(names) != 3 {
			t.Fatalf("%d AI seats, want 3", len(names))
		}
		requireFreshNames(t, "three AI players added", names)
	}
}

// Criterion 6.
func TestChangeAIKeepsTheSeatsNameThroughTheService(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, host := e.pregame()
	e.table(id, host, engine.AddAI{AI: ai.Default()})
	before := e.aiSeats(id, host)[1]
	if before.Name == "" {
		t.Fatal("the added AI has no name")
	}

	other := engine.AI{Personality: ai.Random, Difficulty: ai.Weak}
	c := e.table(id, host, engine.ChangeAI{Seat: 1, AI: other})
	if len(c.Events) == 0 {
		t.Fatal("changing the personality gave no event")
	}
	after := e.aiSeats(id, host)[1]
	if after.Personality != ai.Random || after.Difficulty != ai.Weak {
		t.Fatalf("the seat holds %+v after the change, want the new personality", after)
	}
	if after.Name != before.Name {
		t.Fatalf("the seat was named %q and is named %q after a change of personality", before.Name, after.Name)
	}

	// The labels it already has: no event, no new version.
	version := e.view(id, host).Version
	same, err := e.svc.ChangeTable(t.Context(), id, host, version, engine.ChangeAI{Seat: 1, AI: other}, time.Now())
	if err != nil {
		t.Fatalf("the same labels again: %v", err)
	}
	if len(same.Events) != 0 || same.Version != version {
		t.Fatalf("the same labels again gave events %v and version %d, want none and %d", same.Events, same.Version, version)
	}
	if got := e.aiSeats(id, host)[1].Name; got != before.Name {
		t.Fatalf("the name is %q after a change to the same labels, want %q", got, before.Name)
	}
}

// Criterion 7: removing an AI and adding another in the seat draws a name
// afresh. A name that went with the seat would be the same every time.
func TestAddAIAfterRemoveAIDrawsAFreshName(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, host := e.pregame()
	seen := map[string]bool{}
	for range 30 {
		e.table(id, host, engine.AddAI{AI: ai.Default()})
		a := e.aiSeats(id, host)[1]
		if !slices.Contains(ai.Names(), a.Name) {
			t.Fatalf("the name %q is not from the pool", a.Name)
		}
		seen[a.Name] = true
		e.table(id, host, engine.RemoveAI{Seat: 1})
	}
	if len(seen) < 2 {
		t.Fatalf("30 AI players in one seat all had the name %v: the removed seat's name was kept", seen)
	}
}

// Criterion 8: the stand-in's name is from the pool and clashes with no other
// AI seat, no person seated (the leaver included) and no person another
// stand-in plays for. The four people have pool names in lower case, so that a
// draw that ignored any of them would clash in some of the games. The leaver
// is named as the original, and takes the seat back.
func TestAStandInIsNamedAwayFromEveryNameAtTheTable(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	display := []string{"ada", "hal", "zen", "orac"}
	for range 25 {
		users := make([]engine.PlayerID, len(display))
		for i, name := range display {
			users[i] = e.userNamed(name)
		}
		created, err := e.svc.CreateGame(t.Context(), users[0], "table", false)
		if err != nil {
			t.Fatalf("creating a game: %v", err)
		}
		id := created.ID
		for _, u := range users[1:] {
			e.table(id, u, engine.Join{})
		}
		for _, u := range users {
			e.table(id, u, engine.SetReady{Ready: true})
		}
		e.table(id, users[0], engine.StartGame{})

		first, second := users[1], users[2]
		e.table(id, first, engine.Leave{})
		e.table(id, second, engine.Leave{})

		seats := e.aiSeats(id, users[0])
		var names []string
		for seat, a := range seats {
			if a.Original.Player != first && a.Original.Player != second {
				t.Fatalf("seat %d holds an AI that stands in for %d", seat, a.Original.Player)
			}
			names = append(names, a.Name)
		}
		if len(names) != 2 {
			t.Fatalf("%d stand-ins, want 2", len(names))
		}
		requireFreshNames(t, "two stand-ins", names, display...)

		for _, leaver := range []engine.PlayerID{first, second} {
			e.table(id, leaver, engine.TakeSeatBack{})
			if _, ok := viewerOf(e.view(id, leaver).View).Seat(); !ok {
				t.Fatalf("player %d did not get a seat back", leaver)
			}
		}
		if got := e.aiSeats(id, users[0]); len(got) != 0 {
			t.Fatalf("AI seats %v remain after both took their seats back", got)
		}
	}
}

// Criterion 8, with AI players already at the table: the stand-in's name is
// not the name of any of them.
func TestAStandInIsNamedAwayFromTheAIPlayersAtTheTable(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	for range 30 {
		id, users := e.started(2)
		e.table(id, users[1], engine.Leave{})
		var names []string
		for seat, a := range e.aiSeats(id, users[0]) {
			names = append(names, a.Name)
			if a.Original.Player == users[1] && seat != 1 {
				t.Fatalf("the stand-in is in seat %d, want seat 1", seat)
			}
		}
		if len(names) != 3 {
			t.Fatalf("%d AI seats, want 3", len(names))
		}
		requireFreshNames(t, "AI players and a stand-in", names)
	}
}

// Criterion 9: a person leaving an unstarted game frees the seat.
func TestLeavingAnUnstartedGameFreesTheSeatWithNoAI(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, host := e.pregame()
	guest := e.user()
	e.table(id, guest, engine.Join{})
	e.table(id, guest, engine.Leave{})
	if got := seatsOf(t, e.view(id, host).View)[1]; got != nil {
		t.Fatalf("seat 1 holds %+v after its player left an unstarted game, want it free", got)
	}
}

// Criterion 10: a start leaves every AI seat's name as it was.
func TestStartingTheGameKeepsEveryAISeatsName(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, host := e.pregame()
	for range 3 {
		e.table(id, host, engine.AddAI{AI: ai.Default()})
	}
	before := e.aiSeats(id, host)
	e.table(id, host, engine.SetReady{Ready: true})
	e.table(id, host, engine.StartGame{})
	after := e.aiSeats(id, host)
	if len(after) != 3 {
		t.Fatalf("%d AI seats after the start, want 3", len(after))
	}
	for seat, a := range before {
		if after[seat].Name != a.Name {
			t.Errorf("seat %d was named %q and is named %q after the start", seat, a.Name, after[seat].Name)
		}
	}
}
