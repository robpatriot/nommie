//go:build integration

package auth_test

import (
	"crypto/sha256"
	"errors"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/auth"
	"github.com/robpatriot/nommie/internal/storage"
	"github.com/robpatriot/nommie/internal/testdb"
)

// tick is the smallest step of time the database keeps.
const tick = time.Microsecond

func hashOf(token string) storage.TokenHash { return sha256.Sum256([]byte(token)) }

func sessionsOf(t testing.TB, pool *pgxpool.Pool, user storage.User) int {
	t.Helper()
	return count(t, pool, "SELECT count(*) FROM sessions WHERE user_id = $1", int64(user.ID))
}

// use authenticates the session at the instant, which records its use.
func use(t testing.TB, svc *auth.Service, token string, at time.Time) {
	t.Helper()
	if _, err := svc.Authenticate(t.Context(), token, at); err != nil {
		t.Fatalf("Authenticate at %v: %v", at, err)
	}
}

func requireEnded(t testing.TB, svc *auth.Service, token string, now time.Time, want bool) {
	t.Helper()
	got, err := svc.Ended(t.Context(), []storage.TokenHash{hashOf(token)}, now)
	if err != nil {
		t.Fatalf("Ended: %v", err)
	}
	if (len(got) == 1) != want || (want && got[0] != hashOf(token)) {
		t.Errorf("Ended at t0+%v returned %d sessions, want ended = %t", now.Sub(t0), len(got), want)
	}
}

// keepAlive uses the session every thirteen days up to the instant, so that it
// is never idle long enough to end.
func keepAlive(t testing.TB, svc *auth.Service, token string, from, until time.Time) {
	t.Helper()
	for at := from.Add(13 * day); at.Before(until); at = at.Add(13 * day) {
		use(t, svc, token, at)
	}
}

// ---- when a session has ended ----

func TestASessionUnusedForFourteenDaysHasEndedAtThatInstant(t *testing.T) {
	t.Parallel()
	svc := newService(t, testdb.New(t), baseConfig())
	token, _ := mustSignIn(t, svc, verified("sub-1", "a@example.test"), t0, "")

	end := t0.Add(14 * day)
	requireEnded(t, svc, token, end.Add(-tick), false)
	requireEnded(t, svc, token, end, true)
	requireEnded(t, svc, token, end.Add(tick), true)
}

func TestASessionNinetyDaysOldHasEndedAtThatInstant(t *testing.T) {
	t.Parallel()
	svc := newService(t, testdb.New(t), baseConfig())
	token, _ := mustSignIn(t, svc, verified("sub-1", "a@example.test"), t0, "")
	end := t0.Add(90 * day)
	keepAlive(t, svc, token, t0, end)

	requireEnded(t, svc, token, end.Add(-tick), false)
	requireEnded(t, svc, token, end, true)
}

func TestAskingWhetherASessionHasEndedRecordsNoUse(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	svc := newService(t, pool, baseConfig())
	token, _ := mustSignIn(t, svc, verified("sub-1", "a@example.test"), t0, "")

	// Long past the interval at which a request records a use.
	for _, after := range []time.Duration{2 * time.Hour, 5 * day, 13 * day} {
		requireEnded(t, svc, token, t0.Add(after), false)
	}
	stored, err := storedSession(t, pool, token)
	if err != nil {
		t.Fatal(err)
	}
	if !stored.LastSeenAt.Equal(t0) {
		t.Errorf("last_seen_at = %v after checks, want it unchanged at %v", stored.LastSeenAt, t0)
	}
	requireEnded(t, svc, token, t0.Add(14*day), true)
}

