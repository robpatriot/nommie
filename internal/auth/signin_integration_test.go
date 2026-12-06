//go:build integration

package auth_test

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robpatriot/nommie/internal/auth"
	"github.com/robpatriot/nommie/internal/storage"
	"github.com/robpatriot/nommie/internal/testdb"
)

func TestSignInCreatesAccountAndSession(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	svc := newService(t, pool, baseConfig())

	id := auth.Identity{Subject: "sub-alice", Email: "  Alice@Example.TEST ", EmailVerified: true, Name: "Alice"}
	token, user := mustSignIn(t, svc, id, t0, "")
	if token == "" {
		t.Fatal("empty token")
	}
	if user.ID == 0 {
		t.Error("user has no id")
	}
	if user.Email != "alice@example.test" {
		t.Errorf("Email = %q, want it trimmed and lower case", user.Email)
	}
	if user.DisplayName != "Alice" {
		t.Errorf("DisplayName = %q, want Alice", user.DisplayName)
	}
	if user.Admin {
		t.Error("a new user is an admin")
	}

	got, err := svc.Authenticate(t.Context(), token, t0.Add(time.Minute))
	if err != nil {
		t.Fatalf("Authenticate: %v", err)
	}
	if got.ID != user.ID || got.Email != user.Email || got.DisplayName != user.DisplayName {
		t.Errorf("Authenticate = %+v, want %+v", got, user)
	}

	// The database holds the token's SHA-256 and nothing that signs anyone in.
	session, err := storedSession(t, pool, token)
	if err != nil {
		t.Fatalf("looking up the stored session: %v", err)
	}
	if !session.CreatedAt.Equal(t0) {
		t.Errorf("CreatedAt = %v, want %v", session.CreatedAt, t0)
	}
	if !session.ExpiresAt.Equal(t0.Add(auth.AbsoluteLifetime)) {
		t.Errorf("ExpiresAt = %v, want %v", session.ExpiresAt, t0.Add(auth.AbsoluteLifetime))
	}
	if n := count(t, pool, "SELECT count(*) FROM sessions WHERE token_hash = convert_to($1, 'UTF8')", token); n != 0 {
		t.Errorf("the token itself is stored (%d rows)", n)
	}
}

func TestSignInTokensAreDistinct(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	svc := newService(t, pool, baseConfig())
	seen := map[string]bool{}
	for i := range 5 {
		token, _ := mustSignIn(t, svc, verified("sub-1", "a@example.test"), t0, "")
		if seen[token] {
			t.Fatalf("sign-in %d repeats a token", i)
		}
		seen[token] = true
	}
	// Without a replaced token, every session lives.
	if n := sessionCount(t, pool); n != 5 {
		t.Errorf("sessions = %d, want 5", n)
	}
	for token := range seen {
		if _, err := svc.Authenticate(t.Context(), token, t0); err != nil {
			t.Errorf("Authenticate: %v", err)
		}
	}
}

func TestSignInFindsThePersonBySubject(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	svc := newService(t, pool, baseConfig())

	_, first := mustSignIn(t, svc, verified("sub-1", "same@example.test"), t0, "")
	_, again := mustSignIn(t, svc, verified("sub-1", "same@example.test"), t0.Add(day), "")
	if again.ID != first.ID {
		t.Errorf("same subject gave user %d then %d", first.ID, again.ID)
	}
	// The same email under another subject is another person.
	_, other := mustSignIn(t, svc, verified("sub-2", "same@example.test"), t0.Add(day), "")
	if other.ID == first.ID {
		t.Error("two subjects with one email are one user")
	}
	if n := userCount(t, pool); n != 2 {
		t.Errorf("users = %d, want 2", n)
	}
}

