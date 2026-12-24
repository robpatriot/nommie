package migrations

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
)

// GrantRole creates the restricted role if it is missing and puts it in the
// state written here: its password, no settings of its own, and its rights
// in the database db is connected to. db connects as the schema's owner. It
// runs on every migration, so that tables added since are covered, a new
// password takes effect with a deploy, and nothing the role was given by
// other means remains of its settings, its rights on tables, or its rights
// to create temporary tables and large objects. Settings made for the
// server's other databases are left.
//
// One right it takes away is not of that database alone: no role but a
// superuser may then connect to postgres and template1, the databases every
// server comes with, unless it is granted that by name.
//
// The role may read and write the rows of every table, with these
// exceptions: it may only insert into and read the admin audit log, and only
// read the deploy's report, the migration library's bookkeeping and the
// schema record. It may do nothing else: it cannot change the schema, record
// a migration, log in as anyone else or create anything.
//
// The password must be printable ASCII. It is never sent to Postgres, which
// gets its SCRAM verifier.
func GrantRole(ctx context.Context, db *sql.DB, role, password string) (err error) {
	// Before the transaction, so that a refused password changes nothing.
	salt := make([]byte, scramSaltLen)
	rand.Read(salt) // never returns an error
	verifier, err := scramVerifier(password, salt)
	if err != nil {
		return fmt.Errorf("making the verifier of the restricted role's password: %w", err)
	}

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
	// full, the password's verifier with it.
	if _, err := tx.ExecContext(ctx, "SET LOCAL log_min_error_statement = panic"); err != nil {
		return fmt.Errorf("keeping the verifier out of the server's log: %w", err)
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

	// These statements take no parameters, so Postgres quotes the names and
	// the verifier itself, with format's %I and %L.
	//
	// RESET ALL leaves the settings made for one database, so those are reset
	// too. The rights are revoked before they are granted, so that these
	// statements are the whole of what the role has: revoking a right on a
	// table also revokes it on the table's columns. Other sessions see only
	// the result, when the transaction commits.
	//
	// Postgres lets every role create temporary tables and large objects,
	// through PUBLIC, so those rights are revoked from PUBLIC as well as from
	// the role. The three functions are all that make a large object, but for
	// lo_import, which is a superuser's already. A copy of the database keeps
	// the rights on functions but not those on the database itself.
	//
	// The rights on postgres and template1 are the server's, so runs against
	// different databases change the same rows. The lock above keeps them
	// apart: Postgres fails a change to a row that another has just changed.
	var statements []string
	if !exists {
		statements = append(statements, "CREATE ROLE %1$I")
	}
	statements = append(statements,
		"ALTER ROLE %1$I LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS PASSWORD %2$L",
		"ALTER ROLE %1$I RESET ALL",
		"ALTER ROLE %1$I IN DATABASE %3$I RESET ALL",
		"REVOKE TEMPORARY ON DATABASE %3$I FROM PUBLIC, %1$I",
		"REVOKE EXECUTE ON FUNCTION lo_creat(integer), lo_create(oid), lo_from_bytea(oid, bytea) FROM PUBLIC, %1$I",
		"REVOKE CONNECT ON DATABASE postgres, template1 FROM PUBLIC, %1$I",
		"GRANT USAGE ON SCHEMA public TO %1$I",
		"REVOKE ALL ON ALL TABLES IN SCHEMA public FROM %1$I",
		"GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO %1$I",
		"REVOKE UPDATE, DELETE ON admin_audit FROM %1$I",
		"REVOKE INSERT, UPDATE, DELETE ON deploy_report, goose_db_version, schema_record FROM %1$I",
	)
	for _, template := range statements {
		var statement string
		if err := tx.QueryRowContext(ctx, "SELECT format($1, $2::text, $3::text, current_database())", template, role, verifier).Scan(&statement); err != nil {
			return fmt.Errorf("quoting the restricted role's statements: %w", err)
		}
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			// The statement holds the verifier; the error from Postgres
			// does not.
			return fmt.Errorf("granting the restricted role its rights: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("granting the restricted role its rights: %w", err)
	}
	return nil
}
