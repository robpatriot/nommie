//go:build integration

package main

import (
	"errors"
	neturl "net/url"
	"testing"

	"github.com/robpatriot/nommie/internal/storage/migrations"
	"github.com/robpatriot/nommie/internal/testdb"
)

func TestOpenDatabase(t *testing.T) {
	t.Run("migrated", func(t *testing.T) {
		t.Parallel()
		url := testdb.New(t).Config().ConnString()
		pool, err := openDatabase(t.Context(), url)
		if err != nil {
			t.Fatalf("opening a migrated database: %v", err)
		}
		pool.Close()
	})

	t.Run("size of the pool", func(t *testing.T) {
		t.Parallel()
		url := testdb.New(t).Config().ConnString()
		withSize, err := neturl.Parse(url)
		if err != nil {
			t.Fatalf("parsing the database's address: %v", err)
		}
		query := withSize.Query()
		query.Set("pool_max_conns", "3")
		withSize.RawQuery = query.Encode()
		for _, address := range []string{url, withSize.String()} {
			pool, err := openDatabase(t.Context(), address)
			if err != nil {
				t.Fatalf("opening the database: %v", err)
			}
			if got := pool.Config().MaxConns; got != maxConns {
				t.Errorf("the pool holds %d connections at most, want %d", got, maxConns)
			}
			pool.Close()
		}
	})

	t.Run("migrations missing", func(t *testing.T) {
		t.Parallel()
		db := testdb.New(t)
		if _, err := testdb.Owner(t, db).Exec(t.Context(), "DELETE FROM goose_db_version"); err != nil {
			t.Fatalf("forgetting the migrations: %v", err)
		}
		pool, err := openDatabase(t.Context(), db.Config().ConnString())
		if err == nil {
			pool.Close()
			t.Fatal("opened a database that lacks migrations")
		}
		var pending *migrations.PendingError
		if !errors.As(err, &pending) {
			t.Errorf("got error %v, want a PendingError", err)
		}
	})

	t.Run("unreachable", func(t *testing.T) {
		t.Parallel()
		// Port 1 on this machine: nothing listens, so the refusal is instant.
		pool, err := openDatabase(t.Context(), "postgres://nommie:nommie@127.0.0.1:1/nommie")
		if err == nil {
			pool.Close()
			t.Fatal("opened a database that cannot be reached")
		}
	})
}