func TestSignInEmailFollowsTheProvider(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	svc := newService(t, pool, baseConfig())

	token, first := mustSignIn(t, svc, verified("sub-1", "old@example.test"), t0, "")
	token2, moved := mustSignIn(t, svc, verified("sub-1", "  New@Example.TEST"), t0.Add(day), token)
	if moved.ID != first.ID {
		t.Fatalf("user changed from %d to %d", first.ID, moved.ID)
	}
	if moved.Email != "new@example.test" {
		t.Errorf("Email = %q, want new@example.test", moved.Email)
	}
	got, err := svc.Authenticate(t.Context(), token2, t0.Add(day))
	if err != nil {
		t.Fatal(err)
	}
	if got.Email != "new@example.test" {
		t.Errorf("stored email = %q, want new@example.test", got.Email)
	}
	if n := userCount(t, pool); n != 1 {
		t.Errorf("users = %d, want 1", n)
	}
}

func TestSignInRejectsIncompleteIdentity(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	svc := newService(t, pool, baseConfig())
	cases := []struct {
		name string
		id   auth.Identity
	}{
		{"no subject", verified("", "a@example.test")},
		{"no email", verified("sub", "")},
		{"blank email", verified("sub", "   ")},
		{"no at sign", verified("sub", "invalid.example.test")},
		{"two at signs", verified("sub", "user@@example.test")},
		{"empty local part", verified("sub", "@example.test")},
		{"empty domain", verified("sub", "user@")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			token, user, err := svc.SignIn(t.Context(), tc.id, t0, "")
			if !errors.Is(err, auth.ErrInvalidIdentity) {
				t.Fatalf("SignIn error = %v, want ErrInvalidIdentity", err)
			}
			if token != "" || user != (storage.User{}) {
				t.Errorf("SignIn returned %q, %+v with an error", token, user)
			}
		})
	}
	if userCount(t, pool) != 0 || sessionCount(t, pool) != 0 {
		t.Error("a refused sign-in left rows behind")
	}
}

func TestSignInUnverifiedEmail(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	cfg := baseConfig()
	cfg.AdminEmail = adminEmail
	svc := newService(t, pool, cfg)

	for _, email := range []string{"new@example.test", adminEmail} {
		id := auth.Identity{Subject: "sub-" + email, Email: email, EmailVerified: false}
		token, _, err := svc.SignIn(t.Context(), id, t0, "")
		if !errors.Is(err, auth.ErrUnverified) {
			t.Fatalf("SignIn(%s) error = %v, want ErrUnverified", email, err)
		}
		if token != "" {
			t.Error("a token came with the error")
		}
	}
	if userCount(t, pool) != 0 || sessionCount(t, pool) != 0 {
		t.Error("an unverified sign-in left rows behind")
	}

	// A person with an account changes nothing by signing in unverified.
	_, user := mustSignIn(t, svc, verified("sub-known", "known@example.test"), t0, "")
	_, _, err := svc.SignIn(t.Context(), auth.Identity{Subject: "sub-known", Email: "changed@example.test"}, t0, "")
	if !errors.Is(err, auth.ErrUnverified) {
		t.Fatalf("SignIn error = %v, want ErrUnverified", err)
	}
	if n := count(t, pool, "SELECT count(*) FROM users WHERE id = $1 AND email = 'known@example.test'", int64(user.ID)); n != 1 {
		t.Error("an unverified sign-in changed the stored email")
	}
	if n := sessionCount(t, pool); n != 1 {
		t.Errorf("sessions = %d, want 1", n)
	}
}

func TestUnverifiedIsCheckedBeforeTheAllowlist(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	cfg := baseConfig()
	cfg.Allowlist = allowlist(t, "someone.else@example.test")
	svc := newService(t, pool, cfg)
	id := auth.Identity{Subject: "sub-1", Email: "outsider@example.test", EmailVerified: false}
	_, _, err := svc.SignIn(t.Context(), id, t0, "")
	if !errors.Is(err, auth.ErrUnverified) {
		t.Errorf("SignIn error = %v, want ErrUnverified", err)
	}
	if errors.Is(err, auth.ErrRestricted) {
		t.Error("the error is also ErrRestricted")
	}
}

