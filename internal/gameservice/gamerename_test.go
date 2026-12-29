//go:build integration

package gameservice_test

import (
	"errors"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/ai"
	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/gameservice"
	"github.com/robpatriot/nommie/internal/nametext"
	"github.com/robpatriot/nommie/internal/storage"
)

// namedGame creates an unstarted game of the given name, hosted by a user
// of the given display name.
func (e *env) namedGame(display, name string) (storage.GameID, engine.PlayerID) {
	e.t.Helper()
	host := e.userCalled(display)
	created, err := e.svc.CreateGame(e.t.Context(), host, name, false)
	if err != nil {
		e.t.Fatalf("creating a game: %v", err)
	}
	return created.ID, host
}

// A rename by the host of an unstarted game moves the version by one, asks
// for the lobby's lists and nothing else, and changes nothing but the name
// and the version.
func TestRenameByTheHost(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, host := e.namedGame("Sam", "Old")
	guest := e.user()
	e.table(id, guest, engine.Join{})
	e.table(id, host, engine.AddAI{AI: ai.Default()})
	e.table(id, guest, engine.SetReady{Ready: true})
	before := e.view(id, host)

	change, err := e.svc.Rename(t.Context(), id, host, before.Version, "New")
	if err != nil {
		t.Fatal(err)
	}
	if change.Version != before.Version+1 {
		t.Errorf("Rename answered version %d, want %d", change.Version, before.Version+1)
	}
	if !change.Lobby || len(change.Events) != 0 || len(change.Waited) != 0 || change.AIDue || change.Deleted {
		t.Errorf("Rename answered %+v, want only Lobby set", change)
	}
	after := e.view(id, host)
	if after.Name != "New" || after.Version != before.Version+1 {
		t.Errorf("the game is %q at version %d, want New at %d", after.Name, after.Version, before.Version+1)
	}
	// Seats, readiness, the host and the phase are as before.
	after.Name, after.Version = before.Name, before.Version
	sameGame(t, after, before)
	// The guest sees the same name.
	if got := e.view(id, guest).Name; got != "New" {
		t.Errorf("the guest sees %q, want New", got)
	}
}

// A blank name names the game after its host, as creating does.
func TestRenameToBlankNamesTheGameAfterItsHost(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	for _, blank := range []string{"", " ", "  \t\n "} {
		id, host := e.namedGame("Sam", "Old")
		if _, err := e.svc.Rename(t.Context(), id, host, 1, blank); err != nil {
			t.Fatalf("blank %q: %v", blank, err)
		}
		if got := e.view(id, host).Name; got != "Sam's game" {
			t.Errorf("blank %q: the name is %q, want Sam's game", blank, got)
		}
	}
}

// After the host leaves, the game is named after the host who renames it.
func TestRenameToBlankUsesTheCurrentHost(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, host := e.namedGame("Sam", "Old")
	guest := e.userCalled("Bo")
	e.table(id, guest, engine.Join{})
	e.table(id, host, engine.Leave{})
	v := e.view(id, guest).Version
	if _, err := e.svc.Rename(t.Context(), id, guest, v, ""); err != nil {
		t.Fatal(err)
	}
	if got := e.view(id, guest).Name; got != "Bo's game" {
		t.Errorf("the name is %q, want Bo's game", got)
	}
}

// A rename that leaves the name as stored keeps the version and asks for
// nothing to be announced.
func TestRenameToTheSameNameChangesNothing(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, host := e.namedGame("Sam", "")
	before := e.view(id, host)
	if before.Name != "Sam's game" {
		t.Fatalf("the game is named %q, want Sam's game", before.Name)
	}
	for _, name := range []string{"", "  ", "Sam's game", " Sam's game "} {
		change, err := e.svc.Rename(t.Context(), id, host, before.Version, name)
		if err != nil {
			t.Fatalf("name %q: %v", name, err)
		}
		if change.Version != before.Version || change.Lobby || len(change.Events) != 0 || len(change.Waited) != 0 || change.AIDue {
			t.Errorf("name %q: Rename answered %+v, want the same version and nothing else", name, change)
		}
		sameGame(t, e.view(id, host), before)
	}
}

