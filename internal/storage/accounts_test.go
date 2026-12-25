//go:build integration

package storage_test

import (
	"crypto/sha256"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/storage"
	"github.com/robpatriot/nommie/internal/testdb"
)

var base = time.Date(2030, 3, 1, 9, 0, 0, 0, time.UTC)

func hashOf(s string) [storage.TokenHashSize]byte { return sha256.Sum256([]byte(s)) }

func makeUser(t *testing.T, tx pgx.Tx, subject string) storage.User {
	t.Helper()
	user, err := storage.CreateUser(t.Context(), tx, storage.NewUser{
		Subject: subject, Email: subject + "@example.test", DisplayName: "User " + subject,
	})
	if err != nil {
		t.Fatalf("CreateUser(%s): %v", subject, err)
	}
	return user
}

func TestCreateAndFindUser(t *testing.T) {
	tx := testdb.Tx(t)
	created := makeUser(t, tx, "sub-1")
	if created.ID == 0 || created.Admin || created.Email != "sub-1@example.test" || created.DisplayName != "User sub-1" {
		t.Errorf("CreateUser = %+v", created)
	}
	found, err := storage.UserBySubject(t.Context(), tx, "sub-1")
	if err != nil {
		t.Fatalf("UserBySubject: %v", err)
	}
	if found != created {
		t.Errorf("UserBySubject = %+v, want %+v", found, created)
	}
	if _, err := storage.UserBySubject(t.Context(), tx, "no-such-subject"); !errors.Is(err, storage.ErrNoUser) {
		t.Errorf("UserBySubject(unknown) error = %v, want ErrNoUser", err)
	}
}

func TestCreateUserTwiceKeepsOneUser(t *testing.T) {
	tx := testdb.Tx(t)
	first := makeUser(t, tx, "sub-1")
	second, err := storage.CreateUser(t.Context(), tx, storage.NewUser{
		Subject: "sub-1", Email: "newer@example.test", DisplayName: "Another Name",
	})
	if err != nil {
		t.Fatalf("CreateUser again: %v", err)
	}
	if second.ID != first.ID {
		t.Errorf("ids %d then %d, want the same user", first.ID, second.ID)
	}
	if second.Email != "newer@example.test" {
		t.Errorf("Email = %q, want it brought up to date", second.Email)
	}
	if second.DisplayName != first.DisplayName {
		t.Errorf("DisplayName = %q, want it unchanged (%q)", second.DisplayName, first.DisplayName)
	}
	if n := queryInt(t, tx, "SELECT count(*) FROM users WHERE subject = 'sub-1'"); n != 1 {
		t.Errorf("%d users with the subject, want 1", n)
	}
}

func TestUserConstraints(t *testing.T) {
	cases := []struct {
		name string
		user storage.NewUser
		ok   bool
	}{
		{"valid", storage.NewUser{Subject: "s", Email: "a@example.test", DisplayName: "A"}, true},
		{"display name of 20", storage.NewUser{Subject: "s", Email: "a@example.test", DisplayName: strings.Repeat("n", 20)}, true},
		{"display name of 20 characters, more bytes", storage.NewUser{Subject: "s", Email: "a@example.test", DisplayName: strings.Repeat("é", 20)}, true},
		{"empty subject", storage.NewUser{Subject: "", Email: "a@example.test", DisplayName: "A"}, false},
		{"empty email", storage.NewUser{Subject: "s", Email: "", DisplayName: "A"}, false},
		{"empty display name", storage.NewUser{Subject: "s", Email: "a@example.test", DisplayName: ""}, false},
		{"display name of 21", storage.NewUser{Subject: "s", Email: "a@example.test", DisplayName: strings.Repeat("n", 21)}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tx := testdb.Tx(t)
			_, err := storage.CreateUser(t.Context(), tx, tc.user)
			if tc.ok && err != nil {
				t.Errorf("CreateUser: %v", err)
			}
			if !tc.ok && err == nil {
				t.Error("CreateUser succeeded, want the schema to refuse it")
			}
		})
	}
}

func TestSetUserEmail(t *testing.T) {
	tx := testdb.Tx(t)
	user := makeUser(t, tx, "sub-1")
	if err := storage.SetUserEmail(t.Context(), tx, user.ID, "moved@example.test"); err != nil {
		t.Fatalf("SetUserEmail: %v", err)
	}
	found, err := storage.UserBySubject(t.Context(), tx, "sub-1")
	if err != nil {
		t.Fatal(err)
	}
	if found.Email != "moved@example.test" || found.DisplayName != user.DisplayName || found.Admin {
		t.Errorf("after SetUserEmail: %+v", found)
	}
}

