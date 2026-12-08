//go:build integration

package gameservice_test

import (
	"testing"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/gameservice"
)

// A view is read in several queries. A change that commits between two of
// them must not show in the later ones: the view would be of a game that
// never existed.
//
// The test holds the view between its queries without any hook in the
// service. The view reads the game's own row first and its seats after. A
// lock on the seats table lets the first through and stops the second; a
// change to both is then committed, which also frees the lock.
func TestViewShowsOneMomentOfTheGame(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	id, host := e.pregame()
	before := e.view(id, host)

	change, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatalf("beginning the change: %v", err)
	}
	if _, err := change.Exec(ctx, "LOCK TABLE game_seats IN ACCESS EXCLUSIVE MODE"); err != nil {
		t.Fatalf("locking the seats: %v", err)
	}

	type result struct {
		viewed gameservice.Viewed
		err    error
	}
	done := make(chan result, 1)
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		viewed, err := e.svc.View(ctx, id, host)
		done <- result{viewed, err}
	}()
	// The view never outlives the test: ending the change frees the lock it
	// waits on. The rollback returns an error once the change is committed,
	// which is expected.
	defer func() {
		_ = change.Rollback(ctx)
		<-finished
	}()

	// Wait for the view to have read the game's row and be stopped at the
	// seats. The database says when: no time is waited on. Databases copied
	// from one template share table ids, so the wait is matched to this one.
	const waiters = `SELECT count(*) FROM pg_locks
		WHERE NOT granted AND relation = 'game_seats'::regclass
		AND database = (SELECT oid FROM pg_database WHERE datname = current_database())`
	for waiting := 0; waiting == 0; {
		select {
		case got := <-done:
			t.Fatalf("the view returned before reaching the seats: %+v, %v", got.viewed, got.err)
		default:
		}
		if err := e.pool.QueryRow(ctx, waiters).Scan(&waiting); err != nil {
			t.Fatalf("looking for the waiting view: %v", err)
		}
	}

	// The change a ready flag makes, written directly: the service's own
	// changes read the seats and would wait behind the lock too.
	if _, err := change.Exec(ctx, "UPDATE game_seats SET ready = true WHERE game_id = $1 AND seat = 0", int64(id)); err != nil {
		t.Fatalf("changing the seat: %v", err)
	}
	if _, err := change.Exec(ctx, "UPDATE games SET version = version + 1 WHERE id = $1", int64(id)); err != nil {
		t.Fatalf("moving the version on: %v", err)
	}
	if err := change.Commit(ctx); err != nil {
		t.Fatalf("committing the change: %v", err)
	}

	got := <-done
	if got.err != nil {
		t.Fatalf("viewing the game: %v", got.err)
	}
	pregame, ok := got.viewed.View.(engine.PregameView)
	if !ok {
		t.Fatalf("the view is a %T, not an unstarted game", got.viewed.View)
	}
	if got.viewed.Version != before.Version || pregame.Ready[0] {
		t.Errorf("the view has version %d with the host ready = %v; the game at version %d had the host not ready",
			got.viewed.Version, pregame.Ready[0], before.Version)
	}

	// A view begun after the change shows all of it.
	after := e.view(id, host)
	if pregame := after.View.(engine.PregameView); after.Version != before.Version+1 || !pregame.Ready[0] {
		t.Errorf("a later view has version %d with the host ready = %v, want version %d and ready",
			after.Version, pregame.Ready[0], before.Version+1)
	}
}
