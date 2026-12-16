//go:build integration

package migrations_test

import (
	"context"
	"crypto/rand"
	"errors"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/robpatriot/nommie/internal/storage/migrations"
	"github.com/robpatriot/nommie/internal/testdb"
)

// insufficientPrivilege is the SQLSTATE of a statement refused for want of
// permission.
const insufficientPrivilege = "42501"

// invalidPassword is the SQLSTATE of a login refused for a wrong password.
const invalidPassword = "28P01"

// ownerURL is the owner's URL of the shared test database. A role belongs to
// the whole server, so it is dropped through a connection of its own.
func ownerURL(t *testing.T) *url.URL {
	t.Helper()
	raw := os.Getenv("TEST_DATABASE_OWNER_URL")
	if raw == "" {
		t.Fatal("TEST_DATABASE_OWNER_URL is not set; run integration tests with scripts/test backend --integration")
	}
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// newRole returns a random role name that does not exist, and removes the
// role when the test ends. A test that grants the role rights in a database
// calls dropOwnedAtEnd for it, which runs before this.
func newRole(t *testing.T) string {
	t.Helper()
	role := "nommie_test_role_" + strings.ToLower(rand.Text())[:12]
	t.Cleanup(func() {
		ctx := context.Background()
		conn, err := pgx.Connect(ctx, ownerURL(t).String())
		if err != nil {
			t.Errorf("connecting to drop %s: %v", role, err)
			return
		}
		defer func() { _ = conn.Close(ctx) }()
		if _, err := conn.Exec(ctx, "DROP ROLE IF EXISTS "+pgx.Identifier{role}.Sanitize()); err != nil {
			t.Errorf("dropping %s: %v", role, err)
		}
	})
	return role
}

// dropOwnedAtEnd drops what the role holds in the database of owner when the
// test ends, which a role must lose before it is dropped. Call it after the
// pool is made: the cleanup then runs before the pool closes.
func dropOwnedAtEnd(t *testing.T, owner *pgxpool.Pool, role string) {
	t.Helper()
	t.Cleanup(func() {
		ctx := context.Background()
		var exists bool
		if err := owner.QueryRow(ctx, "SELECT EXISTS (SELECT FROM pg_roles WHERE rolname = $1)", role).Scan(&exists); err != nil {
			t.Errorf("looking up %s: %v", role, err)
			return
		}
		if !exists {
			return
		}
		if _, err := owner.Exec(ctx, "DROP OWNED BY "+pgx.Identifier{role}.Sanitize()); err != nil {
			t.Errorf("dropping what %s holds: %v", role, err)
		}
	})
}

// step runs the migration step against the database of owner, as cmd/migrate
// does.
func step(ctx context.Context, owner *pgxpool.Pool, role, password string) error {
	db := stdlib.OpenDBFromPool(owner)
	defer func() { _ = db.Close() }()
	if _, err := migrations.Apply(ctx, db); err != nil {
		return err
	}
	return migrations.GrantRole(ctx, db, role, password)
}

// newDatabase returns an owner's pool on a database of the test's own.
func newDatabase(t *testing.T) *pgxpool.Pool {
	t.Helper()
	return testdb.Owner(t, testdb.New(t))
}

// connectAs opens a connection to the database of owner as another role.
func connectAs(ctx context.Context, t *testing.T, owner *pgxpool.Pool, role, password string) (*pgx.Conn, error) {
	t.Helper()
	u := ownerURL(t)
	u.User = url.UserPassword(role, password)
	u.Path = "/" + owner.Config().ConnConfig.Database
	return pgx.Connect(ctx, u.String())
}

func mustConnectAs(t *testing.T, owner *pgxpool.Pool, role, password string) *pgx.Conn {
	t.Helper()
	conn, err := connectAs(t.Context(), t, owner, role, password)
	if err != nil {
		t.Fatalf("logging in as %s: %v", role, err)
	}
	t.Cleanup(func() { _ = conn.Close(context.Background()) })
	return conn
}

func randomPassword() string {
	return "pw-" + rand.Text()
}

func assertCode(t *testing.T, err error, code, what string) {
	t.Helper()
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		t.Errorf("%s: error = %v, want a refusal from Postgres", what, err)
		return
	}
	if pgErr.Code != code {
		t.Errorf("%s: SQLSTATE %s (%s), want %s", what, pgErr.Code, pgErr.Message, code)
	}
}

