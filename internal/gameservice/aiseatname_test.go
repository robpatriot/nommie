//go:build integration

package gameservice_test

import (
	"crypto/rand"
	"slices"
	"strings"
	"testing"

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