func TestSetUserAdmin(t *testing.T) {
	tx := testdb.Tx(t)
	user := makeUser(t, tx, "sub-1")
	other := makeUser(t, tx, "sub-2")
	if err := storage.SetUserAdmin(t.Context(), tx, user.ID, true); err != nil {
		t.Fatalf("SetUserAdmin: %v", err)
	}
	if exists, err := storage.AdminExists(t.Context(), tx); err != nil || !exists {
		t.Errorf("AdminExists = %v, %v after granting, want true", exists, err)
	}
	found, _ := storage.UserBySubject(t.Context(), tx, "sub-1")
	if !found.Admin {
		t.Error("the user is not an admin")
	}
	if got, _ := storage.UserBySubject(t.Context(), tx, "sub-2"); got.Admin {
		t.Error("another user became an admin")
	}
	if err := storage.SetUserAdmin(t.Context(), tx, user.ID, false); err != nil {
		t.Fatalf("SetUserAdmin(false): %v", err)
	}
	if n := queryInt(t, tx, "SELECT count(*) FROM users WHERE is_admin AND id = $1", int64(user.ID)); n != 0 {
		t.Error("the user is still an admin")
	}
	_ = other
}

func TestSetUserAdminOfNoUser(t *testing.T) {
	tx := testdb.Tx(t)
	err := storage.SetUserAdmin(t.Context(), tx, engine.PlayerID(987654321), true)
	if !errors.Is(err, storage.ErrNoUser) {
		t.Errorf("SetUserAdmin(unknown) error = %v, want ErrNoUser", err)
	}
}

