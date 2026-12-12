//go:build integration

package auth_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robpatriot/nommie/internal/storage"
	"github.com/robpatriot/nommie/internal/testdb"
)

func auditEntries(t testing.TB, pool *pgxpool.Pool) []storage.AuditRecord {
	t.Helper()
	entries, err := storage.AuditLog(t.Context(), pool, 0, 100)
	if err != nil {
		t.Fatalf("reading the audit log: %v", err)
	}
	return entries
}

func TestBootstrapAdminIsRecordedInTheAuditLog(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	cfg := baseConfig()
	cfg.AdminEmail = adminEmail
	svc := newService(t, pool, cfg)

	_, user := mustSignIn(t, svc, verified("sub-admin", adminEmail), t0, "")
	if !user.Admin {
		t.Fatal("the configured email did not become admin")
	}
	entries := auditEntries(t, pool)
	if len(entries) != 1 {
		t.Fatalf("audit entries = %d, want 1", len(entries))
	}
	got := entries[0]
	if got.Action != storage.AuditBootstrapAdmin {
		t.Errorf("Action = %v, want the bootstrap admin", got.Action)
	}
	if got.Actor != nil {
		t.Errorf("Actor = %+v, want none", got.Actor)
	}
	if got.Game != nil {
		t.Errorf("Game = %+v, want none", got.Game)
	}
	if got.Target == nil || got.Target.ID != user.ID || !got.Target.Admin || got.Target.DisplayName != user.DisplayName {
		t.Errorf("Target = %+v, want user %d as an admin named %q", got.Target, user.ID, user.DisplayName)
	}
	if !got.At.Equal(t0) {
		t.Errorf("At = %v, want the sign-in's instant %v", got.At, t0)
	}

	// Signing in again as the same admin adds nothing.
	mustSignIn(t, svc, verified("sub-admin", adminEmail), t0.Add(day), "")
	if n := len(auditEntries(t, pool)); n != 1 {
		t.Errorf("audit entries after a second sign-in = %d, want 1", n)
	}
}

func TestSignInOfTheAdminEmailWhileAnAdminExistsAddsNoEntry(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	cfg := baseConfig()
	cfg.AdminEmail = adminEmail
	svc := newService(t, pool, cfg)

	// An admin exists already, made some other way.
	_, first := mustSignIn(t, svc, verified("sub-first", "first@example.test"), t0, "")
	if _, err := pool.Exec(t.Context(), "UPDATE users SET is_admin = true WHERE id = $1", int64(first.ID)); err != nil {
		t.Fatalf("making an admin: %v", err)
	}

	_, other := mustSignIn(t, svc, verified("sub-other", adminEmail), t0.Add(time.Hour), "")
	if other.Admin {
		t.Error("the configured email became admin while an admin existed")
	}
	if n := len(auditEntries(t, pool)); n != 0 {
		t.Errorf("audit entries = %d, want 0", n)
	}
}