// Criterion 7.
func TestMigrationStepCreatesALoginRoleWithNoPowers(t *testing.T) {
	t.Parallel()
	owner := newDatabase(t)
	role, password := newRole(t), randomPassword()
	dropOwnedAtEnd(t, owner, role)

	if err := step(t.Context(), owner, role, password); err != nil {
		t.Fatalf("the migration step: %v", err)
	}

	var super, createDB, createRole, login bool
	err := owner.QueryRow(t.Context(),
		"SELECT rolsuper, rolcreatedb, rolcreaterole, rolcanlogin FROM pg_roles WHERE rolname = $1", role).
		Scan(&super, &createDB, &createRole, &login)
	if err != nil {
		t.Fatalf("the role does not exist: %v", err)
	}
	if super || createDB || createRole {
		t.Errorf("superuser=%v createdb=%v createrole=%v, want none", super, createDB, createRole)
	}
	if !login {
		t.Error("the role cannot log in")
	}
	conn := mustConnectAs(t, owner, role, password)
	var user string
	if err := conn.QueryRow(t.Context(), "SELECT current_user").Scan(&user); err != nil || user != role {
		t.Errorf("current_user = %q, %v, want %q", user, err, role)
	}

	// What the role cannot make: a database or a role.
	_, err = conn.Exec(t.Context(), "CREATE DATABASE "+pgx.Identifier{role + "_db"}.Sanitize())
	assertCode(t, err, insufficientPrivilege, "creating a database")
	_, err = conn.Exec(t.Context(), "CREATE ROLE "+pgx.Identifier{role + "_other"}.Sanitize())
	assertCode(t, err, insufficientPrivilege, "creating a role")
}

// Criterion 8.
func TestRestrictedRoleReadsAndWritesRowsAndNothingElse(t *testing.T) {
	t.Parallel()
	owner := newDatabase(t)
	role, password := newRole(t), randomPassword()
	dropOwnedAtEnd(t, owner, role)
	if err := step(t.Context(), owner, role, password); err != nil {
		t.Fatalf("the migration step: %v", err)
	}
	conn := mustConnectAs(t, owner, role, password)
	ctx := t.Context()

	var id int64
	err := conn.QueryRow(ctx,
		"INSERT INTO users (subject, email, display_name) VALUES ('subject-1', 'a@example.test', 'Ann') RETURNING id").Scan(&id)
	if err != nil {
		t.Fatalf("inserting a row: %v", err)
	}
	var name string
	if err := conn.QueryRow(ctx, "SELECT display_name FROM users WHERE id = $1", id).Scan(&name); err != nil || name != "Ann" {
		t.Fatalf("reading the row: %q, %v", name, err)
	}
	if tag, err := conn.Exec(ctx, "UPDATE users SET display_name = 'Bea' WHERE id = $1", id); err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("changing the row: %v, %v", tag, err)
	}
	if err := conn.QueryRow(ctx, "SELECT display_name FROM users WHERE id = $1", id).Scan(&name); err != nil || name != "Bea" {
		t.Fatalf("reading the changed row: %q, %v", name, err)
	}
	if tag, err := conn.Exec(ctx, "DELETE FROM users WHERE id = $1", id); err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("deleting the row: %v, %v", tag, err)
	}

	var versions int
	if err := conn.QueryRow(ctx, "SELECT count(*) FROM goose_db_version").Scan(&versions); err != nil {
		t.Errorf("reading goose_db_version: %v", err)
	}

	for what, statement := range map[string]string{
		"creating a table":       "CREATE TABLE refused_table (x int)",
		"altering a table":       "ALTER TABLE users ADD COLUMN refused_column int",
		"dropping a table":       "DROP TABLE users",
		"truncating a table":     "TRUNCATE users",
		"inserting a migration":  "INSERT INTO goose_db_version (version_id, is_applied) VALUES (99, true)",
		"changing a migration":   "UPDATE goose_db_version SET is_applied = false",
		"deleting a migration":   "DELETE FROM goose_db_version",
		"truncating bookkeeping": "TRUNCATE goose_db_version",
	} {
		_, err := conn.Exec(ctx, statement)
		assertCode(t, err, insufficientPrivilege, what)
	}
}

