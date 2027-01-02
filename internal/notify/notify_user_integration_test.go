//go:build integration

package notify_test

import (
	"testing"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/notify"
	"github.com/robpatriot/nommie/internal/storage"
	"github.com/robpatriot/nommie/internal/testdb"
)

// The helpers of notify_integration_test.go apply: a wake-up is waited for on
// a channel, and quiet is shown only after a later announcement, heard in the
// order made, has been dealt with.

func announceTo(t *testing.T, n *notify.Postgres, id storage.GameID, waited ...engine.PlayerID) {
	t.Helper()
	if err := n.GameChanged(t.Context(), id, waited, false); err != nil {
		t.Fatalf("announcing game %d to %v: %v", id, waited, err)
	}
}

// An announcement wakes every watcher of each user it names, and of no other;
// and it still wakes the game's own watchers.
func TestAnAnnouncementWakesTheUsersNamedAndNoOther(t *testing.T) {
	t.Parallel()
	n := notify.New(testdb.New(t), quiet())
	u1, stop1 := n.WatchUser(1)
	defer stop1()
	again1, stopAgain1 := n.WatchUser(1)
	defer stopAgain1()
	u2, stop2 := n.WatchUser(2)
	defer stop2()
	u3, stop3 := n.WatchUser(3)
	defer stop3()
	game, stopGame := n.WatchGame(7)
	defer stopGame()
	listening(t, n, u1, again1, u2, u3, game)

	announceTo(t, n, 7, 1, 2)
	receive(t, u1)
	receive(t, again1)
	receive(t, u2)
	receive(t, game)

	// Heard after the first, so the first has been dealt with.
	announceTo(t, n, 8, 1)
	receive(t, u1)
	requireQuiet(t, "the watcher of a user not named", u3)
	requireQuiet(t, "the watcher of game 7 by an announcement of game 8", game)
	requireQuiet(t, "the second watcher after its one wake-up", u2)
}

// After the listening connection is lost and replaced, user watchers are woken
// as game watchers are, and announcements are heard again.
func TestUserWatchersAreWokenWhenTheListenerIsReplaced(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	n := notify.New(pool, quiet())
	one, stopOne := n.WatchUser(1)
	defer stopOne()
	two, stopTwo := n.WatchUser(2)
	defer stopTwo()
	game, stopGame := n.WatchGame(7)
	defer stopGame()
	listening(t, n, one, two, game)

	pids := listenerPIDs(t, pool)
	if len(pids) != 1 {
		t.Fatalf("%d listening connections, want 1", len(pids))
	}
	var ended bool
	if err := pool.QueryRow(t.Context(), "SELECT pg_terminate_backend($1)", pids[0]).Scan(&ended); err != nil || !ended {
		t.Fatalf("ending the listener's connection: %v (ended %v)", err, ended)
	}
	receive(t, one)
	receive(t, two)
	receive(t, game)

	announceTo(t, n, 9, 2)
	receive(t, two)
	requireQuiet(t, "the watcher of user 1", one)
}
