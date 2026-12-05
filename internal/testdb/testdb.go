//go:build integration

// Package testdb gives an integration test a database that already has the
// schema (D-38). scripts/test builds the databases before any test runs; this
// package only hands them out.
//
// A test chooses by one question: does the code under test commit?
//   - No: Tx, a transaction that is rolled back when the test ends.
//   - Yes: New, a database of the test's own.
package testdb

import (
	"context"
	"crypto/rand"
	"fmt"
	"net/url"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	// urlVar names the shared database, and templateVar the migrated
	// database that New clones. scripts/test sets both.
	urlVar      = "TEST_DATABASE_URL"
	templateVar = "TEST_DATABASE_TEMPLATE"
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
	shared := setting(t, urlVar)
	template := setting(t, templateVar)

	u, err := url.Parse(shared)
	if err != nil {
		t.Fatalf("testdb: reading %s: %v", urlVar, err)
	}
	// Named after the template, so that scripts/test finds and drops any
	// database an interrupted run leaves behind.
	name := pgx.Identifier{template + "_" + rand.Text()}.Sanitize()
	u.Path = "/" + name[1:len(name)-1]

	admin := connect(t, shared)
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

	pool, err := pgxpool.New(t.Context(), u.String())
	if err != nil {
		t.Fatalf("testdb: opening the test's database: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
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

func setting(t *testing.T, name string) string {
	t.Helper()
	value := os.Getenv(name)
	if value == "" {
		t.Fatalf("testdb: %s is not set; run integration tests with scripts/test backend --integration", name)
	}
	return value
}
