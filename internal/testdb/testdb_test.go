//go:build integration

package testdb_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/robpatriot/nommie/internal/storage/migrations"
	"github.com/robpatriot/nommie/internal/testdb"
)

// querier is what a transaction and a pool have in common.
type querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func createUser(t *testing.T, q querier) {
	t.Helper()
	var id int64
	const insert = `INSERT INTO users (subject, email, display_name)
		VALUES (gen_random_uuid()::text, 'someone@example.test', 'Someone') RETURNING id`
	if err := q.QueryRow(t.Context(), insert).Scan(&id); err != nil {
		t.Fatalf("creating a user: %v", err)
	}
}

func countUsers(t *testing.T, q querier) int {
	t.Helper()
	var n int
	if err := q.QueryRow(t.Context(), "SELECT count(*) FROM users").Scan(&n); err != nil {
		t.Fatalf("counting users: %v", err)
	}
	return n
}

func TestTxIsRolledBack(t *testing.T) {
	t.Run("write", func(t *testing.T) {
		tx := testdb.Tx(t)
		createUser(t, tx)
		if got := countUsers(t, tx); got != 1 {
			t.Fatalf("users inside the transaction: got %d, want 1", got)
		}
	})
	// The subtest has ended, and with it its transaction.
	if got := countUsers(t, testdb.Tx(t)); got != 0 {
		t.Errorf("users after the writing test ended: got %d, want 0", got)
	}
}

func TestNewDatabasesAreSeparate(t *testing.T) {
	t.Parallel()
	first, second := testdb.New(t), testdb.New(t)
	createUser(t, first)
	if got := countUsers(t, first); got != 1 {
		t.Errorf("users in the database written to: got %d, want 1", got)
	}
	if got := countUsers(t, second); got != 0 {
		t.Errorf("users in the other database: got %d, want 0", got)
	}
}

func TestNewDatabasesCanBeMadeAtOnce(t *testing.T) {
	for range 8 {
		t.Run("", func(t *testing.T) {
			t.Parallel()
			if got := countUsers(t, testdb.New(t)); got != 0 {
				t.Errorf("users in a new database: got %d, want 0", got)
			}
		})
	}
}

// beginner is what a transaction and a pool have in common: on a transaction
// Begin makes a savepoint, so a refused statement leaves it usable.
type beginner interface {
	Begin(ctx context.Context) (pgx.Tx, error)
}

// assertNoTemporaryOrLargeObjects checks that each way of making a temporary
// table or a large object is refused for want of permission.
func assertNoTemporaryOrLargeObjects(t *testing.T, db beginner) {
	t.Helper()
	for _, statement := range []string{
		"CREATE TEMPORARY TABLE refused_temporary (x int)",
		"SELECT lo_creat(-1)",
		"SELECT lo_create(0)",
		"SELECT lo_from_bytea(0, 'x'::bytea)",
	} {
		tx, err := db.Begin(t.Context())
		if err != nil {
			t.Fatalf("beginning: %v", err)
		}
		_, err = tx.Exec(t.Context(), statement)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
			t.Errorf("%s: error = %v, want SQLSTATE 42501", statement, err)
		}
		if err := tx.Rollback(t.Context()); err != nil {
			t.Fatalf("rolling back: %v", err)
		}
	}
}

func TestTxRoleMakesNoTemporaryTableOrLargeObject(t *testing.T) {
	t.Parallel()
	assertNoTemporaryOrLargeObjects(t, testdb.Tx(t))
}

func TestNewRoleMakesNoTemporaryTableOrLargeObject(t *testing.T) {
	t.Parallel()
	assertNoTemporaryOrLargeObjects(t, testdb.New(t))
}

// The template was migrated by scripts/test, so a copy of it has nothing
// left to apply.
func TestTemplateIsCurrent(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	sqlDB, err := sql.Open("pgx", pool.Config().ConnString())
	if err != nil {
		t.Fatalf("opening the database: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })

	applied, err := migrations.Apply(t.Context(), sqlDB)
	if err != nil {
		t.Fatalf("applying the migrations: %v", err)
	}
	if len(applied) != 0 {
		t.Errorf("migrations applied to a copy of the template: got %v, want none", applied)
	}
}
