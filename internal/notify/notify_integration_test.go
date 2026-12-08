//go:build integration

package notify_test

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robpatriot/nommie/internal/notify"
	"github.com/robpatriot/nommie/internal/storage"
	"github.com/robpatriot/nommie/internal/testdb"
)

// Waits are on channels: a test that hangs is ended by the runner's own
// timeout, and none sleeps.

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// listener is a running Listen.
type listener struct {
	cancel context.CancelFunc
	done   chan struct{}
}

// listen runs n.Listen until the test ends, or until stop is called.
func listen(t *testing.T, n *notify.Postgres) *listener {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	l := &listener{cancel: cancel, done: make(chan struct{})}
	go func() {
		defer close(l.done)
		n.Listen(ctx)
	}()
	t.Cleanup(l.stop)
	return l
}

func (l *listener) stop() {
	l.cancel()
	<-l.done
}

// second is another process on the same database: its own pool, so its own
// connections.
func second(t *testing.T, pool *pgxpool.Pool) *notify.Postgres {
	t.Helper()
	other, err := pgxpool.New(t.Context(), pool.Config().ConnString())
	if err != nil {
		t.Fatalf("opening a second pool: %v", err)
	}
	t.Cleanup(other.Close)
	return notify.New(other, quiet())
}

// receive waits for a wake-up.
func receive(t *testing.T, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-t.Context().Done():
		t.Fatal("the test ended while waiting for a wake-up")
	}
}

// requireQuiet requires that no wake-up is waiting.
func requireQuiet(t *testing.T, name string, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
		t.Errorf("%s was woken", name)
	default:
	}
}

func announce(t *testing.T, n *notify.Postgres, id storage.GameID) {
	t.Helper()
	if err := n.GameChanged(t.Context(), id, nil, false); err != nil {
		t.Fatalf("announcing game %d: %v", id, err)
	}
}

// listening starts the listener of n and waits until it has connected, which
// wakes every watcher: the wake-up is taken from each of the channels given.
func listening(t *testing.T, n *notify.Postgres, watched ...<-chan struct{}) *listener {
	t.Helper()
	l := listen(t, n)
	for _, ch := range watched {
		receive(t, ch)
	}
	return l
}

// An announcement made through one instance wakes a watcher of the game held by
// another on the same database.
func TestAnAnnouncementReachesAnotherProcess(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	heard, speaker := notify.New(pool, quiet()), second(t, pool)

	changed, stop := heard.WatchGame(7)
	defer stop()
	listening(t, heard, changed)

	announce(t, speaker, 7)
	receive(t, changed)
}

// The process that announces hears it too, through the database like the rest.
func TestAnAnnouncementReachesTheProcessThatMadeIt(t *testing.T) {
	t.Parallel()
	n := notify.New(testdb.New(t), quiet())
	changed, stop := n.WatchGame(7)
	defer stop()
	listening(t, n, changed)

	announce(t, n, 7)
	receive(t, changed)
}

// Every watcher of the game is woken, in every process that listens.
func TestEveryWatcherOfTheGameIsWoken(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	a, b := notify.New(pool, quiet()), second(t, pool)

	a1, stopA1 := a.WatchGame(7)
	defer stopA1()
	a2, stopA2 := a.WatchGame(7)
	defer stopA2()
	b1, stopB1 := b.WatchGame(7)
	defer stopB1()
	listening(t, a, a1, a2)
	listening(t, b, b1)

	announce(t, a, 7)
	receive(t, a1)
	receive(t, a2)
	receive(t, b1)
}

// A watcher of another game is not woken.
func TestAWatcherOfAnotherGameIsNotWoken(t *testing.T) {
	t.Parallel()
	n := notify.New(testdb.New(t), quiet())
	one, stopOne := n.WatchGame(1)
	defer stopOne()
	two, stopTwo := n.WatchGame(2)
	defer stopTwo()
	listening(t, n, one, two)

	// Announcements are heard in the order made, so once game 2's watcher has
	// been woken, game 2's announcement has been dealt with.
	announce(t, n, 2)
	receive(t, two)
	requireQuiet(t, "the watcher of game 1", one)

	announce(t, n, 1)
	receive(t, one)
	requireQuiet(t, "the watcher of game 2", two)
}

// Several announcements before the watcher reads leave it one wake-up.
func TestSeveralAnnouncementsLeaveOneWakeUp(t *testing.T) {
	t.Parallel()
	n := notify.New(testdb.New(t), quiet())
	busy, stopBusy := n.WatchGame(1)
	defer stopBusy()
	marker, stopMarker := n.WatchGame(2)
	defer stopMarker()
	listening(t, n, busy, marker)

	for range 5 {
		announce(t, n, 1)
	}
	// Heard after the five, so the five have all been dealt with.
	announce(t, n, 2)
	receive(t, marker)

	receive(t, busy)
	requireQuiet(t, "the watcher after its one wake-up", busy)
}

// A wake-up is held for a watcher that is not yet reading: an announcement
// made while it was busy is not lost.
func TestAnAnnouncementWhileTheWatcherIsBusyIsKept(t *testing.T) {
	t.Parallel()
	n := notify.New(testdb.New(t), quiet())
	busy, stopBusy := n.WatchGame(1)
	defer stopBusy()
	marker, stopMarker := n.WatchGame(2)
	defer stopMarker()
	listening(t, n, busy, marker)

	announce(t, n, 1)
	announce(t, n, 2)
	receive(t, marker)
	// The watcher takes its wake-up only now.
	receive(t, busy)
}

