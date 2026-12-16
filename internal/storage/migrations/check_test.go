//go:build integration

package migrations_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/robpatriot/nommie/internal/storage/migrations"
	"github.com/robpatriot/nommie/internal/testdb"
)

func exec(t *testing.T, db *pgxpool.Pool, sql string) {
	t.Helper()
	if _, err := db.Exec(t.Context(), sql); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func bookkeepingTableExists(t *testing.T, db *pgxpool.Pool) bool {
	t.Helper()
	var exists bool
	err := db.QueryRow(t.Context(), "SELECT to_regclass('goose_db_version') IS NOT NULL").Scan(&exists)
	if err != nil {
		t.Fatal(err)
	}
	return exists
}

func TestCheckAppliedMigrated(t *testing.T) {
	db := testdb.New(t)
	if err := migrations.CheckApplied(t.Context(), db); err != nil {
		t.Fatalf("CheckApplied = %v, want nil", err)
	}
}

func TestCheckAppliedMissingMigration(t *testing.T) {
	db := testdb.New(t)
	exec(t, testdb.Owner(t, db), "DELETE FROM goose_db_version WHERE version_id = 1")

	err := migrations.CheckApplied(t.Context(), db)
	var pending *migrations.PendingError
	if !errors.As(err, &pending) {
		t.Fatalf("CheckApplied = %v, want a PendingError", err)
	}
	if !slices.Equal(pending.Versions, []int64{1}) {
		t.Errorf("Versions = %v, want [1]", pending.Versions)
	}
}

func TestCheckAppliedUnappliedRow(t *testing.T) {
	db := testdb.New(t)
	exec(t, testdb.Owner(t, db), "UPDATE goose_db_version SET is_applied = false WHERE version_id = 1")

	var pending *migrations.PendingError
	if err := migrations.CheckApplied(t.Context(), db); !errors.As(err, &pending) {
		t.Fatalf("CheckApplied = %v, want a PendingError", err)
	}
	if !slices.Equal(pending.Versions, []int64{1}) {
		t.Errorf("Versions = %v, want [1]", pending.Versions)
	}
}

func TestCheckAppliedNeverMigratedChangesNothing(t *testing.T) {
	db := testdb.New(t)
	exec(t, testdb.Owner(t, db), "DROP TABLE goose_db_version")

	err := migrations.CheckApplied(t.Context(), db)
	var pending *migrations.PendingError
	if !errors.As(err, &pending) {
		t.Fatalf("CheckApplied = %v, want a PendingError", err)
	}
	if !slices.Equal(pending.Versions, []int64{1}) {
		t.Errorf("Versions = %v, want [1]", pending.Versions)
	}
	if bookkeepingTableExists(t, db) {
		t.Error("CheckApplied created the bookkeeping table")
	}
	// A second call must behave the same.
	if err := migrations.CheckApplied(context.WithoutCancel(t.Context()), db); !errors.As(err, &pending) {
		t.Errorf("second CheckApplied = %v, want a PendingError", err)
	}
}

func TestCheckAppliedNewerSchemaPasses(t *testing.T) {
	db := testdb.New(t)
	exec(t, testdb.Owner(t, db), "INSERT INTO goose_db_version (version_id, is_applied) VALUES (2, true)")

	if err := migrations.CheckApplied(t.Context(), db); err != nil {
		t.Fatalf("CheckApplied = %v, want nil", err)
	}
}

func TestCheckAppliedInTransaction(t *testing.T) {
	// A Querier may be a transaction, not only a pool.
	tx := testdb.Tx(t)
	if err := migrations.CheckApplied(t.Context(), tx); err != nil {
		t.Fatalf("CheckApplied = %v, want nil", err)
	}
}
