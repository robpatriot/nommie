//go:build integration

package admin_test

import (
	"crypto/rand"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robpatriot/nommie/internal/admin"
	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/storage"
	"github.com/robpatriot/nommie/internal/testdb"
)

// env is the admin service on a database of the test's own.
type env struct {
	t    *testing.T
	pool *pgxpool.Pool
	svc  *admin.Service
}

func newEnv(t *testing.T) *env {
	t.Helper()
	pool := testdb.New(t)
	return &env{t: t, pool: pool, svc: admin.New(pool)}
}

// user creates an ordinary user with the display name and email given, or
// random ones where they are empty.
func (e *env) user(name, email string) engine.PlayerID {
	e.t.Helper()
	subject := rand.Text()
	if name == "" {
		name = subject[:12]
	}
	if email == "" {
		email = subject + "@example.test"
	}
	var id engine.PlayerID
	err := pgx.BeginFunc(e.t.Context(), e.pool, func(tx pgx.Tx) error {
		user, err := storage.CreateUser(e.t.Context(), tx, storage.NewUser{
			Subject:     subject,
			Email:       email,
			DisplayName: name,
		})
		id = user.ID
		return err
	})
	if err != nil {
		e.t.Fatalf("creating a user: %v", err)
	}
	return id
}

// makeAdmin makes the user an admin, as a grant would, but records nothing
// in the audit log.
func (e *env) makeAdmin(id engine.PlayerID) {
	e.t.Helper()
	err := pgx.BeginFunc(e.t.Context(), e.pool, func(tx pgx.Tx) error {
		return storage.SetUserAdmin(e.t.Context(), tx, id, true)
	})
	if err != nil {
		e.t.Fatalf("making user %d an admin: %v", id, err)
	}
}

// admin creates a user who is an admin.
func (e *env) admin() engine.PlayerID {
	e.t.Helper()
	id := e.user("", "")
	e.makeAdmin(id)
	return id
}