// A game that has started is refused even to its host.
func TestRenameRefusedOnceTheGameHasStarted(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, users := e.started(2)
	before := e.view(id, users[0])
	_, err := e.svc.Rename(t.Context(), id, users[0], before.Version, "Mine")
	var refusal engine.NotInPregameError
	if !errors.As(err, &refusal) {
		t.Errorf("renaming a started game: %v, want NotInPregameError", err)
	}
	sameGame(t, e.view(id, users[0]), before)
}

// Whoever is not the host is refused, an admin and a seated player included.
func TestRenameRefusedToThoseWhoAreNotTheHost(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, host := e.namedGame("Sam", "Old")
	guest := e.user()
	e.table(id, guest, engine.Join{})
	admin, stranger := e.user(), e.user()
	e.makeAdmin(admin)
	before := e.view(id, host)
	for who, p := range map[string]engine.PlayerID{"a seated player": guest, "an admin": admin, "a stranger": stranger} {
		_, err := e.svc.Rename(t.Context(), id, p, before.Version, "Mine")
		var notHost engine.NotHostError
		if !errors.As(err, &notHost) {
			t.Errorf("Rename by %s: %v, want NotHostError", who, err)
		}
	}
	sameGame(t, e.view(id, host), before)
}

// A rename by the host stores the trimmed name, or the host's default for a
// blank one, and is refused over 40 characters or with a hidden character, for
// any text.
func TestRenameStoresTheNameRuleForAnyText(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, host := e.namedGame("Sam", "start")
	mixed := rapid.Custom(func(rt *rapid.T) string {
		return strings.Join(rapid.SliceOfN(rapid.SampledFrom([]string{
			"a", "B", " ", "\t", "é", "日", "\x00", "\u200b", "\u200d", "\ufe0f", "\u202e", "\u3164",
			"\u2764\ufe0f", "\U0001f468\u200d\U0001f469", "\U0001f600",
		}), 0, 12).Draw(rt, "parts"), "")
	})
	rapid.Check(t, func(rt *rapid.T) {
		text := rapid.OneOf(rapid.String(), mixed).Draw(rt, "name")
		before, err := e.svc.View(t.Context(), id, host)
		if err != nil {
			rt.Fatal(err)
		}
		want := strings.TrimSpace(text)
		tooLong := utf8.RuneCountInString(want) > 40
		// nametext has its own tests against the rule; a control character is
		// hidden whatever it says.
		hidden := nametext.Check(want) != nil || strings.ContainsFunc(want, unicode.IsControl)
		if want == "" {
			want = "Sam's game"
		}

		change, err := e.svc.Rename(t.Context(), id, host, before.Version, text)
		after, verr := e.svc.View(t.Context(), id, host)
		if verr != nil {
			rt.Fatal(verr)
		}
		if tooLong || hidden {
			var invalid gameservice.InvalidNameError
			if tooLong && !errors.As(err, &invalid) {
				rt.Fatalf("name %q: %v, want InvalidNameError", text, err)
			}
			if !tooLong && !errors.Is(err, nametext.ErrHidden) {
				rt.Fatalf("name %q holds a hidden character: %v, want nametext.ErrHidden", text, err)
			}
			if after.Name != before.Name || after.Version != before.Version {
				rt.Fatalf("a refused rename changed the game from %q at %d to %q at %d", before.Name, before.Version, after.Name, after.Version)
			}
			return
		}
		if err != nil {
			rt.Fatalf("name %q: %v", text, err)
		}
		if after.Name != want {
			rt.Fatalf("name %q was stored as %q, want %q", text, after.Name, want)
		}
		wantVersion := before.Version
		if want != before.Name {
			wantVersion++
		}
		if change.Version != wantVersion || after.Version != wantVersion || change.Lobby != (want != before.Name) {
			rt.Fatalf("name %q from %q: answered %+v, game at %d, want version %d", text, before.Name, change, after.Version, wantVersion)
		}
	})
}
