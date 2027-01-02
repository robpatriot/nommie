//go:build integration

package storage_test

import (
	"crypto/sha256"
	"errors"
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

func TestATokenHashHasOneSession(t *testing.T) {
	tx := testdb.Tx(t)
	user := makeUser(t, tx, "sub-1")
	makeSession(t, tx, "tok", user.ID, base, base.Add(time.Hour))
	if err := storage.CreateSession(t.Context(), tx, hashOf("tok"), user.ID, base, base.Add(time.Hour)); err == nil {
		t.Error("a second session with the same token hash was stored")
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

func TestAUserIsStoredAndChanged(t *testing.T) {
	tx := testdb.Tx(t)
	user, other := makeUser(t, tx, "sub-1"), makeUser(t, tx, "sub-2")
	if user.ID == 0 || user.Admin || user.Email != "sub-1@example.test" || user.DisplayName != "User sub-1" {
		t.Errorf("CreateUser = %+v", user)
	}
	requireStored := func(want storage.User) {
		t.Helper()
		for _, u := range []struct {
			subject string
			want    storage.User
		}{{"sub-1", want}, {"sub-2", other}} {
			if got, err := storage.UserBySubject(t.Context(), tx, u.subject); err != nil || got != u.want {
				t.Errorf("UserBySubject(%s) = %+v, %v; want %+v", u.subject, got, err, u.want)
			}
		}
	}
	requireStored(user)

	// The same subject again brings the email up to date and keeps the name.
	again, err := storage.CreateUser(t.Context(), tx, storage.NewUser{
		Subject: "sub-1", Email: "newer@example.test", DisplayName: "Another Name",
	})
	user.Email = "newer@example.test"
	if err != nil || again != user {
		t.Errorf("CreateUser again = %+v, %v; want %+v", again, err, user)
	}
	requireStored(user)

	user.Email = "moved@example.test"
	if err := storage.SetUserEmail(t.Context(), tx, user.ID, user.Email); err != nil {
		t.Fatalf("SetUserEmail: %v", err)
	}
	requireStored(user)

	for _, admin := range []bool{true, false} {
		user.Admin = admin
		if err := storage.SetUserAdmin(t.Context(), tx, user.ID, admin); err != nil {
			t.Fatalf("SetUserAdmin(%v): %v", admin, err)
		}
		requireStored(user)
		if exists, err := storage.AdminExists(t.Context(), tx); err != nil || exists != admin {
			t.Errorf("AdminExists = %v, %v; want %v", exists, err, admin)
		}
	}

	if _, err := storage.UserBySubject(t.Context(), tx, "no-such-subject"); !errors.Is(err, storage.ErrNoUser) {
		t.Errorf("UserBySubject(unknown) error = %v, want ErrNoUser", err)
	}
	if err := storage.SetUserAdmin(t.Context(), tx, engine.PlayerID(987654321), true); !errors.Is(err, storage.ErrNoUser) {
		t.Errorf("SetUserAdmin(unknown) error = %v, want ErrNoUser", err)
	}
}

func TestASessionIsStoredAndTouched(t *testing.T) {
	tx := testdb.Tx(t)
	user := makeUser(t, tx, "sub-1")
	expires := base.Add(24 * time.Hour)
	makeSession(t, tx, "tok", user.ID, base, expires)
	makeSession(t, tx, "other", user.ID, base, expires)
	requireSeen := func(token string, lastSeen time.Time) {
		t.Helper()
		s, err := storage.SessionByTokenHash(t.Context(), tx, hashOf(token))
		if err != nil {
			t.Fatalf("SessionByTokenHash(%s): %v", token, err)
		}
		if s.User != user || !s.CreatedAt.Equal(base) || !s.LastSeenAt.Equal(lastSeen) || !s.ExpiresAt.Equal(expires) {
			t.Errorf("session %s = %+v, want user %+v and times %v, %v, %v", token, s, user, base, lastSeen, expires)
		}
	}
	requireSeen("tok", base)

	later := base.Add(2 * time.Hour)
	// An earlier use than the latest recorded does not move it back.
	for _, at := range []time.Time{later, base.Add(time.Hour)} {
		if err := storage.TouchSession(t.Context(), tx, hashOf("tok"), at); err != nil {
			t.Fatal(err)
		}
		requireSeen("tok", later)
	}
	requireSeen("other", base)

	if _, err := storage.SessionByTokenHash(t.Context(), tx, hashOf("unknown")); !errors.Is(err, storage.ErrNoSession) {
		t.Errorf("SessionByTokenHash(unknown) error = %v, want ErrNoSession", err)
	}
}
