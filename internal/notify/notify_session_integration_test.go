//go:build integration

package notify_test

import (
	"context"
	"log/slog"
	"slices"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/notify"
	"github.com/robpatriot/nommie/internal/testdb"
)

// errorCount counts the records logged at error level.
type errorCount struct {
	mu sync.Mutex
	n  int
}

func (c *errorCount) Enabled(context.Context, slog.Level) bool { return true }
func (c *errorCount) WithAttrs([]slog.Attr) slog.Handler       { return c }
func (c *errorCount) WithGroup(string) slog.Handler            { return c }

func (c *errorCount) Handle(_ context.Context, r slog.Record) error {
	if r.Level >= slog.LevelError {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.n++
	}
	return nil
}

func (c *errorCount) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.n
}

// sessionsEnded announces the users' ends in one transaction and commits it.
func sessionsEnded(t *testing.T, pool *pgxpool.Pool, users ...engine.PlayerID) {
	t.Helper()
	err := pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
		for _, user := range users {
			if err := notify.SessionsEnded(t.Context(), tx, user); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("announcing the end of sessions of %v: %v", users, err)
	}
}

// requireTaken requires what has been announced since the last take.
func requireTaken(t *testing.T, take func() ([]engine.PlayerID, bool), all bool, users ...engine.PlayerID) {
	t.Helper()
	got, gotAll := take()
	slices.Sort(got)
	if !slices.Equal(got, users) || gotAll != all {
		t.Errorf("take() = %v, %v; want %v, %v", got, gotAll, users, all)
	}
}

// sessionWatch starts a watch of the ends of sessions, a game watcher to mark
// what has been heard, and the listener, and takes what the connection leaves.
func sessionWatch(t *testing.T, n *notify.Postgres) (woken, marker <-chan struct{}, take func() ([]engine.PlayerID, bool)) {
	t.Helper()
	woken, take, stop := n.WatchSessions()
	t.Cleanup(stop)
	marker, stopMarker := n.WatchGame(99)
	t.Cleanup(stopMarker)
	listening(t, n, woken, marker)
	requireTaken(t, take, true)
	return woken, marker, take
}

// mark waits until everything announced so far has been dealt with:
// announcements are heard in the order they commit.
func mark(t *testing.T, n *notify.Postgres, marker <-chan struct{}) {
	t.Helper()
	announce(t, n, 99)
	receive(t, marker)
}

func TestASessionsEndIsHeardOnlyOnCommit(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	n := notify.New(pool, quiet())
	woken, marker, take := sessionWatch(t, n)

	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if err := notify.SessionsEnded(t.Context(), tx, 5); err != nil {
		t.Fatal(err)
	}
	mark(t, n, marker)
	requireQuiet(t, "the watch, before the commit", woken)
	requireTaken(t, take, false)

	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	receive(t, woken)
	requireTaken(t, take, false, 5)
	// Once taken it is not given again.
	requireTaken(t, take, false)
}

func TestARolledBackEndIsNotHeard(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	n := notify.New(pool, quiet())
	woken, marker, take := sessionWatch(t, n)

	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := notify.SessionsEnded(t.Context(), tx, 5); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}
	mark(t, n, marker)
	requireQuiet(t, "the watch, after a rollback", woken)
	requireTaken(t, take, false)
}

func TestASessionsEndIsHeardByAnotherProcess(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	heard := notify.New(pool, quiet())
	woken, _, take := sessionWatch(t, heard)
	other, err := pgxpool.New(t.Context(), pool.Config().ConnString())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(other.Close)

	sessionsEnded(t, other, 7)
	receive(t, woken)
	requireTaken(t, take, false, 7)
}

func TestSeveralUsersAnnouncedAreAllTaken(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	n := notify.New(pool, quiet())
	woken, marker, take := sessionWatch(t, n)

	sessionsEnded(t, pool, 3, 4)
	sessionsEnded(t, pool, 5)
	sessionsEnded(t, pool, 123456789012)
	mark(t, n, marker)
	receive(t, woken)
	requireTaken(t, take, false, 3, 4, 5, 123456789012)
}

func TestEveryWatchOfSessionsTakesForItself(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	n := notify.New(pool, quiet())
	woken1, take1, stop1 := n.WatchSessions()
	defer stop1()
	woken2, take2, stop2 := n.WatchSessions()
	defer stop2()
	requireQuiet(t, "a watch before the listener connected", woken1)
	listening(t, n, woken1, woken2)
	requireTaken(t, take1, true)
	requireTaken(t, take2, true)

	sessionsEnded(t, pool, 8)
	receive(t, woken1)
	receive(t, woken2)
	requireTaken(t, take1, false, 8)
	requireTaken(t, take2, false, 8)
}

