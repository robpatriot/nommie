//go:build integration

package storage_test

import (
	"errors"
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/storage"
	"github.com/robpatriot/nommie/internal/testdb"
)

func TestSaveGivenAStaleVersionIsAnError(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	h, host := newTable(t, tx, seedFrom(11))
	var seen []storage.Game
	seen = append(seen, h.g)
	h.must(host, engine.SetReady{Ready: true})
	seen = append(seen, h.g)
	h.must(host, engine.SetReady{Ready: false})
	current := h.g
	if current.Version != 3 {
		t.Fatalf("version %d, want 3", current.Version)
	}

	// Every version before the current one is stale, not just the last.
	for _, stale := range seen {
		after, events, err := engine.ApplyTable(stale.State, host, engine.AddAI{AI: cautious})
		if err != nil {
			t.Fatalf("applying: %v", err)
		}
		sp, err := tx.Begin(t.Context())
		if err != nil {
			t.Fatalf("savepoint: %v", err)
		}
		_, err = storage.Save(t.Context(), sp, stale, after, events, time.Now())
		if err == nil {
			t.Fatalf("saving from version %d when the game is at %d succeeded", stale.Version, current.Version)
		}
		if err := sp.Rollback(t.Context()); err != nil {
			t.Fatalf("rolling back: %v", err)
		}
		// The failed attempt left nothing behind once rolled back.
		reloaded, err := storage.Load(t.Context(), tx, current.ID)
		if err != nil || !reflect.DeepEqual(reloaded, current) {
			t.Fatalf("the game after a refused save is %+v (%v), want %+v", reloaded, err, current)
		}
	}

	// The game at its current version still saves.
	after, events, err := engine.ApplyTable(current.State, host, engine.AddAI{AI: cautious})
	if err != nil {
		t.Fatalf("applying: %v", err)
	}
	saved, err := storage.Save(t.Context(), tx, current, after, events, time.Now())
	if err != nil || saved.Version != 4 {
		t.Fatalf("saving at the current version: version %d, error %v", saved.Version, err)
	}
}

func TestMissingGames(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	const id storage.GameID = math.MaxInt64
	if _, err := storage.Load(t.Context(), tx, id); !errors.Is(err, storage.ErrNoGame) {
		t.Errorf("Load error %v, want ErrNoGame", err)
	}
	if _, err := storage.LoadForUpdate(t.Context(), tx, id); !errors.Is(err, storage.ErrNoGame) {
		t.Errorf("LoadForUpdate error %v, want ErrNoGame", err)
	}
	if err := storage.DeleteGame(t.Context(), tx, id); !errors.Is(err, storage.ErrNoGame) {
		t.Errorf("DeleteGame error %v, want ErrNoGame", err)
	}
}

var gameTables = []string{"game_seats", "rounds", "bids", "tricks", "plays", "round_scores"}

func TestDeleteGameRemovesEveryRow(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	doomed, _ := startedGameAfter(t, tx, 14, 70)
	kept, _ := startedGameAfter(t, tx, 15, 70)

	counts := map[string]int{}
	for _, table := range gameTables {
		counts[table] = queryInt(t, tx, "SELECT count(*) FROM "+table+" WHERE game_id = $1", kept.g.ID)
		if queryInt(t, tx, "SELECT count(*) FROM "+table+" WHERE game_id = $1", doomed.g.ID) == 0 {
			t.Fatalf("the game under test has no %s rows to delete", table)
		}
	}

	if err := storage.DeleteGame(t.Context(), tx, doomed.g.ID); err != nil {
		t.Fatalf("deleting: %v", err)
	}
	if got := queryInt(t, tx, "SELECT count(*) FROM games WHERE id = $1", doomed.g.ID); got != 0 {
		t.Fatalf("the game row remains")
	}
	for _, table := range gameTables {
		if got := queryInt(t, tx, "SELECT count(*) FROM "+table+" WHERE game_id = $1", doomed.g.ID); got != 0 {
			t.Errorf("%d %s rows remain", got, table)
		}
		if got := queryInt(t, tx, "SELECT count(*) FROM "+table+" WHERE game_id = $1", kept.g.ID); got != counts[table] {
			t.Errorf("%s rows of another game: %d, want %d", table, got, counts[table])
		}
	}
	loaded, err := storage.Load(t.Context(), tx, kept.g.ID)
	if err != nil || !reflect.DeepEqual(loaded, kept.g) {
		t.Fatalf("another game after the delete: %+v (%v), want %+v", loaded, err, kept.g)
	}
	if err := storage.DeleteGame(t.Context(), tx, doomed.g.ID); !errors.Is(err, storage.ErrNoGame) {
		t.Fatalf("deleting twice: %v, want ErrNoGame", err)
	}
}

func TestLoadForUpdateLocksTheGame(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	ctx := t.Context()

	setup, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	h, _ := startedGameAfter(t, setup, 18, 15)
	game := h.g
	if err := setup.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}

	holder, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = holder.Rollback(ctx) }()
	locked, err := storage.LoadForUpdate(ctx, holder, game.ID)
	if err != nil {
		t.Fatalf("LoadForUpdate: %v", err)
	}
	if !reflect.DeepEqual(locked, game) {
		t.Fatalf("LoadForUpdate returned %+v, want %+v", locked, game)
	}

	waiter, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = waiter.Rollback(ctx) }()
	// Waiting is made to fail at once, so that the test never waits.
	if _, err := waiter.Exec(ctx, "SET LOCAL lock_timeout = '1ms'"); err != nil {
		t.Fatalf("setting the lock timeout: %v", err)
	}
	if _, err := storage.Load(ctx, waiter, game.ID); err != nil {
		t.Fatalf("a plain Load must not wait for the lock: %v", err)
	}
	_, err = storage.LoadForUpdate(ctx, waiter, game.ID)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "55P03" {
		t.Fatalf("a second LoadForUpdate while the first is held: %v, want a lock timeout", err)
	}
}