func TestAllowlistDomainEntryExcludesSubdomains(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	cfg := baseConfig()
	cfg.Allowlist = allowlist(t, "*@corp.test")
	svc := newService(t, pool, cfg)
	if _, _, err := svc.SignIn(t.Context(), verified("sub-1", "a@corp.test"), t0, ""); err != nil {
		t.Errorf("an address at the domain: %v", err)
	}
	if _, _, err := svc.SignIn(t.Context(), verified("sub-2", "a@dept.corp.test"), t0, ""); !errors.Is(err, auth.ErrRestricted) {
		t.Errorf("an address at a subdomain: error = %v, want ErrRestricted", err)
	}
}

func TestAllowlistGatesSignUpOnly(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	cfg := baseConfig()
	cfg.Allowlist = allowlist(t, "alice@example.test, *@corp.test")
	svc := newService(t, pool, cfg)

	for _, email := range []string{"alice@example.test", "ALICE@example.test", "someone@corp.test"} {
		if _, _, err := svc.SignIn(t.Context(), verified("sub-"+email, email), t0, ""); err != nil {
			t.Errorf("SignIn(%s): %v", email, err)
		}
	}
	users, sessions := userCount(t, pool), sessionCount(t, pool)

	for _, email := range []string{"mallory@example.test", "alice@other.test", "alice@example.test.evil"} {
		token, _, err := svc.SignIn(t.Context(), verified("sub-"+email, email), t0, "")
		if !errors.Is(err, auth.ErrRestricted) {
			t.Errorf("SignIn(%s) error = %v, want ErrRestricted", email, err)
		}
		if token != "" {
			t.Errorf("SignIn(%s) returned a token", email)
		}
	}
	if userCount(t, pool) != users || sessionCount(t, pool) != sessions {
		t.Error("a restricted sign-in left rows behind")
	}
}

func TestExistingAccountSignsInWhateverTheAllowlistSays(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	open := newService(t, pool, baseConfig())
	cfg := baseConfig()
	cfg.Allowlist = allowlist(t, "nobody@example.test")
	closed := newService(t, pool, cfg)

	_, user := mustSignIn(t, open, verified("sub-1", "once@example.test"), t0, "")
	_, again := mustSignIn(t, closed, verified("sub-1", "once@example.test"), t0, "")
	if again.ID != user.ID {
		t.Error("another user came back")
	}
	// Even when the provider now reports an email the list does not allow.
	_, moved := mustSignIn(t, closed, verified("sub-1", "elsewhere@example.test"), t0, "")
	if moved.ID != user.ID || moved.Email != "elsewhere@example.test" {
		t.Errorf("got %+v, want the same user with the new email", moved)
	}
}

func TestDisplayName(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	svc := newService(t, pool, baseConfig())
	cases := []struct {
		name, email, providerName, want string
	}{
		{"the provider's name", "a@example.test", "Alice Smith", "Alice Smith"},
		{"spaces collapsed", "b@example.test", "Ann   Lee", "Ann Lee"},
		{"spaces at the ends removed", "g@example.test", "   Ann Lee  ", "Ann Lee"},
		{"only spaces uses the email's local part", "h.i@example.test", "     ", "h.i"},
		{"a space left at the end by the cut is removed", "j@example.test", strings.Repeat("a", 19) + " bbbbb", strings.Repeat("a", 19)},
		{"no name uses the email's local part", "bob.smith@example.test", "", "bob.smith"},
		{"local part is lower case", "Carol.Jones@Example.test", "", "carol.jones"},
		{"name of 20 characters", "c@example.test", strings.Repeat("n", 20), strings.Repeat("n", 20)},
		{"name of 21 characters is cut", "d@example.test", strings.Repeat("n", 21), strings.Repeat("n", 20)},
		{"long name is cut", "e@example.test", strings.Repeat("m", 40), strings.Repeat("m", 20)},
		{"characters, not bytes", "f@example.test", strings.Repeat("é", 25), strings.Repeat("é", 20)},
		{"long local part is cut", "abcdefghijklmnopqrstuvwxyz@example.test", "", "abcdefghijklmnopqrst"},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			id := auth.Identity{Subject: fmt.Sprintf("sub-%d", i), Email: tc.email, EmailVerified: true, Name: tc.providerName}
			_, user := mustSignIn(t, svc, id, t0, "")
			if user.DisplayName != tc.want {
				t.Errorf("DisplayName = %q, want %q", user.DisplayName, tc.want)
			}
		})
	}
}