func TestAStoppedWatchOfSessionsIsNotWoken(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	n := notify.New(pool, quiet())
	ended, takeEnded, stopEnded := n.WatchSessions()
	kept, takeKept, stopKept := n.WatchSessions()
	defer stopKept()
	marker, stopMarker := n.WatchGame(99)
	defer stopMarker()
	listening(t, n, ended, kept, marker)
	requireTaken(t, takeEnded, true)
	requireTaken(t, takeKept, true)

	stopEnded()
	sessionsEnded(t, pool, 2)
	mark(t, n, marker)
	receive(t, kept)
	requireQuiet(t, "the stopped watch", ended)
	requireTaken(t, takeKept, false, 2)
}

func TestAReconnectSaysThatEverySessionMustBeLookedAt(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	n := notify.New(pool, quiet())
	woken, marker, take := sessionWatch(t, n)

	pids := listenerPIDs(t, pool)
	if len(pids) != 1 {
		t.Fatalf("%d listening connections, want 1 for both channels", len(pids))
	}
	if _, err := pool.Exec(t.Context(), "SELECT pg_terminate_backend($1)", pids[0]); err != nil {
		t.Fatal(err)
	}
	receive(t, woken)
	receive(t, marker)
	requireTaken(t, take, true)

	// The new connection listens for the ends of sessions too.
	sessionsEnded(t, pool, 6)
	receive(t, woken)
	requireTaken(t, take, false, 6)
}

func TestAMalformedSessionPayloadIsLoggedAndIgnored(t *testing.T) {
	t.Parallel()
	for _, payload := range []string{"", "abc", "7abc", "1.5", " 7", `{"users":[7]}`, "99999999999999999999"} {
		t.Run(payload, func(t *testing.T) {
			t.Parallel()
			pool := testdb.New(t)
			logged := &errorCount{}
			n := notify.New(pool, slog.New(logged))
			woken, marker, take := sessionWatch(t, n)

			if _, err := pool.Exec(t.Context(), "SELECT pg_notify('session_ended', $1)", payload); err != nil {
				t.Fatal(err)
			}
			mark(t, n, marker)
			requireQuiet(t, "the watch of sessions", woken)
			requireTaken(t, take, false)
			if got := logged.count(); got != 1 {
				t.Errorf("%d errors logged, want 1", got)
			}

			// The listener goes on, on the same connection.
			sessionsEnded(t, pool, 9)
			receive(t, woken)
			requireTaken(t, take, false, 9)
		})
	}
}

// The payload is the user's id in decimal, on the channel session_ended.
func TestTheAnnouncementIsTheUsersIDInDecimal(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	conn, err := pool.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if _, err := conn.Exec(t.Context(), "LISTEN session_ended"); err != nil {
		t.Fatal(err)
	}
	sessionsEnded(t, pool, 4207)
	got, err := conn.Conn().WaitForNotification(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if got.Channel != "session_ended" || got.Payload != "4207" {
		t.Errorf("notification on %q with %q, want session_ended with 4207", got.Channel, got.Payload)
	}
}

func TestASessionsEndWakesNoOtherWatcher(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	n := notify.New(pool, quiet())
	game, stopGame := n.WatchGame(5)
	defer stopGame()
	user, stopUser := n.WatchUser(5)
	defer stopUser()
	lobby, stopLobby := n.WatchLobby()
	defer stopLobby()
	woken, take, stop := n.WatchSessions()
	defer stop()
	marker, stopMarker := n.WatchGame(99)
	defer stopMarker()
	listening(t, n, game, user, lobby, woken, marker)
	requireTaken(t, take, true)

	sessionsEnded(t, pool, 5)
	mark(t, n, marker)
	receive(t, woken)
	requireQuiet(t, "a game watcher", game)
	requireQuiet(t, "a user watcher", user)
	requireQuiet(t, "a lobby watcher", lobby)
}

func TestOtherAnnouncementsDoNotWakeTheWatchOfSessions(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	n := notify.New(pool, quiet())
	woken, marker, take := sessionWatch(t, n)

	if err := n.GameChanged(t.Context(), 5, []engine.PlayerID{5}, true); err != nil {
		t.Fatal(err)
	}
	userChanged(t, n, 5, true)
	mark(t, n, marker)
	requireQuiet(t, "the watch of sessions", woken)
	requireTaken(t, take, false)
}
