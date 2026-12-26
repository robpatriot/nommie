//go:build integration

package gameservice_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/gameservice"
	"github.com/robpatriot/nommie/internal/testdb"
)

// ownerExec runs statements that change the schema of the test's own database.
func (e *env) ownerExec(statements ...string) {
	e.t.Helper()
	owner := testdb.Owner(e.t, e.pool)
	for _, statement := range statements {
		if _, err := owner.Exec(e.t.Context(), statement); err != nil {
			e.t.Fatalf("changing the schema: %v", err)
		}
	}
}

// pause makes every write of the kind given stop, inside its transaction,
// until release is called. waiting returns once n sessions of the test's
// database wait for a lock, or once done has a value.
func (e *env) pause(event string) (release func(), waiting func(n int, done func() bool)) {
	e.t.Helper()
	e.ownerExec(
		`CREATE FUNCTION pause() RETURNS trigger LANGUAGE plpgsql AS
		 $$ BEGIN PERFORM pg_advisory_xact_lock(1); RETURN NULL; END $$`,
		"CREATE TRIGGER pause "+event+" FOR EACH ROW EXECUTE FUNCTION pause()",
	)
	owner := testdb.Owner(e.t, e.pool)
	holder, err := owner.Begin(e.t.Context())
	if err != nil {
		e.t.Fatal(err)
	}
	// Not the test's context, which has ended by the time of the cleanup.
	release = func() { _ = holder.Rollback(context.Background()) }
	e.t.Cleanup(release)
	if _, err := holder.Exec(e.t.Context(), "SELECT pg_advisory_xact_lock(1)"); err != nil {
		e.t.Fatal(err)
	}
	waiting = func(n int, done func() bool) {
		e.t.Helper()
		for !done() {
			var blocked int
			err := owner.QueryRow(e.t.Context(), `SELECT count(*) FROM pg_stat_activity
				WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&blocked)
			if err != nil {
				e.t.Fatalf("waiting for %d sessions to wait for a lock: %v", n, err)
			}
			if blocked >= n {
				return
			}
		}
	}
	return release, waiting
}

// inBackground starts f and returns what reports whether it has ended and what
// waits for its error.
func inBackground(f func() error) (done func() bool, wait func() error) {
	ch := make(chan error, 1)
	go func() { ch <- f() }()
	var (
		ended bool
		err   error
	)
	done = func() bool {
		if !ended {
			select {
			case err = <-ch:
				ended = true
			default:
			}
		}
		return ended
	}
	wait = func() error {
		if !ended {
			err = <-ch
			ended = true
		}
		return err
	}
	return done, wait
}

// An entry on the old code that arrives while a removal is part-way through
// waits for it, and is then refused.
func TestPrivateAnEntryOnTheOldCodeDuringARemovalIsRefused(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, host, code := e.lockedPregame()
	victim := e.joined(id, code)
	other := e.user()
	version := e.view(id, host).Version

	release, waiting := e.pause("AFTER UPDATE OF join_code ON games")
	removed, waitRemoval := inBackground(func() error {
		_, err := e.svc.ChangeTable(t.Context(), id, host, version, engine.RemovePlayer{Player: victim}, time.Now())
		return err
	})
	waiting(1, removed)
	if removed() {
		t.Fatalf("the removal ended without stopping at the change of code: %v", waitRemoval())
	}
	entered, waitEntry := inBackground(func() error { return e.svc.Enter(t.Context(), id, other, code) })
	waiting(2, entered)
	release()

	if err := waitRemoval(); err != nil {
		t.Fatalf("the removal: %v", err)
	}
	if err := waitEntry(); !errors.Is(err, gameservice.ErrWrongCode) {
		t.Errorf("entering with the old code during a removal: %v, want ErrWrongCode", err)
	}
	e.requireShut("the person who gave the old code", id, other)
	e.requireShut("the removed person", id, victim)
}

// An entry that is part-way through when a removal arrives was given before
// the removal, and stands: it is someone else's.
func TestPrivateARemovalDuringAnEntryLeavesThatEntry(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, host, code := e.lockedPregame()
	victim := e.joined(id, code)
	other := e.user()
	version := e.view(id, host).Version

	release, waiting := e.pause("AFTER INSERT ON game_entries")
	entered, waitEntry := inBackground(func() error { return e.svc.Enter(t.Context(), id, other, code) })
	waiting(1, entered)
	if entered() {
		t.Fatalf("the entry ended without stopping at its write: %v", waitEntry())
	}
	removed, waitRemoval := inBackground(func() error {
		_, err := e.svc.ChangeTable(t.Context(), id, host, version, engine.RemovePlayer{Player: victim}, time.Now())
		return err
	})
	waiting(2, removed)
	release()

	if err := waitEntry(); err != nil {
		t.Fatalf("the entry: %v", err)
	}
	if err := waitRemoval(); err != nil {
		t.Fatalf("the removal: %v", err)
	}
	e.requireMayOpen("the person who entered before the removal", id, other)
	e.requireShut("the removed person", id, victim)
}