func TestDisplayNameNeverChangesAfterSignUp(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	svc := newService(t, pool, baseConfig())

	id := auth.Identity{Subject: "sub-1", Email: "p@example.test", EmailVerified: true, Name: "First Name"}
	mustSignIn(t, svc, id, t0, "")
	id.Name = "Second Name"
	token, user := mustSignIn(t, svc, id, t0.Add(day), "")
	if user.DisplayName != "First Name" {
		t.Errorf("DisplayName after a later sign-in = %q, want First Name", user.DisplayName)
	}
	got, err := svc.Authenticate(t.Context(), token, t0.Add(day))
	if err != nil {
		t.Fatal(err)
	}
	if got.DisplayName != "First Name" {
		t.Errorf("stored DisplayName = %q, want First Name", got.DisplayName)
	}
}

func adminConfig(t testing.TB, allowed string) auth.Config {
	cfg := baseConfig()
	cfg.AdminEmail = adminEmail
	cfg.Allowlist = allowlist(t, allowed)
	return cfg
}

func TestBootstrapAdmin(t *testing.T) {
	t.Parallel()
	t.Run("a new account becomes admin whatever the allowlist says", func(t *testing.T) {
		t.Parallel()
		pool := testdb.New(t)
		svc := newService(t, pool, adminConfig(t, "someone@example.test"))
		token, user := mustSignIn(t, svc, verified("sub-admin", "  ADMIN@Example.test "), t0, "")
		if !user.Admin {
			t.Fatal("SignIn did not return an admin")
		}
		got, err := svc.Authenticate(t.Context(), token, t0)
		if err != nil || !got.Admin {
			t.Errorf("Authenticate = %+v, %v, want an admin", got, err)
		}
		if n := adminCount(t, pool); n != 1 {
			t.Errorf("admins = %d, want 1", n)
		}
	})
	t.Run("an existing account becomes admin", func(t *testing.T) {
		t.Parallel()
		pool := testdb.New(t)
		plain := newService(t, pool, baseConfig())
		_, user := mustSignIn(t, plain, verified("sub-1", "other@example.test"), t0, "")
		if user.Admin {
			t.Fatal("not an admin yet")
		}
		svc := newService(t, pool, adminConfig(t, ""))
		// Their email at the provider is now the admin's.
		_, again := mustSignIn(t, svc, verified("sub-1", adminEmail), t0.Add(day), "")
		if again.ID != user.ID || !again.Admin {
			t.Errorf("got %+v, want user %d as admin", again, user.ID)
		}
		if n := adminCount(t, pool); n != 1 {
			t.Errorf("admins = %d, want 1", n)
		}
	})
	t.Run("another email does not", func(t *testing.T) {
		t.Parallel()
		pool := testdb.New(t)
		svc := newService(t, pool, adminConfig(t, ""))
		_, user := mustSignIn(t, svc, verified("sub-1", "other@example.test"), t0, "")
		if user.Admin || adminCount(t, pool) != 0 {
			t.Error("someone else became admin")
		}
	})
	t.Run("no admin email set means nobody", func(t *testing.T) {
		t.Parallel()
		pool := testdb.New(t)
		svc := newService(t, pool, baseConfig())
		_, user := mustSignIn(t, svc, verified("sub-1", adminEmail), t0, "")
		if user.Admin {
			t.Error("became admin without ADMIN_EMAIL")
		}
	})
	t.Run("does nothing once an admin exists", func(t *testing.T) {
		t.Parallel()
		pool := testdb.New(t)
		svc := newService(t, pool, adminConfig(t, "someone@example.test"))
		mustSignIn(t, svc, verified("sub-first", adminEmail), t0, "")

		// A second person with the admin email: not admin, and the allowlist
		// applies to them as to anyone.
		_, _, err := svc.SignIn(t.Context(), verified("sub-second", adminEmail), t0, "")
		if !errors.Is(err, auth.ErrRestricted) {
			t.Errorf("second admin-email sign-up error = %v, want ErrRestricted", err)
		}
		open := newService(t, pool, adminConfig(t, ""))
		_, second := mustSignIn(t, open, verified("sub-second", adminEmail), t0, "")
		if second.Admin {
			t.Error("a second person became admin")
		}
		// A person with an account whose email becomes the admin's.
		mustSignIn(t, open, verified("sub-third", "third@example.test"), t0, "")
		_, third := mustSignIn(t, open, verified("sub-third", adminEmail), t0, "")
		if third.Admin {
			t.Error("an existing account became admin while an admin exists")
		}
		if n := adminCount(t, pool); n != 1 {
			t.Errorf("admins = %d, want 1", n)
		}
	})
	t.Run("the first admin stays admin on signing in again", func(t *testing.T) {
		t.Parallel()
		pool := testdb.New(t)
		svc := newService(t, pool, adminConfig(t, ""))
		mustSignIn(t, svc, verified("sub-first", adminEmail), t0, "")
		_, again := mustSignIn(t, svc, verified("sub-first", adminEmail), t0.Add(day), "")
		if !again.Admin {
			t.Error("the admin lost the role on signing in again")
		}
	})
	t.Run("takes effect again when no admin is left", func(t *testing.T) {
		t.Parallel()
		pool := testdb.New(t)
		svc := newService(t, pool, adminConfig(t, "someone@example.test"))
		_, first := mustSignIn(t, svc, verified("sub-first", adminEmail), t0, "")
		if _, err := pool.Exec(t.Context(), "UPDATE users SET is_admin = false WHERE id = $1", int64(first.ID)); err != nil {
			t.Fatal(err)
		}
		if n := adminCount(t, pool); n != 0 {
			t.Fatalf("admins = %d after removing the last", n)
		}
		// A new person with the admin email, though the allowlist excludes them.
		_, second := mustSignIn(t, svc, verified("sub-second", adminEmail), t0.Add(day), "")
		if !second.Admin {
			t.Error("the setting did not take effect again")
		}
		if n := adminCount(t, pool); n != 1 {
			t.Errorf("admins = %d, want 1", n)
		}
	})
}