func TestAdminExistsOnAnEmptyDatabase(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	err := pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
		if err := storage.LockAdmins(t.Context(), tx); err != nil {
			return err
		}
		exists, err := storage.AdminExists(t.Context(), tx)
		if err != nil {
			return err
		}
		if exists {
			t.Error("AdminExists = true with no users")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestCreateAndFindSession(t *testing.T) {
	tx := testdb.Tx(t)
	user := makeUser(t, tx, "sub-1")
	expires := base.Add(90 * 24 * time.Hour)
	if err := storage.CreateSession(t.Context(), tx, hashOf("tok"), user.ID, base, expires); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	s, err := storage.SessionByTokenHash(t.Context(), tx, hashOf("tok"))
	if err != nil {
		t.Fatalf("SessionByTokenHash: %v", err)
	}
	if s.User != user {
		t.Errorf("User = %+v, want %+v", s.User, user)
	}
	if !s.CreatedAt.Equal(base) || !s.LastSeenAt.Equal(base) || !s.ExpiresAt.Equal(expires) {
		t.Errorf("times = %v, %v, %v; want %v, %v, %v", s.CreatedAt, s.LastSeenAt, s.ExpiresAt, base, base, expires)
	}
	if _, err := storage.SessionByTokenHash(t.Context(), tx, hashOf("other")); !errors.Is(err, storage.ErrNoSession) {
		t.Errorf("SessionByTokenHash(unknown) error = %v, want ErrNoSession", err)
	}
}

func TestSessionByTokenHashDoesNotJudgeEnd(t *testing.T) {
	tx := testdb.Tx(t)
	user := makeUser(t, tx, "sub-1")
	if err := storage.CreateSession(t.Context(), tx, hashOf("tok"), user.ID, base.Add(-200*24*time.Hour), base.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := storage.SessionByTokenHash(t.Context(), tx, hashOf("tok")); err != nil {
		t.Errorf("an expired session is not found: %v", err)
	}
}

func TestSessionConstraints(t *testing.T) {
	t.Run("one row for a token hash", func(t *testing.T) {
		tx := testdb.Tx(t)
		user := makeUser(t, tx, "sub-1")
		if err := storage.CreateSession(t.Context(), tx, hashOf("tok"), user.ID, base, base.Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
		savepoint, err := tx.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = savepoint.Rollback(t.Context()) }()
		if err := storage.CreateSession(t.Context(), savepoint, hashOf("tok"), user.ID, base, base.Add(time.Hour)); err == nil {
			t.Error("a second session with the same token hash was stored")
		}
	})
	t.Run("the user must exist", func(t *testing.T) {
		tx := testdb.Tx(t)
		if err := storage.CreateSession(t.Context(), tx, hashOf("tok"), engine.PlayerID(987654321), base, base.Add(time.Hour)); err == nil {
			t.Error("a session of no user was stored")
		}
	})
	t.Run("the hash is 32 bytes", func(t *testing.T) {
		tx := testdb.Tx(t)
		user := makeUser(t, tx, "sub-1")
		_, err := tx.Exec(t.Context(),
			"INSERT INTO sessions (token_hash, user_id, created_at, last_seen_at, expires_at) VALUES ($1, $2, now(), now(), now())",
			make([]byte, 31), int64(user.ID))
		if err == nil {
			t.Error("a session with a 31-byte hash was stored")
		}
	})
}

func TestDeletingAUserEndsTheirSessions(t *testing.T) {
	tx := testdb.Tx(t)
	user := makeUser(t, tx, "sub-1")
	keep := makeUser(t, tx, "sub-2")
	if err := storage.CreateSession(t.Context(), tx, hashOf("a"), user.ID, base, base.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := storage.CreateSession(t.Context(), tx, hashOf("b"), keep.ID, base, base.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(t.Context(), "DELETE FROM users WHERE id = $1", int64(user.ID)); err != nil {
		t.Fatal(err)
	}
	if _, err := storage.SessionByTokenHash(t.Context(), tx, hashOf("a")); !errors.Is(err, storage.ErrNoSession) {
		t.Errorf("the deleted user's session: error = %v, want ErrNoSession", err)
	}
	if _, err := storage.SessionByTokenHash(t.Context(), tx, hashOf("b")); err != nil {
		t.Errorf("another user's session: %v", err)
	}
}

func TestTouchSession(t *testing.T) {
	tx := testdb.Tx(t)
	user := makeUser(t, tx, "sub-1")
	if err := storage.CreateSession(t.Context(), tx, hashOf("tok"), user.ID, base, base.Add(24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	lastSeen := func() time.Time {
		s, err := storage.SessionByTokenHash(t.Context(), tx, hashOf("tok"))
		if err != nil {
			t.Fatal(err)
		}
		return s.LastSeenAt
	}
	later := base.Add(2 * time.Hour)
	if err := storage.TouchSession(t.Context(), tx, hashOf("tok"), later); err != nil {
		t.Fatal(err)
	}
	if got := lastSeen(); !got.Equal(later) {
		t.Errorf("LastSeenAt = %v, want %v", got, later)
	}
	if err := storage.TouchSession(t.Context(), tx, hashOf("tok"), base.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got := lastSeen(); !got.Equal(later) {
		t.Errorf("an earlier touch moved LastSeenAt back to %v, want %v", got, later)
	}
	s, _ := storage.SessionByTokenHash(t.Context(), tx, hashOf("tok"))
	if !s.CreatedAt.Equal(base) || !s.ExpiresAt.Equal(base.Add(24*time.Hour)) {
		t.Errorf("touching changed CreatedAt or ExpiresAt: %+v", s)
	}
	if err := storage.TouchSession(t.Context(), tx, hashOf("no-such"), later); err != nil {
		t.Errorf("TouchSession(unknown): %v", err)
	}
}

func TestDeleteSession(t *testing.T) {
	tx := testdb.Tx(t)
	user := makeUser(t, tx, "sub-1")
	for _, tok := range []string{"a", "b"} {
		if err := storage.CreateSession(t.Context(), tx, hashOf(tok), user.ID, base, base.Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := storage.DeleteSession(t.Context(), tx, hashOf("a")); err != nil {
		t.Fatal(err)
	}
	if _, err := storage.SessionByTokenHash(t.Context(), tx, hashOf("a")); !errors.Is(err, storage.ErrNoSession) {
		t.Errorf("deleted session: error = %v, want ErrNoSession", err)
	}
	if _, err := storage.SessionByTokenHash(t.Context(), tx, hashOf("b")); err != nil {
		t.Errorf("another session: %v", err)
	}
	if _, _, err := storage.DeleteSession(t.Context(), tx, hashOf("a")); err != nil {
		t.Errorf("deleting a session that does not exist: %v", err)
	}
	if n := queryInt(t, tx, "SELECT count(*) FROM users"); n != 1 {
		t.Errorf("users = %d, want 1", n)
	}
}

func TestDeleteEndedSessions(t *testing.T) {
	tx := testdb.Tx(t)
	user := makeUser(t, tx, "sub-1")
	now := base
	unusedSince := base.Add(-14 * 24 * time.Hour)
	add := func(token string, lastSeen, expires time.Time) {
		t.Helper()
		if err := storage.CreateSession(t.Context(), tx, hashOf(token), user.ID, base.Add(-80*24*time.Hour), expires); err != nil {
			t.Fatal(err)
		}
		if err := storage.TouchSession(t.Context(), tx, hashOf(token), lastSeen); err != nil {
			t.Fatal(err)
		}
	}
	recent := now.Add(-time.Hour)
	later := now.Add(24 * time.Hour)
	add("live", recent, later)
	add("expired", recent, now.Add(-time.Second))
	add("expires exactly now", recent, now)
	add("idle", unusedSince.Add(-time.Second), later)
	add("idle exactly", unusedSince, later)
	add("idle just inside", unusedSince.Add(time.Second), later)
	add("expires just ahead", recent, now.Add(time.Second))

	if err := storage.DeleteEndedSessions(t.Context(), tx, now, unusedSince); err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{
		"live": true, "expired": false, "expires exactly now": false,
		"idle": false, "idle exactly": false, "idle just inside": true, "expires just ahead": true,
	}
	for token, kept := range want {
		_, err := storage.SessionByTokenHash(t.Context(), tx, hashOf(token))
		if kept && err != nil {
			t.Errorf("%q was removed: %v", token, err)
		}
		if !kept && !errors.Is(err, storage.ErrNoSession) {
			t.Errorf("%q was kept (error %v)", token, err)
		}
	}
}