// Over any sessions, uses, deletions and instant, Ended returns exactly those
// that the rule of docs/sign-in.md, "Sessions", says have ended, and agrees
// with Authenticate.
func TestEndedFollowsTheRuleOfSessionsAndAgreesWithARequest(t *testing.T) {
	t.Parallel()
	svc := newService(t, testdb.New(t), baseConfig())
	cases := 0
	rapid.Check(t, func(rt *rapid.T) {
		cases++
		subject := "sub-" + strconv.Itoa(cases)
		type session struct {
			token   string
			lastUse time.Time
			deleted bool
		}
		var sessions []*session
		for range rapid.IntRange(1, 4).Draw(rt, "sessions") {
			// All begin at one instant, so that no sign-in's tidying removes
			// another of them.
			token, _, err := svc.SignIn(t.Context(), verified(subject, subject+"@example.test"), t0, "")
			if err != nil {
				rt.Fatalf("SignIn: %v", err)
			}
			s := &session{token: token, lastUse: t0}
			at := t0
			for range rapid.IntRange(0, 9).Draw(rt, "uses") {
				at = at.Add(rapid.OneOf(
					rapid.Map(rapid.IntRange(1, 14*24-1), func(h int) time.Duration { return time.Duration(h) * time.Hour }),
					rapid.Just(14*day-time.Hour),
				).Draw(rt, "gap"))
				if at.Sub(s.lastUse) >= 14*day || at.Sub(t0) >= 90*day {
					break
				}
				if _, err := svc.Authenticate(t.Context(), token, at); err != nil {
					rt.Fatalf("Authenticate of a live session at t0+%v: %v", at.Sub(t0), err)
				}
				s.lastUse = at
			}
			if rapid.IntRange(0, 4).Draw(rt, "delete") == 0 {
				if err := svc.SignOut(t.Context(), token); err != nil {
					rt.Fatalf("SignOut: %v", err)
				}
				s.deleted = true
			}
			sessions = append(sessions, s)
		}

		edge := rapid.SampledFrom(sessions).Draw(rt, "edge of")
		nudge := time.Duration(rapid.IntRange(-1, 1).Draw(rt, "nudge")) * tick
		now := rapid.OneOf(
			rapid.Just(edge.lastUse.Add(14*day+nudge)),
			rapid.Just(t0.Add(90*day+nudge)),
			rapid.Map(rapid.IntRange(0, 100*24), func(h int) time.Time { return t0.Add(time.Duration(h) * time.Hour) }),
		).Draw(rt, "now")

		var asked, want []storage.TokenHash
		over := func(s *session) bool {
			return s.deleted || now.Sub(s.lastUse) >= 14*day || now.Sub(t0) >= 90*day
		}
		for _, s := range sessions {
			asked = append(asked, hashOf(s.token))
			if over(s) {
				want = append(want, hashOf(s.token))
			}
		}
		got, err := svc.Ended(t.Context(), asked, now)
		if err != nil {
			rt.Fatalf("Ended: %v", err)
		}
		sortHashes(got)
		sortHashes(want)
		if !slices.Equal(got, want) {
			rt.Fatalf("Ended at t0+%v returned %d of %d sessions, want %d", now.Sub(t0), len(got), len(asked), len(want))
		}
		// Asked after Ended, since a request records a use.
		for _, s := range sessions {
			_, err := svc.Authenticate(t.Context(), s.token, now)
			if over(s) != errors.Is(err, auth.ErrSignedOut) || (!over(s) && err != nil) {
				rt.Fatalf("Authenticate at t0+%v: %v, where ended = %t", now.Sub(t0), err, over(s))
			}
		}
	})
}

func sortHashes(h []storage.TokenHash) {
	slices.SortFunc(h, func(a, b storage.TokenHash) int { return slices.Compare(a[:], b[:]) })
}

func TestEndedWhenTheDatabaseIsOutOfReachIsAnError(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	svc := newService(t, pool, baseConfig())
	token, _ := mustSignIn(t, svc, verified("sub-1", "a@example.test"), t0, "")
	pool.Close()

	got, err := svc.Ended(t.Context(), []storage.TokenHash{hashOf(token)}, t0)
	if err == nil {
		t.Fatal("Ended answered with no database")
	}
	if len(got) != 0 {
		t.Errorf("Ended named %d sessions ended with no database", len(got))
	}
}