func TestSessionIdleLifetime(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	svc := newService(t, pool, baseConfig())

	token, user := mustSignIn(t, svc, verified("sub-1", "a@example.test"), t0, "")
	if got, err := svc.Authenticate(t.Context(), token, t0.Add(auth.IdleLifetime-time.Second)); err != nil || got.ID != user.ID {
		t.Fatalf("just inside the idle lifetime: %+v, %v", got, err)
	}
	// That call recorded a use, so the session is now good for a full idle
	// lifetime from it. A fresh session shows the boundary on its own.
	token2, _ := mustSignIn(t, svc, verified("sub-2", "b@example.test"), t0, "")
	if _, err := svc.Authenticate(t.Context(), token2, t0.Add(auth.IdleLifetime)); !errors.Is(err, auth.ErrSignedOut) {
		t.Errorf("exactly 14 days after last use: error = %v, want ErrSignedOut", err)
	}
	if _, err := svc.Authenticate(t.Context(), token2, t0.Add(auth.IdleLifetime+time.Hour)); !errors.Is(err, auth.ErrSignedOut) {
		t.Errorf("after 14 days: error = %v, want ErrSignedOut", err)
	}
}

func TestSessionSlidesWithUse(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	svc := newService(t, pool, baseConfig())
	token, _ := mustSignIn(t, svc, verified("sub-1", "a@example.test"), t0, "")

	// Used every 13 days, the session outlives the idle lifetime many times.
	for step := 1; step <= 3; step++ {
		at := t0.Add(time.Duration(step) * 13 * day)
		if _, err := svc.Authenticate(t.Context(), token, at); err != nil {
			t.Fatalf("day %d: %v", step*13, err)
		}
	}
	// Day 39 was the last use.
	if _, err := svc.Authenticate(t.Context(), token, t0.Add(39*day+auth.IdleLifetime)); !errors.Is(err, auth.ErrSignedOut) {
		t.Errorf("14 days after the last use: error = %v, want ErrSignedOut", err)
	}
}

