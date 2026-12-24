//go:build integration

// Package testdb gives an integration test a database that already has the
// schema. scripts/test builds the databases before any test runs; this
// package only hands them out.
//
// A test chooses by one question: does the code under test commit?
//   - No: Tx, a transaction that is rolled back when the test ends.
//   - Yes: New, a database of the test's own.
//
// Both connect as the restricted role the backend connects as, so that a
// query needing more rights fails here. A test that must itself change the
// schema, write deploy_report, schema_record or goose_db_version, or update
// or delete rows of admin_audit does so through Owner.
package testdb

import (
	"context"
	"crypto/rand"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	// urlVar names the shared database for the restricted role, ownerURLVar
	// the same database for the owner, and templateVar the migrated
	// database that New clones. scripts/test sets all three.
	urlVar      = "TEST_DATABASE_URL"
	ownerURLVar = "TEST_DATABASE_OWNER_URL"
	templateVar = "TEST_DATABASE_TEMPLATE"
	// capPatternVar holds the pattern that matches every test database of
	// this checkout, and capVar how many of them it may hold. scripts/test
	// sets both.
	capPatternVar = "TEST_DATABASE_CAP_PATTERN"
	capVar        = "TEST_DATABASE_CAP"

	// templateRole ends the template's name. A clone has the same name with
	// cloneRoleLen random characters in its place: the form scripts/databases
	// knows a test database by, and short enough that a name stays within
	// the 63 bytes Postgres keeps.
	templateRole = "template"
	cloneRoleLen = 12
)

// Tx returns a transaction on the shared test database. It is rolled back
// when the test ends, so nothing the test writes outlives it or is seen by
// another test.
func Tx(t *testing.T) pgx.Tx {
	t.Helper()
	conn := connect(t, setting(t, urlVar))
	tx, err := conn.Begin(t.Context())
	if err != nil {
		t.Fatalf("testdb: beginning a transaction: %v", err)
	}
	t.Cleanup(func() {
		// The test's own context is cancelled by now.
		if err := tx.Rollback(context.Background()); err != nil {
			t.Errorf("testdb: rolling back: %v", err)
		}
	})
	return tx
}

// New returns a pool of connections to a database that belongs to this test
// alone: a copy of the migrated template. The database is dropped when the
// test ends.
func New(t *testing.T) *pgxpool.Pool {
	t.Helper()
	template := setting(t, templateVar)
	u := parsedSetting(t, urlVar)
	run, ok := strings.CutSuffix(template, templateRole)
	if !ok {
		t.Fatalf("testdb: %s does not end in %q", templateVar, templateRole)
	}
	// Named after the run, so that scripts/test finds and drops any database
	// the run leaves behind.
	name := pgx.Identifier{run + strings.ToLower(rand.Text())[:cloneRoleLen]}.Sanitize()
	u.Path = "/" + name[1:len(name)-1]

	// Only the owner may create and drop databases.
	admin := connect(t, setting(t, ownerURLVar))
	requireRoom(t, admin)
	create := fmt.Sprintf("CREATE DATABASE %s TEMPLATE %s", name, pgx.Identifier{template}.Sanitize())
	if _, err := admin.Exec(t.Context(), create); err != nil {
		t.Fatalf("testdb: cloning the template: %v", err)
	}
	t.Cleanup(func() {
		// Registered before the pool's cleanup, so it runs after the pool
		// has closed. FORCE ends any connection the test leaked.
		_, err := admin.Exec(context.Background(), "DROP DATABASE "+name+" WITH (FORCE)")
		if err != nil {
			t.Errorf("testdb: dropping the test's database: %v", err)
		}
	})
	// A copy does not take the template's rights on the database itself, so
	// what the migration step revoked there is revoked again.
	if _, err := admin.Exec(t.Context(), "REVOKE TEMPORARY ON DATABASE "+name+" FROM PUBLIC"); err != nil {
		t.Fatalf("testdb: revoking temporary tables: %v", err)
	}

	pool, err := pgxpool.New(t.Context(), u.String())
	if err != nil {
		t.Fatalf("testdb: opening the test's database: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// Owner returns a pool of connections, as the owner of the schema, to the
// database of pool, which came from New. It is for a test's own statement
// that needs more rights than the restricted role has, never for the code
// under test. It closes before that database is dropped.
func Owner(t *testing.T, pool *pgxpool.Pool) *pgxpool.Pool {
	t.Helper()
	u := parsedSetting(t, ownerURLVar)
	u.Path = "/" + pool.Config().ConnConfig.Database
	owner, err := pgxpool.New(t.Context(), u.String())
	if err != nil {
		t.Fatalf("testdb: opening the test's database as the owner: %v", err)
	}
	// Registered after New's drop, so it runs before it.
	t.Cleanup(owner.Close)
	return owner
}

// requireRoom fails the test if this checkout already holds as many test
// databases as it may. A run that leaks them, or too many runs at once, then
// stops with a reason, before the server's disk or memory is the limit.
func requireRoom(t *testing.T, admin *pgx.Conn) {
	t.Helper()
	limit, err := strconv.Atoi(setting(t, capVar))
	if err != nil || limit < 1 {
		t.Fatalf("testdb: %s is not a number above 0", capVar)
	}
	var held int
	const count = "SELECT count(*) FROM pg_database WHERE datname ~ $1"
	if err := admin.QueryRow(t.Context(), count, setting(t, capPatternVar)).Scan(&held); err != nil {
		t.Fatalf("testdb: counting the test databases: %v", err)
	}
	if held >= limit {
		t.Fatalf("testdb: this checkout holds %d test databases and the cap is %d (NOMMIE_TEST_DB_CAP); "+
			"scripts/databases prune drops those left behind", held, limit)
	}
}

// connect opens one connection that is closed when the test ends.
func connect(t *testing.T, databaseURL string) *pgx.Conn {
	t.Helper()
	conn, err := pgx.Connect(t.Context(), databaseURL)
	if err != nil {
		t.Fatalf("testdb: connecting: %v", err)
	}
	t.Cleanup(func() {
		if err := conn.Close(context.Background()); err != nil {
			t.Errorf("testdb: closing the connection: %v", err)
		}
	})
	return conn
}

func parsedSetting(t *testing.T, name string) *url.URL {
	t.Helper()
	u, err := url.Parse(setting(t, name))
	if err != nil {
		t.Fatalf("testdb: reading %s: %v", name, err)
	}
	return u
}

func setting(t *testing.T, name string) string {
	t.Helper()
	value := os.Getenv(name)
	if value == "" {
		t.Fatalf("testdb: %s is not set; run integration tests with scripts/test backend --integration", name)
	}
	return value
}