// A watch that was stopped is not woken.
func TestAStoppedWatchIsNotWoken(t *testing.T) {
	t.Parallel()
	n := notify.New(testdb.New(t), quiet())
	kept, stopKept := n.WatchGame(7)
	defer stopKept()
	ended, stopEnded := n.WatchGame(7)
	marker, stopMarker := n.WatchGame(8)
	defer stopMarker()
	listening(t, n, kept, ended, marker)

	stopEnded()
	announce(t, n, 7)
	receive(t, kept)
	requireQuiet(t, "the stopped watch", ended)

	// And after the game's last watch has gone, an announcement for it harms
	// nothing and the others are still heard.
	stopKept()
	announce(t, n, 7)
	announce(t, n, 8)
	receive(t, marker)
}

// A game may be watched again once its last watch has ended.
func TestAGameCanBeWatchedAgainAfterItsWatchEnds(t *testing.T) {
	t.Parallel()
	n := notify.New(testdb.New(t), quiet())
	first, stopFirst := n.WatchGame(7)
	listening(t, n, first)
	stopFirst()

	again, stopAgain := n.WatchGame(7)
	defer stopAgain()
	announce(t, n, 7)
	receive(t, again)
}

// Whenever the listener connects every watcher is woken, of every game, with
// no announcement made.
func TestEveryWatcherIsWokenWhenTheListenerConnects(t *testing.T) {
	t.Parallel()
	n := notify.New(testdb.New(t), quiet())
	var chans []<-chan struct{}
	for id := storage.GameID(1); id <= 4; id++ {
		ch, stop := n.WatchGame(id)
		defer stop()
		chans = append(chans, ch)
	}
	// Before anything listens, nothing is heard.
	for _, ch := range chans {
		requireQuiet(t, "a watcher before the listener connected", ch)
	}
	listening(t, n, chans...)
}

// A watcher begun after the listener connected is not woken by it.
func TestAWatcherBeganLaterIsNotWokenByTheConnection(t *testing.T) {
	t.Parallel()
	n := notify.New(testdb.New(t), quiet())
	early, stopEarly := n.WatchGame(1)
	defer stopEarly()
	listening(t, n, early)

	late, stopLate := n.WatchGame(2)
	defer stopLate()
	announce(t, n, 1)
	receive(t, early)
	requireQuiet(t, "a watcher begun after the connection", late)
}

// listenerPIDs returns the backends that listen, in the test's database.
func listenerPIDs(t *testing.T, pool *pgxpool.Pool) []int32 {
	t.Helper()
	rows, err := pool.Query(t.Context(), `SELECT pid FROM pg_stat_activity
		WHERE datname = current_database() AND pid <> pg_backend_pid() AND query ILIKE 'LISTEN%'`)
	if err != nil {
		t.Fatalf("looking for the listener: %v", err)
	}
	defer rows.Close()
	var pids []int32
	for rows.Next() {
		var pid int32
		if err := rows.Scan(&pid); err != nil {
			t.Fatal(err)
		}
		pids = append(pids, pid)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return pids
}

// After the listening connection is killed the listener replaces it, wakes
// every watcher, and announcements arrive again.
func TestTheListenerReplacesALostConnection(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	n := notify.New(pool, quiet())
	one, stopOne := n.WatchGame(1)
	defer stopOne()
	two, stopTwo := n.WatchGame(2)
	defer stopTwo()
	listening(t, n, one, two)

	var previous int32
	// Twice: the second loss follows soon after the first, which is replaced
	// after a wait and not at once. Both are replaced.
	for round := 1; round <= 2; round++ {
		pids := listenerPIDs(t, pool)
		if len(pids) != 1 {
			t.Fatalf("round %d: %d listening connections, want 1", round, len(pids))
		}
		if pids[0] == previous {
			t.Fatalf("round %d: the connection killed last round is still the listener", round)
		}
		previous = pids[0]
		var ended bool
		if err := pool.QueryRow(t.Context(), "SELECT pg_terminate_backend($1)", pids[0]).Scan(&ended); err != nil || !ended {
			t.Fatalf("round %d: ending the listener's connection: %v (ended %v)", round, err, ended)
		}

		// Every watcher is woken by the new connection.
		receive(t, one)
		receive(t, two)

		// And an announcement is heard on it.
		announce(t, n, 2)
		receive(t, two)
		requireQuiet(t, "the watcher of game 1", one)
	}
}

// An announcement made through another process is heard on the replaced
// connection.
func TestAnAnnouncementOfAnotherProcessIsHeardAfterAReplacement(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	heard, speaker := notify.New(pool, quiet()), second(t, pool)
	changed, stop := heard.WatchGame(3)
	defer stop()
	listening(t, heard, changed)

	pids := listenerPIDs(t, pool)
	if len(pids) != 1 {
		t.Fatalf("%d listening connections, want 1", len(pids))
	}
	if _, err := pool.Exec(t.Context(), "SELECT pg_terminate_backend($1)", pids[0]); err != nil {
		t.Fatal(err)
	}
	receive(t, changed)

	announce(t, speaker, 3)
	receive(t, changed)
}

// Listen returns when its context ends, and no listener is left to wake anyone.
func TestListenReturnsWhenItsContextEnds(t *testing.T) {
	t.Parallel()
	n := notify.New(testdb.New(t), quiet())
	changed, stop := n.WatchGame(1)
	defer stop()
	l := listening(t, n, changed)

	l.stop() // returns only when Listen has

	// A second Listen may follow the first, and wakes the watchers again.
	l2 := listen(t, n)
	receive(t, changed)
	announce(t, n, 1)
	receive(t, changed)
	l2.stop()
}

// Listen returns when its context ended before it ever connected.
func TestListenReturnsWhenItsContextHasEnded(t *testing.T) {
	t.Parallel()
	n := notify.New(testdb.New(t), quiet())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		n.Listen(ctx)
	}()
	<-done
}