func TestSessionAbsoluteLifetime(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	svc := newService(t, pool, baseConfig())
	token, _ := mustSignIn(t, svc, verified("sub-1", "a@example.test"), t0, "")

	for step := 1; step <= 6; step++ {
		if _, err := svc.Authenticate(t.Context(), token, t0.Add(time.Duration(step)*13*day)); err != nil {
			t.Fatalf("day %d: %v", step*13, err)
		}
	}
	if _, err := svc.Authenticate(t.Context(), token, t0.Add(89*day)); err != nil {
		t.Fatalf("day 89: %v", err)
	}
	if _, err := svc.Authenticate(t.Context(), token, t0.Add(auth.AbsoluteLifetime-time.Second)); err != nil {
		t.Fatalf("just inside 90 days: %v", err)
	}
	// Used a moment ago, yet 90 days old.
	if _, err := svc.Authenticate(t.Context(), token, t0.Add(auth.AbsoluteLifetime)); !errors.Is(err, auth.ErrSignedOut) {
		t.Errorf("exactly 90 days after the start: error = %v, want ErrSignedOut", err)
	}
	if _, err := svc.Authenticate(t.Context(), token, t0.Add(auth.AbsoluteLifetime+time.Hour)); !errors.Is(err, auth.ErrSignedOut) {
		t.Errorf("after 90 days: error = %v, want ErrSignedOut", err)
	}
}

func TestSessionUseIsRecordedHourly(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	svc := newService(t, pool, baseConfig())
	token, _ := mustSignIn(t, svc, verified("sub-1", "a@example.test"), t0, "")

	lastSeen := func() time.Time {
		t.Helper()
		s, err := storedSession(t, pool, token)
		if err != nil {
			t.Fatal(err)
		}
		return s.LastSeenAt
	}
	use := func(at time.Time) {
		t.Helper()
		if _, err := svc.Authenticate(t.Context(), token, at); err != nil {
			t.Fatalf("Authenticate at %v: %v", at, err)
		}
	}
	if got := lastSeen(); !got.Equal(t0) {
		t.Fatalf("a new session was last seen at %v, want %v", got, t0)
	}
	use(t0.Add(10 * time.Minute))
	use(t0.Add(59 * time.Minute))
	if got := lastSeen(); !got.Equal(t0) {
		t.Errorf("use within the hour was recorded: last seen %v", got)
	}
	use(t0.Add(61 * time.Minute))
	if got := lastSeen(); !got.Equal(t0.Add(61 * time.Minute)) {
		t.Errorf("use after the hour: last seen %v, want %v", got, t0.Add(61*time.Minute))
	}
	use(t0.Add(90 * time.Minute))
	if got := lastSeen(); !got.Equal(t0.Add(61 * time.Minute)) {
		t.Errorf("use within the hour after a recording was recorded: last seen %v", got)
	}
	use(t0.Add(130 * time.Minute))
	if got := lastSeen(); !got.Equal(t0.Add(130 * time.Minute)) {
		t.Errorf("last seen %v, want %v", got, t0.Add(130*time.Minute))
	}
}

func TestAuthenticateSignedOut(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	svc := newService(t, pool, baseConfig())
	mustSignIn(t, svc, verified("sub-1", "a@example.test"), t0, "")

	for name, token := range map[string]string{"empty": "", "unknown": "not-a-session-token", "a hash is not a token": strings.Repeat("0", 64)} {
		user, err := svc.Authenticate(t.Context(), token, t0)
		if !errors.Is(err, auth.ErrSignedOut) {
			t.Errorf("%s: error = %v, want ErrSignedOut", name, err)
		}
		if user != (storage.User{}) {
			t.Errorf("%s: user %+v came with the error", name, user)
		}
	}
}

