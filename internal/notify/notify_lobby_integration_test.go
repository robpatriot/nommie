//go:build integration

package notify_test

import (
	"testing"

	"github.com/robpatriot/nommie/internal/notify"
	"github.com/robpatriot/nommie/internal/storage"
	"github.com/robpatriot/nommie/internal/testdb"
)

// The helpers of notify_integration_test.go apply: a wake-up is waited for on
// a channel, and quiet is shown only after a later announcement, heard in the
// order made, has been dealt with.

func announceToLobby(t *testing.T, n *notify.Postgres, id storage.GameID) {
	t.Helper()
	if err := n.GameChanged(t.Context(), id, nil, true); err != nil {
		t.Fatalf("announcing game %d to the lobby: %v", id, err)
	}
}

// An announcement marked for the lobby wakes every lobby watcher, in every
// process, and still wakes the game's own watchers. One not marked wakes no
// lobby watcher.
func TestOnlyAnAnnouncementMarkedForTheLobbyWakesIt(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	a, b := notify.New(pool, quiet()), second(t, pool)
	lobbyA, stopA := a.WatchLobby()
	defer stopA()
	lobbyA2, stopA2 := a.WatchLobby()
	defer stopA2()
	lobbyB, stopB := b.WatchLobby()
	defer stopB()
	game, stopGame := a.WatchGame(7)
	defer stopGame()
	listening(t, a, lobbyA, lobbyA2, game)
	listening(t, b, lobbyB)

	announceToLobby(t, a, 7)
	receive(t, lobbyA)
	receive(t, lobbyA2)
	receive(t, lobbyB)
	receive(t, game)

	announce(t, a, 7)
	receive(t, game)
	// Heard after the unmarked one, so that one has been dealt with.
	marker, stopMarker := a.WatchGame(8)
	defer stopMarker()
	markerB, stopMarkerB := b.WatchGame(8)
	defer stopMarkerB()
	announce(t, a, 8)
	receive(t, marker)
	receive(t, markerB)
	requireQuiet(t, "a lobby watcher, by an announcement not marked for it", lobbyA)
	requireQuiet(t, "a lobby watcher of another process, by one not marked", lobbyB)
}

// An ended watch of the lobby is not woken, and the lobby may be watched
// again.
func TestAStoppedLobbyWatchIsNotWoken(t *testing.T) {
	t.Parallel()
	n := notify.New(testdb.New(t), quiet())
	kept, stopKept := n.WatchLobby()
	defer stopKept()
	ended, stopEnded := n.WatchLobby()
	listening(t, n, kept, ended)

	stopEnded()
	announceToLobby(t, n, 1)
	receive(t, kept)
	announceToLobby(t, n, 2)
	receive(t, kept)
	requireQuiet(t, "the ended watch", ended)

	again, stopAgain := n.WatchLobby()
	defer stopAgain()
	announceToLobby(t, n, 3)
	receive(t, again)
}

// Whenever the listener connects every lobby watcher is woken, with no
// announcement made, because what was announced while nothing listened is
// lost.
func TestEveryLobbyWatcherIsWokenWhenTheListenerConnects(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	n := notify.New(pool, quiet())
	lobby, stop := n.WatchLobby()
	defer stop()
	requireQuiet(t, "a lobby watcher before the listener connected", lobby)
	listening(t, n, lobby)

	pids := listenerPIDs(t, pool)
	if len(pids) != 1 {
		t.Fatalf("%d listening connections, want 1", len(pids))
	}
	var ended bool
	if err := pool.QueryRow(t.Context(), "SELECT pg_terminate_backend($1)", pids[0]).Scan(&ended); err != nil || !ended {
		t.Fatalf("ending the listener's connection: %v (ended %v)", err, ended)
	}
	receive(t, lobby)
}
