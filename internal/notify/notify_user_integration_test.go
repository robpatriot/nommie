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

// An announcement wakes the watcher of each user it names, and of no other;
// and it still wakes the game's own watchers.
func TestAnAnnouncementWakesTheUsersNamedAndNoOther(t *testing.T) {
	t.Parallel()
	n := notify.New(testdb.New(t), quiet())
	u1, stop1 := n.WatchUser(1)
	defer stop1()
	u2, stop2 := n.WatchUser(2)
	defer stop2()
	u3, stop3 := n.WatchUser(3)
	defer stop3()
	game, stopGame := n.WatchGame(7)
	defer stopGame()
	listening(t, n, u1, u2, u3, game)

	announceTo(t, n, 7, 1, 2)
	receive(t, u1)
	receive(t, u2)
	receive(t, game)

	// Heard after the first, so the first has been dealt with.
	announceTo(t, n, 8, 1)
	receive(t, u1)
	requireQuiet(t, "the watcher of a user not named", u3)
	requireQuiet(t, "the watcher of game 7 by an announcement of game 8", game)
	requireQuiet(t, "the second watcher after its one wake-up", u2)
}

// A game announced with no user named wakes the game's watchers and no user's.
func TestAnAnnouncementNamingNoUserWakesNoUserWatcher(t *testing.T) {
	t.Parallel()
	n := notify.New(testdb.New(t), quiet())
	user, stopUser := n.WatchUser(1)
	defer stopUser()
	game, stopGame := n.WatchGame(7)
	defer stopGame()
	listening(t, n, user, game)

	announceTo(t, n, 7)
	receive(t, game)
	if err := n.GameChanged(t.Context(), 7, nil, false); err != nil {
		t.Fatal(err)
	}
	receive(t, game)

	// A marker heard after both.
	marker, stopMarker := n.WatchGame(8)
	defer stopMarker()
	announce(t, n, 8)
	receive(t, marker)
	requireQuiet(t, "a user's watcher", user)
}

// Users and games are numbered apart: user 7 is not game 7.
func TestAUserIsNotTheGameOfTheSameNumber(t *testing.T) {
	t.Parallel()
	n := notify.New(testdb.New(t), quiet())
	user, stopUser := n.WatchUser(7)
	defer stopUser()
	game, stopGame := n.WatchGame(7)
	defer stopGame()
	listening(t, n, user, game)

	announceTo(t, n, 8, 7)
	receive(t, user)
	announceTo(t, n, 7, 8)
	receive(t, game)
	requireQuiet(t, "the watcher of user 7, by game 7 naming user 8", user)
}

// An announcement made through one instance wakes a user's watcher held by
// another on the same database.
func TestAnAnnouncementOfAUserReachesAnotherProcess(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	heard, speaker := notify.New(pool, quiet()), second(t, pool)
	named, stopNamed := heard.WatchUser(5)
	defer stopNamed()
	other, stopOther := heard.WatchUser(6)
	defer stopOther()
	listening(t, heard, named, other)

	announceTo(t, speaker, 1, 5)
	receive(t, named)

	announceTo(t, speaker, 2, 5)
	receive(t, named)
	requireQuiet(t, "the watcher of a user not named", other)
}

// The process that announces hears it too.
func TestAnAnnouncementOfAUserReachesTheProcessThatMadeIt(t *testing.T) {
	t.Parallel()
	n := notify.New(testdb.New(t), quiet())
	user, stop := n.WatchUser(5)
	defer stop()
	listening(t, n, user)

	announceTo(t, n, 1, 5)
	receive(t, user)
}

// Every watcher of the user is woken, in every process that listens.
func TestEveryWatcherOfTheUserIsWoken(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	a, b := notify.New(pool, quiet()), second(t, pool)
	a1, stopA1 := a.WatchUser(5)
	defer stopA1()
	a2, stopA2 := a.WatchUser(5)
	defer stopA2()
	b1, stopB1 := b.WatchUser(5)
	defer stopB1()
	listening(t, a, a1, a2)
	listening(t, b, b1)

	announceTo(t, a, 1, 5)
	receive(t, a1)
	receive(t, a2)
	receive(t, b1)
}

// Ending one watch of a user leaves the user's other watches woken.
func TestEndingOneWatchOfAUserLeavesTheOthers(t *testing.T) {
	t.Parallel()
	n := notify.New(testdb.New(t), quiet())
	kept, stopKept := n.WatchUser(5)
	defer stopKept()
	ended, stopEnded := n.WatchUser(5)
	marker, stopMarker := n.WatchUser(6)
	defer stopMarker()
	listening(t, n, kept, ended, marker)

	stopEnded()
	announceTo(t, n, 1, 5)
	receive(t, kept)
	// Heard after the first.
	announceTo(t, n, 2, 6)
	receive(t, marker)
	requireQuiet(t, "the ended watch", ended)

	// After the last watch has gone an announcement harms nothing, and the
	// others are still heard.
	stopKept()
	announceTo(t, n, 1, 5)
	announceTo(t, n, 2, 6)
	receive(t, marker)

	// And the user may be watched again.
	again, stopAgain := n.WatchUser(5)
	defer stopAgain()
	announceTo(t, n, 3, 5)
	receive(t, again)
}

// Several announcements before a watcher reads leave it one wake-up.
func TestSeveralAnnouncementsLeaveAUserWatcherOneWakeUp(t *testing.T) {
	t.Parallel()
	n := notify.New(testdb.New(t), quiet())
	busy, stopBusy := n.WatchUser(1)
	defer stopBusy()
	marker, stopMarker := n.WatchUser(2)
	defer stopMarker()
	listening(t, n, busy, marker)

	for range 5 {
		announceTo(t, n, 7, 1)
	}
	announceTo(t, n, 7, 2)
	receive(t, marker)

	receive(t, busy)
	requireQuiet(t, "the watcher after its one wake-up", busy)
}

// A wake-up is held for a watcher that is not yet reading.
func TestAnAnnouncementWhileAUserWatcherIsBusyIsKept(t *testing.T) {
	t.Parallel()
	n := notify.New(testdb.New(t), quiet())
	busy, stopBusy := n.WatchUser(1)
	defer stopBusy()
	marker, stopMarker := n.WatchUser(2)
	defer stopMarker()
	listening(t, n, busy, marker)

	announceTo(t, n, 7, 1)
	announceTo(t, n, 7, 2)
	receive(t, marker)
	receive(t, busy)
}

// Whenever the listener connects every user's watcher is woken too, with no
// announcement made.
func TestEveryUserWatcherIsWokenWhenTheListenerConnects(t *testing.T) {
	t.Parallel()
	n := notify.New(testdb.New(t), quiet())
	var chans []<-chan struct{}
	for id := engine.PlayerID(1); id <= 3; id++ {
		ch, stop := n.WatchUser(id)
		defer stop()
		chans = append(chans, ch)
	}
	for _, ch := range chans {
		requireQuiet(t, "a user watcher before the listener connected", ch)
	}
	listening(t, n, chans...)
}

// A user watcher begun after the listener connected is not woken by it.
func TestAUserWatcherBeganLaterIsNotWokenByTheConnection(t *testing.T) {
	t.Parallel()
	n := notify.New(testdb.New(t), quiet())
	early, stopEarly := n.WatchUser(1)
	defer stopEarly()
	listening(t, n, early)

	late, stopLate := n.WatchUser(2)
	defer stopLate()
	announceTo(t, n, 7, 1)
	receive(t, early)
	requireQuiet(t, "a user watcher begun after the connection", late)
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
