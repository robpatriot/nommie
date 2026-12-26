//go:build integration

package storage_test

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/storage"
	"github.com/robpatriot/nommie/internal/testdb"
)

func TestLockVersionReturnsTheVersionTheGameIsAt(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	h, host := newTable(t, tx, seedFrom(70))
	for _, ready := range []bool{true, false, true} {
		h.must(host, engine.SetReady{Ready: ready})
		got, err := storage.LockVersion(t.Context(), tx, h.g.ID)
		if err != nil {
			t.Fatalf("LockVersion: %v", err)
		}
		if got != h.g.Version {
			t.Fatalf("LockVersion returned %d, want %d", got, h.g.Version)
		}
	}
}

func TestLockVersionOfAMissingGameReturnsErrNoGame(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	if _, err := storage.LockVersion(t.Context(), tx, 1<<50); !errors.Is(err, storage.ErrNoGame) {
		t.Fatalf("got %v, want ErrNoGame", err)
	}
}

func TestLockVersionLocksTheGameUntilTheTransactionEnds(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	ctx := t.Context()
	var id storage.GameID
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		h, _ := newTable(t, tx, seedFrom(71))
		id = h.g.ID
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	holder, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = holder.Rollback(t.Context()) })
	if _, err := storage.LockVersion(ctx, holder, id); err != nil {
		t.Fatalf("LockVersion: %v", err)
	}
	other := func() error {
		var v int64
		return pool.QueryRow(ctx, "SELECT version FROM games WHERE id = $1 FOR UPDATE NOWAIT", int64(id)).Scan(&v)
	}
	var refused *pgconn.PgError
	if err := other(); !errors.As(err, &refused) || refused.Code != "55P03" {
		t.Fatalf("locking the game from another connection: %v, want it unavailable", err)
	}
	if err := holder.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if err := other(); err != nil {
		t.Fatalf("locking the game once the transaction ended: %v", err)
	}
}