// Criterion 8, for a table made after the role was first granted rights: the
// step runs on every deploy so that new tables are covered.
func TestMigrationStepAgainCoversATableAddedSince(t *testing.T) {
	t.Parallel()
	owner := newDatabase(t)
	role, password := newRole(t), randomPassword()
	dropOwnedAtEnd(t, owner, role)
	if err := step(t.Context(), owner, role, password); err != nil {
		t.Fatalf("the migration step: %v", err)
	}
	if _, err := owner.Exec(t.Context(), "CREATE TABLE added_since (x int)"); err != nil {
		t.Fatal(err)
	}
	if err := step(t.Context(), owner, role, password); err != nil {
		t.Fatalf("the migration step again: %v", err)
	}
	conn := mustConnectAs(t, owner, role, password)
	if _, err := conn.Exec(t.Context(), "INSERT INTO added_since VALUES (1)"); err != nil {
		t.Errorf("inserting into a table added since: %v", err)
	}
}

// Criterion 9.
func TestMigrationStepAgainChangesThePassword(t *testing.T) {
	t.Parallel()
	owner := newDatabase(t)
	role, oldPassword, newPassword := newRole(t), randomPassword(), randomPassword()
	dropOwnedAtEnd(t, owner, role)
	if err := step(t.Context(), owner, role, oldPassword); err != nil {
		t.Fatalf("the migration step: %v", err)
	}
	mustConnectAs(t, owner, role, oldPassword)

	if err := step(t.Context(), owner, role, newPassword); err != nil {
		t.Fatalf("the migration step with a new password: %v", err)
	}
	mustConnectAs(t, owner, role, newPassword)
	conn, err := connectAs(t.Context(), t, owner, role, oldPassword)
	if err == nil {
		_ = conn.Close(context.Background())
		t.Fatal("the old password still logs in")
	}
	assertCode(t, err, invalidPassword, "logging in with the old password")
}

// Criterion 10: the role is the same in all four, which is the case that
// races to create it.
func TestMigrationStepRunsAtOnceAgainstFourDatabases(t *testing.T) {
	t.Parallel()
	role, password := newRole(t), randomPassword()
	var owners []*pgxpool.Pool
	for range 4 {
		owner := newDatabase(t)
		dropOwnedAtEnd(t, owner, role)
		owners = append(owners, owner)
	}

	var wg sync.WaitGroup
	start := make(chan struct{})
	errs := make([]error, len(owners))
	for i, owner := range owners {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			errs[i] = step(t.Context(), owner, role, password)
		}()
	}
	close(start)
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Errorf("run %d: %v", i, err)
		}
	}
	for i, owner := range owners {
		conn, err := connectAs(t.Context(), t, owner, role, password)
		if err != nil {
			t.Errorf("logging in to database %d: %v", i, err)
			continue
		}
		var n int
		if err := conn.QueryRow(t.Context(), "SELECT count(*) FROM users").Scan(&n); err != nil {
			t.Errorf("reading database %d: %v", i, err)
		}
		_ = conn.Close(context.Background())
	}
}
