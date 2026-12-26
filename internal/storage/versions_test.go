//go:build integration

package storage_test

import (
	"errors"
	"math"
	"math/rand/v2"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/storage"
	"github.com/robpatriot/nommie/internal/testdb"
)

func storedVersion(t tb, tx pgx.Tx, id storage.GameID) int64 {
	var v int64
	if err := tx.QueryRow(t.Context(), "SELECT version FROM games WHERE id = $1", id).Scan(&v); err != nil {
		t.Fatalf("reading the version: %v", err)
	}
	return v
}

func TestVersionStartsAtOneAndMovesOnePerSave(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	h, host := newTable(t, tx, seedFrom(10))
	if got := storedVersion(t, tx, h.g.ID); got != 1 {
		t.Fatalf("a new game is stored at version %d, want 1", got)
	}
	// A change that writes several rows moves the version by one as well:
	// the start writes seats, the game row and the first round.
	h.must(host, engine.AddAI{AI: cautious})
	h.must(host, engine.AddAI{AI: cautious})
	h.must(host, engine.AddAI{AI: cautious})
	h.must(host, engine.SetReady{Ready: true})
	h.must(host, startGame(h.g.State))
	h.play(rand.New(rand.NewPCG(1, 1)), 3)
	if got, want := storedVersion(t, tx, h.g.ID), 1+h.saves; got != want {
		t.Fatalf("stored version %d after %d saves, want %d", got, h.saves, want)
	}
	if h.g.Version != 1+h.saves {
		t.Fatalf("loaded version %d after %d saves", h.g.Version, h.saves)
	}
}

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

func TestLoadForUpdateReturnsWhatLoadReturns(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	h, _ := startedGameAfter(t, tx, 12, 15)
	locked, err := storage.LoadForUpdate(t.Context(), tx, h.g.ID)
	if err != nil {
		t.Fatalf("LoadForUpdate: %v", err)
	}
	if !reflect.DeepEqual(locked, h.g) {
		t.Fatalf("LoadForUpdate returned %+v, want %+v", locked, h.g)
	}
}

func TestMissingGames(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	h, _ := newTable(t, tx, seedFrom(13))
	if err := storage.DeleteGame(t.Context(), tx, h.g.ID); err != nil {
		t.Fatalf("deleting: %v", err)
	}
	for _, id := range []storage.GameID{0, -1, math.MaxInt64, h.g.ID} {
		if _, err := storage.Load(t.Context(), tx, id); !errors.Is(err, storage.ErrNoGame) {
			t.Errorf("Load(%d) error %v, want ErrNoGame", id, err)
		}
		if _, err := storage.LoadForUpdate(t.Context(), tx, id); !errors.Is(err, storage.ErrNoGame) {
			t.Errorf("LoadForUpdate(%d) error %v, want ErrNoGame", id, err)
		}
		if err := storage.DeleteGame(t.Context(), tx, id); !errors.Is(err, storage.ErrNoGame) {
			t.Errorf("DeleteGame(%d) error %v, want ErrNoGame", id, err)
		}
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

func TestStorageBeginsNoTransactionOfItsOwn(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	ctx := t.Context()
	read := func(id storage.GameID) (storage.Game, error) {
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatalf("begin: %v", err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		return storage.Load(ctx, tx, id)
	}

	// A change rolled back by the caller leaves nothing.
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	host := newUser(t, tx)
	pregame, err := engine.NewPregame(seedFrom(16), host)
	if err != nil {
		t.Fatalf("new game: %v", err)
	}
	rolledBack, err := storage.CreateGame(ctx, tx, "rolled back", "", pregame)
	if err != nil {
		t.Fatalf("creating: %v", err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if _, err := read(rolledBack.ID); !errors.Is(err, storage.ErrNoGame) {
		t.Fatalf("a game created in a rolled back transaction loads with error %v, want ErrNoGame", err)
	}

	// A change committed by the caller is seen from another connection, and
	// a save rolled back leaves the game at its version.
	tx, err = pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	host = newUser(t, tx)
	pregame, err = engine.NewPregame(seedFrom(17), host)
	if err != nil {
		t.Fatalf("new game: %v", err)
	}
	created, err := storage.CreateGame(ctx, tx, "committed", "", pregame)
	if err != nil {
		t.Fatalf("creating: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}
	seen, err := read(created.ID)
	if err != nil || !reflect.DeepEqual(seen, created) {
		t.Fatalf("a committed game loads as %+v (%v), want %+v", seen, err, created)
	}

	tx, err = pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	after, events, err := engine.ApplyTable(created.State, host, engine.AddAI{AI: cautious})
	if err != nil {
		t.Fatalf("applying: %v", err)
	}
	if _, err := storage.Save(ctx, tx, created, after, events, time.Now()); err != nil {
		t.Fatalf("saving: %v", err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	seen, err = read(created.ID)
	if err != nil || !reflect.DeepEqual(seen, created) {
		t.Fatalf("after a rolled back save the game is %+v (%v), want %+v", seen, err, created)
	}
}

func TestRepeatableReadLoadIsNotMovedByACommittedChange(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	ctx := t.Context()

	setup, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	h, _ := startedTable(t, setup, seedFrom(19), 2)
	if err := setup.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}
	id := h.g.ID

	reader, err := pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = reader.Rollback(ctx) }()
	first, err := storage.Load(ctx, reader, id)
	if err != nil {
		t.Fatalf("first Load: %v", err)
	}

	// Another connection plays past the end of round 1 and commits.
	writer, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	locked, err := storage.LoadForUpdate(ctx, writer, id)
	if err != nil {
		t.Fatalf("LoadForUpdate: %v", err)
	}
	w := &table{t: t, tx: writer, g: locked}
	w.play(rand.New(rand.NewPCG(19, 19)), 60)
	if err := writer.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if w.g.Version <= first.Version {
		t.Fatalf("setup: the writer's version %d is not past %d", w.g.Version, first.Version)
	}

	second, err := storage.Load(ctx, reader, id)
	if err != nil {
		t.Fatalf("second Load: %v", err)
	}
	if !reflect.DeepEqual(second, first) {
		t.Fatalf("a second Load in one repeatable read transaction returned\n%+v\nwant\n%+v", second, first)
	}
	if err := reader.Rollback(ctx); err != nil {
		t.Fatalf("rollback: %v", err)
	}

	fresh, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = fresh.Rollback(ctx) }()
	now, err := storage.Load(ctx, fresh, id)
	if err != nil || !reflect.DeepEqual(now, w.g) {
		t.Fatalf("a fresh Load returned %+v (%v), want the writer's %+v", now, err, w.g)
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
	host := newUser(t, setup)
	pregame, err := engine.NewPregame(seedFrom(18), host)
	if err != nil {
		t.Fatalf("new game: %v", err)
	}
	game, err := storage.CreateGame(ctx, setup, "locked", "", pregame)
	if err != nil {
		t.Fatalf("creating: %v", err)
	}
	if err := setup.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}

	holder, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = holder.Rollback(ctx) }()
	if _, err := storage.LoadForUpdate(ctx, holder, game.ID); err != nil {
		t.Fatalf("LoadForUpdate: %v", err)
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
