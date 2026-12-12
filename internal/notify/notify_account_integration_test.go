//go:build integration

package notify_test

import (
	"testing"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/notify"
	"github.com/robpatriot/nommie/internal/testdb"
)

func userChanged(t *testing.T, n *notify.Postgres, id engine.PlayerID, lobby bool) {
	t.Helper()
	if err := n.UserChanged(t.Context(), id, lobby); err != nil {
		t.Fatalf("announcing that user %d changed: %v", id, err)
	}
}

// A change of a user announced through one process wakes the user's watcher
// held by another, and no watcher of another user or of any game. Without the
// lobby's mark no lobby watcher is woken.
func TestAUserChangedWakesThatUsersWatcherInAnotherProcess(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	heard, speaker := notify.New(pool, quiet()), second(t, pool)
	named, stopNamed := heard.WatchUser(5)
	defer stopNamed()
	other, stopOther := heard.WatchUser(6)
	defer stopOther()
	game5, stopGame5 := heard.WatchGame(5)
	defer stopGame5()
	game1, stopGame1 := heard.WatchGame(1)
	defer stopGame1()
	lobby, stopLobby := heard.WatchLobby()
	defer stopLobby()
	marker, stopMarker := heard.WatchUser(9)
	defer stopMarker()
	listening(t, heard, named, other, game5, game1, lobby, marker)

	userChanged(t, speaker, 5, false)
	receive(t, named)

	// Heard after the first, so the first has been dealt with.
	userChanged(t, speaker, 9, false)
	receive(t, marker)
	requireQuiet(t, "the watcher of another user", other)
	requireQuiet(t, "a game watcher of the same number as the user", game5)
	requireQuiet(t, "a game watcher", game1)
	requireQuiet(t, "a lobby watcher, without the lobby's mark", lobby)
	requireQuiet(t, "the named user's watcher after its one wake-up", named)
}

// With the lobby's mark the lobby's watchers are woken too, and the user's.
func TestAUserChangedWithTheLobbyMarkWakesLobbyWatchers(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	heard, speaker := notify.New(pool, quiet()), second(t, pool)
	named, stopNamed := heard.WatchUser(5)
	defer stopNamed()
	other, stopOther := heard.WatchUser(6)
	defer stopOther()
	game, stopGame := heard.WatchGame(5)
	defer stopGame()
	lobby, stopLobby := heard.WatchLobby()
	defer stopLobby()
	lobby2, stopLobby2 := heard.WatchLobby()
	defer stopLobby2()
	marker, stopMarker := heard.WatchUser(9)
	defer stopMarker()
	listening(t, heard, named, other, game, lobby, lobby2, marker)

	userChanged(t, speaker, 5, true)
	receive(t, named)
	receive(t, lobby)
	receive(t, lobby2)

	userChanged(t, speaker, 9, false)
	receive(t, marker)
	requireQuiet(t, "the watcher of another user", other)
	requireQuiet(t, "a game watcher", game)
}

// The process that announces hears its own announcement.
func TestAUserChangedWakesTheProcessThatMadeIt(t *testing.T) {
	t.Parallel()
	n := notify.New(testdb.New(t), quiet())
	user, stop := n.WatchUser(5)
	defer stop()
	lobby, stopLobby := n.WatchLobby()
	defer stopLobby()
	listening(t, n, user, lobby)

	userChanged(t, n, 5, true)
	receive(t, user)
	receive(t, lobby)
}

// A watcher is woken only by announcements, as a game is not a user: user 7
// changing does not wake game 7.
func TestAUserChangedIsNotAGameChanged(t *testing.T) {
	t.Parallel()
	n := notify.New(testdb.New(t), quiet())
	game, stopGame := n.WatchGame(7)
	defer stopGame()
	marker, stopMarker := n.WatchUser(8)
	defer stopMarker()
	listening(t, n, game, marker)

	userChanged(t, n, 7, true)
	userChanged(t, n, 8, false)
	receive(t, marker)
	requireQuiet(t, "the watcher of game 7", game)
}