func TestAuthenticateDatabaseDownIsNotSignedOut(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	svc := newService(t, pool, baseConfig())
	token, _ := mustSignIn(t, svc, verified("sub-1", "a@example.test"), t0, "")

	pool.Close()
	_, err := svc.Authenticate(t.Context(), token, t0)
	if err == nil {
		t.Fatal("Authenticate succeeded with the database closed")
	}
	if errors.Is(err, auth.ErrSignedOut) {
		t.Error("an unreachable database was answered as signed out")
	}
}

func TestSignInReplacesTheSessionHeld(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	svc := newService(t, pool, baseConfig())

	old, _ := mustSignIn(t, svc, verified("sub-1", "a@example.test"), t0, "")
	other, _ := mustSignIn(t, svc, verified("sub-2", "b@example.test"), t0, "")
	fresh, _ := mustSignIn(t, svc, verified("sub-1", "a@example.test"), t0.Add(time.Hour), old)

	if _, err := svc.Authenticate(t.Context(), old, t0.Add(time.Hour)); !errors.Is(err, auth.ErrSignedOut) {
		t.Errorf("the replaced session: error = %v, want ErrSignedOut", err)
	}
	if _, err := svc.Authenticate(t.Context(), fresh, t0.Add(time.Hour)); err != nil {
		t.Errorf("the new session: %v", err)
	}
	if _, err := svc.Authenticate(t.Context(), other, t0.Add(time.Hour)); err != nil {
		t.Errorf("an unrelated session: %v", err)
	}
	if n := sessionCount(t, pool); n != 2 {
		t.Errorf("sessions = %d, want 2", n)
	}

	// A token that is not a session is no error.
	if _, _, err := svc.SignIn(t.Context(), verified("sub-1", "a@example.test"), t0.Add(2*time.Hour), "no-such-session"); err != nil {
		t.Errorf("replacing an unknown session: %v", err)
	}
}

func TestSignInRemovesEndedSessions(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	svc := newService(t, pool, baseConfig())

	a, _ := mustSignIn(t, svc, verified("sub-a", "a@example.test"), t0, "")
	b, _ := mustSignIn(t, svc, verified("sub-b", "b@example.test"), t0.Add(10*day), "")
	// Nothing has ended yet.
	if _, err := storedSession(t, pool, a); err != nil {
		t.Errorf("a live session was removed: %v", err)
	}
	// 20 days on, a was last used 20 days ago and b 10 days ago.
	mustSignIn(t, svc, verified("sub-c", "c@example.test"), t0.Add(20*day), "")
	if _, err := storedSession(t, pool, a); !errors.Is(err, storage.ErrNoSession) {
		t.Errorf("an idle-ended session was kept: %v", err)
	}
	if _, err := storedSession(t, pool, b); err != nil {
		t.Errorf("a live session was removed: %v", err)
	}
	if n := sessionCount(t, pool); n != 2 {
		t.Errorf("sessions = %d, want 2", n)
	}
}

func TestSignInRemovesSessionsPastTheAbsoluteLifetime(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	svc := newService(t, pool, baseConfig())

	a, _ := mustSignIn(t, svc, verified("sub-a", "a@example.test"), t0, "")
	// Used every 13 days, so idle never ends it.
	for step := 1; step <= 6; step++ {
		if _, err := svc.Authenticate(t.Context(), a, t0.Add(time.Duration(step)*13*day)); err != nil {
			t.Fatalf("day %d: %v", step*13, err)
		}
	}
	// Day 91: last used on day 78, 13 days earlier, yet 90 days have passed.
	mustSignIn(t, svc, verified("sub-b", "b@example.test"), t0.Add(91*day), "")
	if _, err := storedSession(t, pool, a); !errors.Is(err, storage.ErrNoSession) {
		t.Errorf("a session past its absolute lifetime was kept: %v", err)
	}
}

