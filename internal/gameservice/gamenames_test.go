//go:build integration

package gameservice_test

import (
	"crypto/rand"
	"maps"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/robpatriot/nommie/internal/ai"
	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/gameservice"
	"github.com/robpatriot/nommie/internal/storage"
)

// userCalled creates a user whose display name is the one given.
func (e *env) userCalled(display string) engine.PlayerID {
	e.t.Helper()
	var id engine.PlayerID
	err := pgx.BeginFunc(e.t.Context(), e.pool, func(tx pgx.Tx) error {
		subject := rand.Text()
		user, err := storage.CreateUser(e.t.Context(), tx, storage.NewUser{
			Subject: subject, Email: subject + "@example.test", DisplayName: display,
		})
		id = user.ID
		return err
	})
	if err != nil {
		e.t.Fatalf("creating the user %q: %v", display, err)
	}
	return id
}

// A game left unnamed, or named with blanks, is named after its host.
func TestCreateGameDefaultName(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	for _, display := range []string{
		"Hana",
		strings.Repeat("a", 20), // the longest display name there is
		strings.Repeat("界", 20), // 20 characters, 60 bytes
	} {
		for _, name := range []string{"", " ", "   \t\n  "} {
			host := e.userCalled(display)
			created, err := e.svc.CreateGame(t.Context(), host, name)
			if err != nil {
				t.Fatalf("host %q, name %q: %v", display, name, err)
			}
			got := e.view(created.ID, host).Name
			if want := display + "'s game"; got != want {
				t.Errorf("host %q, name %q: the game is named %q, want %q", display, name, got, want)
			}
			if n := utf8.RuneCountInString(got); n > gameservice.MaxNameLength {
				t.Errorf("the default name has %d characters, over the limit of %d", n, gameservice.MaxNameLength)
			}
		}
	}
}

// A name that is given is kept, whatever the host is called.
func TestCreateGameKeepsAGivenName(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	host := e.userCalled("Hana")
	created, err := e.svc.CreateGame(t.Context(), host, " Friday ")
	if err != nil {
		t.Fatal(err)
	}
	if got := e.view(created.ID, host).Name; got != "Friday" {
		t.Errorf("name %q, want Friday", got)
	}
}

// A view names everyone it shows: the humans seated and the people whose seats
// an AI player holds, each by the display name now stored. Nobody else is
// named, the viewer included when they have no seat.
func TestViewedNames(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	host, guest, stranger := e.userCalled("Hana"), e.userCalled("Bo"), e.userCalled("Eve")
	created, err := e.svc.CreateGame(t.Context(), host, "table")
	if err != nil {
		t.Fatal(err)
	}
	id := created.ID
	e.table(id, guest, engine.Join{})
	e.table(id, host, engine.AddAI{AI: ai.Default()})

	names := func(viewer engine.PlayerID) map[engine.PlayerID]string { return e.view(id, viewer).Names }
	want := map[engine.PlayerID]string{host: "Hana", guest: "Bo"}
	for who, viewer := range map[string]engine.PlayerID{"a seated player": guest, "a stranger": stranger} {
		if got := names(viewer); !maps.Equal(got, want) {
			t.Errorf("in the pregame, for %s: names %v, want %v", who, got, want)
		}
	}

	// An AI plays for a person who left, and the person is named.
	e.table(id, host, engine.AddAI{AI: ai.Default()})
	e.table(id, host, engine.SetReady{Ready: true})
	e.table(id, guest, engine.SetReady{Ready: true})
	e.table(id, host, engine.StartGame{})
	e.table(id, guest, engine.Leave{})
	if got := names(stranger); !maps.Equal(got, want) {
		t.Errorf("after the guest left, names %v, want %v: the AI in the seat is playing for them", got, want)
	}

	// The names are those stored when the game is read.
	if _, err := e.pool.Exec(t.Context(), "UPDATE users SET display_name = 'Bobby' WHERE id = $1", int64(guest)); err != nil {
		t.Fatal(err)
	}
	if got := names(stranger)[guest]; got != "Bobby" {
		t.Errorf("after the guest was renamed their name is %q, want Bobby", got)
	}
}

// An abandoned game still names who was at the table.
func TestViewedNamesOfAnAbandonedGame(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	host := e.userCalled("Hana")
	created, err := e.svc.CreateGame(t.Context(), host, "table")
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		e.table(created.ID, host, engine.AddAI{AI: ai.Default()})
	}
	e.table(created.ID, host, engine.SetReady{Ready: true})
	e.table(created.ID, host, engine.StartGame{})
	e.table(created.ID, host, engine.Leave{})
	v := e.view(created.ID, e.user())
	if _, ok := v.View.(engine.AbandonedView); !ok {
		t.Fatalf("the game is %T, want it abandoned", v.View)
	}
	if want := map[engine.PlayerID]string{host: "Hana"}; !maps.Equal(v.Names, want) {
		t.Errorf("names %v, want %v", v.Names, want)
	}
}
