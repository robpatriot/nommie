//go:build integration

package storage_test

import (
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/storage"
	"github.com/robpatriot/nommie/internal/testdb"
)

func makeSession(t *testing.T, tx pgx.Tx, token string, user engine.PlayerID, lastSeen, expires time.Time) {
	t.Helper()
	if err := storage.CreateSession(t.Context(), tx, hashOf(token), user, lastSeen, expires); err != nil {
		t.Fatalf("CreateSession(%s): %v", token, err)
	}
}

func requireSessions(t *testing.T, tx pgx.Tx, want map[string]bool) {
	t.Helper()
	for token, kept := range want {
		_, err := storage.SessionByTokenHash(t.Context(), tx, hashOf(token))
		if kept && err != nil {
			t.Errorf("session %q: %v, want it kept", token, err)
		}
		if !kept && !errors.Is(err, storage.ErrNoSession) {
			t.Errorf("session %q: error = %v, want it deleted", token, err)
		}
	}
}

func TestDeleteSessionReturnsTheUser(t *testing.T) {
	tx := testdb.Tx(t)
	first, second := makeUser(t, tx, "sub-1"), makeUser(t, tx, "sub-2")
	makeSession(t, tx, "a", first.ID, base, base.Add(time.Hour))
	makeSession(t, tx, "b", second.ID, base, base.Add(time.Hour))

	user, deleted, err := storage.DeleteSession(t.Context(), tx, hashOf("b"))
	if err != nil || !deleted || user != second.ID {
		t.Errorf("DeleteSession = %d, %v, %v; want %d, true, nil", user, deleted, err, second.ID)
	}
	requireSessions(t, tx, map[string]bool{"a": true, "b": false})
	for _, token := range []string{"b", "never stored"} {
		user, deleted, err = storage.DeleteSession(t.Context(), tx, hashOf(token))
		if err != nil || deleted || user != 0 {
			t.Errorf("DeleteSession(%q) = %d, %v, %v; want no user, false, nil", token, user, deleted, err)
		}
	}
}

func TestDeleteUserSessions(t *testing.T) {
	tx := testdb.Tx(t)
	mine, theirs := makeUser(t, tx, "sub-1"), makeUser(t, tx, "sub-2")
	later := base.Add(time.Hour)
	for _, token := range []string{"mine 1", "mine 2"} {
		makeSession(t, tx, token, mine.ID, base, later)
	}
	// Past its end but still stored.
	makeSession(t, tx, "mine expired", mine.ID, base.Add(-time.Hour), base.Add(-time.Minute))
	makeSession(t, tx, "theirs 1", theirs.ID, base, later)
	makeSession(t, tx, "theirs 2", theirs.ID, base, later)

	for _, want := range []int64{3, 0} {
		got, err := storage.DeleteUserSessions(t.Context(), tx, mine.ID)
		if err != nil || got != want {
			t.Fatalf("DeleteUserSessions = %d, %v; want %d, nil", got, err, want)
		}
		requireSessions(t, tx, map[string]bool{
			"mine 1": false, "mine 2": false, "mine expired": false,
			"theirs 1": true, "theirs 2": true,
		})
	}
}

// The answer holds the times of the sessions asked for that exist, ended or
// not, and nothing else, and asking records no use.
func TestSessionTimesOf(t *testing.T) {
	tx := testdb.Tx(t)
	mine, theirs := makeUser(t, tx, "sub-1"), makeUser(t, tx, "sub-2")
	day := 24 * time.Hour
	stored := map[string]storage.SessionTimes{
		"live":    {LastSeenAt: base, ExpiresAt: base.Add(90 * day)},
		"expired": {LastSeenAt: base.Add(-time.Hour), ExpiresAt: base.Add(-time.Minute)},
		"idle":    {LastSeenAt: base.Add(-30 * day), ExpiresAt: base.Add(30 * day)},
		"theirs":  {LastSeenAt: base.Add(-day), ExpiresAt: base.Add(day)},
	}
	for token, times := range stored {
		user := mine.ID
		if token == "theirs" {
			user = theirs.ID
		}
		makeSession(t, tx, token, user, times.LastSeenAt, times.ExpiresAt)
	}
	got, err := storage.SessionTimesOf(t.Context(), tx, []storage.TokenHash{
		hashOf("expired"), hashOf("live"), hashOf("theirs"), hashOf("none"), hashOf("live"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Errorf("%d sessions returned, want 3", len(got))
	}
	for _, token := range []string{"live", "expired", "theirs"} {
		g, ok := got[hashOf(token)]
		if want := stored[token]; !ok || !g.LastSeenAt.Equal(want.LastSeenAt) || !g.ExpiresAt.Equal(want.ExpiresAt) {
			t.Errorf("the times of %q are %+v (found: %t), want %+v", token, g, ok, want)
		}
	}

	for token, times := range stored {
		s, err := storage.SessionByTokenHash(t.Context(), tx, hashOf(token))
		if err != nil {
			t.Fatalf("%q after being looked at: %v", token, err)
		}
		if !s.LastSeenAt.Equal(times.LastSeenAt) || !s.ExpiresAt.Equal(times.ExpiresAt) {
			t.Errorf("%q was changed by being looked at: %v, %v", token, s.LastSeenAt, s.ExpiresAt)
		}
	}
}
