package migrations

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// GrantRole creates the restricted role if it is missing, sets its password
// and grants its rights in the database db is connected to. db connects as
// the schema's owner. It runs on every migration, so that tables added since
// are covered and a new password takes effect with a deploy.
//
// The role may read and write the rows of every table, but only read the
// migration library's bookkeeping and the schema record, and nothing else: it cannot change the
// schema, record a migration, log in as anyone else or create anything.
func GrantRole(ctx context.Context, db *sql.DB, role, password string) (err error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("granting the restricted role its rights: %w", err)
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, tx.Rollback())
		}
	}()

	// A failed statement would otherwise be written to the server's log in
	// full, the password with it.
	if _, err := tx.ExecContext(ctx, "SET LOCAL log_min_error_statement = panic"); err != nil {
		return fmt.Errorf("keeping the password out of the server's log: %w", err)
	}
	// A role belongs to the whole server, not to one database, so callers
	// migrating different databases at once would race to create it. An
	// advisory lock covers one database only; this lock covers the server.
	if _, err := tx.ExecContext(ctx, "LOCK TABLE pg_authid IN SHARE ROW EXCLUSIVE MODE"); err != nil {
		return fmt.Errorf("locking the server's roles: %w", err)
	}
	var exists bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT FROM pg_roles WHERE rolname = $1)", role).Scan(&exists); err != nil {
		return fmt.Errorf("looking up the restricted role: %w", err)
	}

	// These statements take no parameters, so Postgres quotes the name and
	// the password itself, with format's %I and %L.
	var statements []string
	if !exists {
		statements = append(statements, "CREATE ROLE %1$I")
	}
	statements = append(statements,
		"ALTER ROLE %1$I LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS PASSWORD %2$L",
		"GRANT USAGE ON SCHEMA public TO %1$I",
		"GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO %1$I",
		"REVOKE INSERT, UPDATE, DELETE ON goose_db_version, schema_record FROM %1$I",
	)
	for _, template := range statements {
		var statement string
		if err := tx.QueryRowContext(ctx, "SELECT format($1, $2::text, $3::text)", template, role, password).Scan(&statement); err != nil {
			return fmt.Errorf("quoting the restricted role's statements: %w", err)
		}
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			// The statement holds the password; the error from Postgres
			// does not.
			return fmt.Errorf("granting the restricted role its rights: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("granting the restricted role its rights: %w", err)
	}
	return nil
}
