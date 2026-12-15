//go:build integration

package auth_test

import (
	"crypto/sha256"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robpatriot/nommie/internal/auth"
	"github.com/robpatriot/nommie/internal/storage"
)

// t0 is the instant most tests sign in at. Nothing reads the clock: every
// call that depends on time is given an instant.
var t0 = time.Date(2030, 1, 1, 12, 0, 0, 0, time.UTC)

const (
	adminEmail = "admin@example.test"
	day        = 24 * time.Hour
)

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// newClosedServerURL returns an address that nothing listens at.
func newClosedServerURL(t testing.TB) string {
	t.Helper()
	srv := httptest.NewServer(http.NotFoundHandler())
	addr := srv.URL
	srv.Close()
	return addr
}

// baseConfig is a configuration with an open allowlist and no admin.
func baseConfig() auth.Config {
	return auth.Config{
		PublicURL:    "http://localhost:8080",
		IssuerURL:    "http://localhost:9000",
		ClientID:     "client-id",
		ClientSecret: "client-secret",
	}
}

// newService returns a service that logs to the test's output, which is shown
// when the test fails: the log alone says why a sign-in failed.
func newService(t testing.TB, pool *pgxpool.Pool, cfg auth.Config) *auth.Service {
	t.Helper()
	svc, err := auth.New(pool, slog.New(slog.NewTextHandler(t.Output(), nil)), cfg)
	if err != nil {
		t.Fatalf("auth.New: %v", err)
	}
	return svc
}

func allowlist(t testing.TB, value string) auth.Allowlist {
	t.Helper()
	list, err := auth.ParseAllowlist(value)
	if err != nil {
		t.Fatalf("ParseAllowlist(%q): %v", value, err)
	}
	return list
}

func verified(subject, email string) auth.Identity {
	return auth.Identity{Subject: subject, Email: email, EmailVerified: true}
}

func count(t testing.TB, pool *pgxpool.Pool, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(t.Context(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}

func userCount(t testing.TB, pool *pgxpool.Pool) int {
	t.Helper()
	return count(t, pool, "SELECT count(*) FROM users")
}

func sessionCount(t testing.TB, pool *pgxpool.Pool) int {
	t.Helper()
	return count(t, pool, "SELECT count(*) FROM sessions")
}

func adminCount(t testing.TB, pool *pgxpool.Pool) int {
	t.Helper()
	return count(t, pool, "SELECT count(*) FROM users WHERE is_admin")
}

// storedSession reads a session by the token the browser holds: the
// database knows it only by its SHA-256.
func storedSession(t testing.TB, pool *pgxpool.Pool, token string) (storage.Session, error) {
	t.Helper()
	return storage.SessionByTokenHash(t.Context(), pool, sha256.Sum256([]byte(token)))
}

func mustSignIn(t testing.TB, svc *auth.Service, id auth.Identity, now time.Time, replaces string) (string, storage.User) {
	t.Helper()
	token, user, err := svc.SignIn(t.Context(), id, now, replaces)
	if err != nil {
		t.Fatalf("SignIn(%q): %v", id.Subject, err)
	}
	return token, user
}