func TestSignOut(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	svc := newService(t, pool, baseConfig())

	a, _ := mustSignIn(t, svc, verified("sub-1", "a@example.test"), t0, "")
	b, _ := mustSignIn(t, svc, verified("sub-1", "a@example.test"), t0, "")
	if err := svc.SignOut(t.Context(), a); err != nil {
		t.Fatalf("SignOut: %v", err)
	}
	if _, err := svc.Authenticate(t.Context(), a, t0); !errors.Is(err, auth.ErrSignedOut) {
		t.Errorf("after sign-out: error = %v, want ErrSignedOut", err)
	}
	if _, err := svc.Authenticate(t.Context(), b, t0); err != nil {
		t.Errorf("another session of the user: %v", err)
	}
	if n := userCount(t, pool); n != 1 {
		t.Errorf("users = %d, want 1: signing out removes no account", n)
	}
	for _, token := range []string{a, "never-existed", ""} {
		if err := svc.SignOut(t.Context(), token); err != nil {
			t.Errorf("SignOut(%q): %v", token, err)
		}
	}
	if n := sessionCount(t, pool); n != 1 {
		t.Errorf("sessions = %d, want 1", n)
	}
}

// release lets every goroutine started with run begin together, then waits.
type release struct {
	wg    sync.WaitGroup
	start chan struct{}
}

func newRelease() *release { return &release{start: make(chan struct{})} }

func (r *release) run(f func()) {
	r.wg.Go(func() {
		<-r.start
		f()
	})
}

func (r *release) wait() {
	close(r.start)
	r.wg.Wait()
}

func TestSimultaneousFirstSignInsOfOneIdentity(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	svc := newService(t, pool, baseConfig())

	for round := range 15 {
		id := auth.Identity{
			Subject: fmt.Sprintf("sub-%d", round), Email: fmt.Sprintf("p%d@example.test", round),
			EmailVerified: true, Name: "Racer",
		}
		var tokens [2]string
		var users [2]storage.User
		var errs [2]error
		r := newRelease()
		for i := range 2 {
			r.run(func() {
				tokens[i], users[i], errs[i] = svc.SignIn(t.Context(), id, t0, "")
			})
		}
		r.wait()
		for i := range errs {
			if errs[i] != nil {
				t.Fatalf("round %d: sign-in %d: %v", round, i, errs[i])
			}
		}
		if users[0].ID != users[1].ID {
			t.Fatalf("round %d: two users, %d and %d", round, users[0].ID, users[1].ID)
		}
		if tokens[0] == tokens[1] {
			t.Fatalf("round %d: one token for two sign-ins", round)
		}
		for i := range tokens {
			if _, err := svc.Authenticate(t.Context(), tokens[i], t0); err != nil {
				t.Fatalf("round %d: session %d: %v", round, i, err)
			}
		}
		if n := count(t, pool, "SELECT count(*) FROM users WHERE subject = $1", id.Subject); n != 1 {
			t.Fatalf("round %d: %d users for the subject, want 1", round, n)
		}
	}
}

func TestSimultaneousBootstrapAdminSignIns(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	// Two instances: two services, each with a pool of its own.
	other, err := pgxpool.New(t.Context(), pool.Config().ConnString())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(other.Close)
	services := [2]*auth.Service{
		newService(t, pool, adminConfig(t, "")),
		newService(t, other, adminConfig(t, "")),
	}

	for round := range 20 {
		if _, err := pool.Exec(t.Context(), "UPDATE users SET is_admin = false"); err != nil {
			t.Fatal(err)
		}
		var users [2]storage.User
		var errs [2]error
		r := newRelease()
		for i := range 2 {
			id := verified(fmt.Sprintf("sub-%d-%d", round, i), adminEmail)
			r.run(func() {
				_, users[i], errs[i] = services[i].SignIn(t.Context(), id, t0, "")
			})
		}
		r.wait()
		for i := range errs {
			if errs[i] != nil {
				t.Fatalf("round %d: sign-in %d: %v", round, i, errs[i])
			}
		}
		if n := adminCount(t, pool); n != 1 {
			t.Fatalf("round %d: %d admins, want exactly 1", round, n)
		}
		if users[0].Admin == users[1].Admin {
			t.Fatalf("round %d: the two sign-ins report admin = %v and %v", round, users[0].Admin, users[1].Admin)
		}
	}
}
