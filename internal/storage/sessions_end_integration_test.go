//go:build integration

package storage_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"pgregory.net/rapid"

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

func TestDeleteOtherSessions(t *testing.T) {
	tx := testdb.Tx(t)
	mine, theirs := makeUser(t, tx, "sub-1"), makeUser(t, tx, "sub-2")
	later := base.Add(time.Hour)
	for _, token := range []string{"keep", "mine 1", "mine 2"} {
		makeSession(t, tx, token, mine.ID, base, later)
	}
	// Ended but still stored: every session but the kept one goes.
	makeSession(t, tx, "mine expired", mine.ID, base.Add(-time.Hour), base.Add(-time.Minute))
	makeSession(t, tx, "theirs 1", theirs.ID, base, later)
	makeSession(t, tx, "theirs 2", theirs.ID, base, later)

	for range 2 {
		if _, err := storage.DeleteOtherSessions(t.Context(), tx, mine.ID, hashOf("keep")); err != nil {
			t.Fatal(err)
		}
		requireSessions(t, tx, map[string]bool{
			"keep": true, "mine 1": false, "mine 2": false, "mine expired": false,
			"theirs 1": true, "theirs 2": true,
		})
	}
}

func TestDeleteOtherSessionsKeepingAnothersHash(t *testing.T) {
	tx := testdb.Tx(t)
	mine, theirs := makeUser(t, tx, "sub-1"), makeUser(t, tx, "sub-2")
	makeSession(t, tx, "mine", mine.ID, base, base.Add(time.Hour))
	makeSession(t, tx, "theirs", theirs.ID, base, base.Add(time.Hour))

	if _, err := storage.DeleteOtherSessions(t.Context(), tx, mine.ID, hashOf("theirs")); err != nil {
		t.Fatal(err)
	}
	requireSessions(t, tx, map[string]bool{"mine": false, "theirs": true})
}

// Whichever sessions are asked for, the answer holds the times of those that
// exist, ended or not, and nothing else, and asking records no use.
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
	tokens := []string{"live", "expired", "idle", "theirs", "none", "also none"}

	rapid.Check(t, func(rt *rapid.T) {
		asked := rapid.SliceOfN(rapid.SampledFrom(tokens), 0, 10).Draw(rt, "asked")
		hashes := make([]storage.TokenHash, len(asked))
		want := map[storage.TokenHash]storage.SessionTimes{}
		for i, token := range asked {
			hashes[i] = hashOf(token)
			if times, ok := stored[token]; ok {
				want[hashOf(token)] = times
			}
		}
		got, err := storage.SessionTimesOf(t.Context(), tx, hashes)
		if err != nil {
			rt.Fatal(err)
		}
		if len(got) != len(want) {
			rt.Fatalf("%d sessions returned for %v, want %d", len(got), asked, len(want))
		}
		for hash, times := range want {
			g, ok := got[hash]
			if !ok || !g.LastSeenAt.Equal(times.LastSeenAt) || !g.ExpiresAt.Equal(times.ExpiresAt) {
				rt.Fatalf("times = %s, want %s", fmt.Sprint(g), fmt.Sprint(times))
			}
		}
	})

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
