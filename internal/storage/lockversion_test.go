//go:build integration

package storage_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/storage"
	"github.com/robpatriot/nommie/internal/testdb"
)

func TestLockVersionReturnsTheVersionAndLocksTheGame(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	ctx := t.Context()
	var game storage.Game
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		h, host := newTable(t, tx, seedFrom(71))
		h.must(host, engine.SetReady{Ready: true})
		game = h.g
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	holder, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = holder.Rollback(context.Background()) })
	if _, err := storage.LockVersion(ctx, holder, 1<<50); !errors.Is(err, storage.ErrNoGame) {
		t.Errorf("a missing game: %v, want ErrNoGame", err)
	}
	if got, err := storage.LockVersion(ctx, holder, game.ID); err != nil || got != game.Version {
		t.Fatalf("LockVersion = %d, %v; want %d", got, err, game.Version)
	}
	other := func() error {
		var v int64
		return pool.QueryRow(ctx, "SELECT version FROM games WHERE id = $1 FOR UPDATE NOWAIT", int64(game.ID)).Scan(&v)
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
