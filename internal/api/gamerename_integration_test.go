//go:build integration

package api_test

import (
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
)

func (g *gameEnv) rename(p *gamer, id, version int64, name string) (int64, error) {
	return gver(p, g.client.RenameGame, &nommiev1.RenameGameRequest{GameId: id, Version: version, Name: name})
}

func (g *gameEnv) mustRename(p *gamer, id int64, name string) int64 {
	g.t.Helper()
	v, err := g.rename(p, id, p.current(id), name)
	if err != nil {
		g.t.Fatalf("%s renaming game %d to %q: %v", p.name, id, name, err)
	}
	return v
}

// The host renames an unstarted game: the answer is the next version,
// GetGame shows the name, and nothing else of the game changes.
func TestTheHostRenamesAPregame(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	host, guest := g.person("Sam"), g.person("Gus")
	id, _ := host.create("Old")
	gok(guest, g.client.JoinGame, &nommiev1.JoinGameRequest{GameId: id, Version: host.current(id)})
	gok(guest, g.client.SetReady, &nommiev1.SetReadyRequest{GameId: id, Version: host.current(id), Ready: true})
	before := host.game(id)
	other, _ := guest.create("Other")
	otherBefore := guest.game(other)

	got, err := g.rename(host, id, before.GetVersion(), "New")
	if err != nil {
		t.Fatal(err)
	}
	if got != before.GetVersion()+1 {
		t.Errorf("RenameGame answered version %d, want %d", got, before.GetVersion()+1)
	}
	for _, p := range []*gamer{host, guest} {
		after := p.game(id)
		if after.GetName() != "New" || after.GetVersion() != got {
			t.Errorf("%s sees %q at version %d, want New at %d", p.name, after.GetName(), after.GetVersion(), got)
		}
	}
	// Nothing but the name and the version changed.
	want := host.game(id)
	restored := proto.Clone(want).(*nommiev1.GameSnapshot)
	restored.Name, restored.Version = before.GetName(), before.GetVersion()
	requireSnapshot(t, "the renamed game with its old name and version", restored, before)
	guest.unchanged(other, otherBefore)
}

// ---- announcements ----

// A rename that changes the name makes one announcement for the game, with the
// lobby's mark set and no users named; one that is refused makes none.
func TestARenameIsAnnouncedOnceForTheLobby(t *testing.T) {
	t.Parallel()
	g, notifier := newRecordedEnv(t)
	host, guest := g.person("Sam"), g.person("Gus")
	id, _ := host.create("Old")
	notifier.take()

	g.mustRename(host, id, "New")
	requireAnnounced(t, "a rename", notifier.take(), id, toLobby)

	if _, err := g.rename(guest, id, host.current(id), "Mine"); err == nil {
		t.Fatal("a guest renamed the game")
	}
	if _, err := g.rename(host, id, host.current(id), strings.Repeat("x", 41)); err == nil {
		t.Fatal("a long name was accepted")
	}
	requireNothingAnnounced(t, "a refused rename", notifier.take())
}

// A WatchGame stream sends a snapshot with the new name and version, and a
// WatchLobby stream its lists with the new name.
func TestARenameReachesTheStreams(t *testing.T) {
	t.Parallel()
	e := newStreamEnv(t)
	host, guest, eve := e.person("Sam"), e.person("Gus"), e.person("Eve")
	id, _ := host.create("Old")
	gok(guest, e.client.JoinGame, &nommiev1.JoinGameRequest{GameId: id, Version: host.current(id)})

	hostGame := e.watch(host, id, 0)
	guestGame := e.watch(guest, id, 0)
	hostGame.nextSnapshot()
	guestGame.nextSnapshot()
	hostLobby := e.watchLobby(host, "")
	hostLobby.requireLobby(games(id), nil, nil)
	eveLobby := e.watchLobby(eve, "")
	eveLobby.requireLobby(nil, games(id), nil)

	v := e.mustRename(host, id, "New")

	for _, w := range []struct {
		p *gamer
		w *watcher
	}{{host, hostGame}, {guest, guestGame}} {
		s := w.w.nextSnapshot()
		if s.GetName() != "New" || s.GetVersion() != v {
			t.Errorf("%s's stream sent %q at version %d, want New at %d", w.p.name, s.GetName(), s.GetVersion(), v)
		}
		requireSnapshot(t, w.p.name, s, w.p.game(id))
	}
	if lists := hostLobby.nextLists(); len(lists.GetMyGames()) != 1 || lists.GetMyGames()[0].GetName() != "New" {
		t.Errorf("the host's lobby lists %v, want the game as New", lists)
	}
	if lists := eveLobby.nextLists(); len(lists.GetGamesToJoin()) != 1 || lists.GetGamesToJoin()[0].GetName() != "New" {
		t.Errorf("a stranger's lobby lists %v, want the game to join as New", lists)
	}
}
