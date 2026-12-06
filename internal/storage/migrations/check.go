package migrations

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/pressly/goose/v3"
)

// undefinedTable is the Postgres error code for a table that does not exist.
const undefinedTable = "42P01"

// A Querier runs a query. A pool, a connection and a transaction all do.
type Querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// A PendingError says that the database lacks migrations this program was
// built with.
type PendingError struct {
	// Versions are the numbers of the missing migrations, lowest first.
	Versions []int64
}

func (e *PendingError) Error() string {
	return fmt.Sprintf("the database lacks migrations %v; run the migration step first", e.Versions)
}

// CheckApplied returns a PendingError unless every migration this program was
// built with has been applied to the database. A migration the program does
// not know is not a fault: a backend rolled back by one deploy runs against a
// schema newer than its own (D-18).
//
// It only reads. The migration library's own check creates its bookkeeping
// table when that is missing, and the server must never change the schema
// (D-47).
func CheckApplied(ctx context.Context, db Querier) error {
	built, err := versions()
	if err != nil {
		return err
	}
	applied, err := appliedVersions(ctx, db)
	if err != nil {
		return fmt.Errorf("reading the applied migrations: %w", err)
	}
	var pending []int64
	for _, v := range built {
		if !slices.Contains(applied, v) {
			pending = append(pending, v)
		}
	}
	if len(pending) > 0 {
		return &PendingError{Versions: pending}
	}
	return nil
}

// versions returns the numbers of the migrations built into the program,
// lowest first.
func versions() ([]int64, error) {
	names, err := fs.Glob(files, "*.sql")
	if err != nil {
		return nil, fmt.Errorf("listing the migrations: %w", err)
	}
	built := make([]int64, len(names))
	for i, name := range names {
		built[i], err = goose.NumericComponent(name)
		if err != nil {
			return nil, fmt.Errorf("reading the number of migration %s: %w", name, err)
		}
	}
	slices.Sort(built)
	return built, nil
}

// appliedVersions reads the migration library's bookkeeping table. A database
// that has never been migrated has no such table, and so no versions.
func appliedVersions(ctx context.Context, db Querier) ([]int64, error) {
	rows, err := db.Query(ctx, "SELECT version_id FROM "+goose.DefaultTablename+" WHERE is_applied")
	var applied []int64
	if err == nil {
		applied, err = pgx.CollectRows(rows, pgx.RowTo[int64])
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == undefinedTable {
		return nil, nil
	}
	return applied, err
}
