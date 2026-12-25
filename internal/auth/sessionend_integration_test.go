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

// ---- renewing ----

func TestRenewGivesASecondSessionWithTheSameLastDay(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	svc := newService(t, pool, baseConfig())
	old, user := mustSignIn(t, svc, verified("sub-1", "a@example.test"), t0, "")

	now := t0.Add(3 * day)
	token, expiresAt, err := svc.Renew(t.Context(), user.ID, hashOf(old), now)
	if err != nil {
		t.Fatalf("Renew: %v", err)
	}
	if token == "" || token == old {
		t.Fatalf("Renew returned no new token")
	}
	if want := t0.Add(90 * day); !expiresAt.Equal(want) {
		t.Errorf("Renew says the session ends at %v, want %v", expiresAt, want)
	}
	stored, err := storedSession(t, pool, token)
	if err != nil {
		t.Fatal(err)
	}
	if !stored.ExpiresAt.Equal(t0.Add(90*day)) || stored.User.ID != user.ID {
		t.Errorf("the new session expires at %v for user %d, want %v and %d", stored.ExpiresAt, stored.User.ID, t0.Add(90*day), user.ID)
	}
	if n := sessionsOf(t, pool, user); n != 2 {
		t.Errorf("the user has %d sessions, want 2", n)
	}
	use(t, svc, old, now)
	use(t, svc, token, now)
}

func TestAChainOfRenewalsNeverOutlastsTheFirstSessionsNinetyDays(t *testing.T) {
	t.Parallel()
	svc := newService(t, testdb.New(t), baseConfig())
	token, user := mustSignIn(t, svc, verified("sub-1", "a@example.test"), t0, "")

	end := t0.Add(90 * day)
	at := t0
	for at.Add(13 * day).Before(end) {
		at = at.Add(13 * day)
		next, expiresAt, err := svc.Renew(t.Context(), user.ID, hashOf(token), at)
		if err != nil {
			t.Fatalf("Renew at t0+%v: %v", at.Sub(t0), err)
		}
		if !expiresAt.Equal(end) {
			t.Fatalf("renewed at t0+%v: ends at t0+%v, want t0+90 days", at.Sub(t0), expiresAt.Sub(t0))
		}
		token = next
	}
	requireEnded(t, svc, token, end.Add(-tick), false)
	requireEnded(t, svc, token, end, true)
}

func TestRenewAndSignOutElsewhereRefuseASessionThatHasEnded(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		keepAlive bool
		signOut   bool
		now       time.Time
	}{
		"fourteen days unused": {now: t0.Add(14 * day)},
		"ninety days old":      {keepAlive: true, now: t0.Add(90 * day)},
		"deleted":              {signOut: true, now: t0.Add(time.Hour)},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			pool := testdb.New(t)
			svc := newService(t, pool, baseConfig())
			token, user := mustSignIn(t, svc, verified("sub-1", "a@example.test"), t0, "")
			// Another session of the person, younger, which lives at now.
			mustSignIn(t, svc, verified("sub-1", "a@example.test"), t0, "")
			if c.keepAlive {
				keepAlive(t, svc, token, t0, c.now)
			}
			if c.signOut {
				if err := svc.SignOut(t.Context(), token); err != nil {
					t.Fatal(err)
				}
			}
			before := sessionsOf(t, pool, user)

			next, _, err := svc.Renew(t.Context(), user.ID, hashOf(token), c.now)
			if !errors.Is(err, auth.ErrSignedOut) || next != "" {
				t.Errorf("Renew: token given = %t, err = %v, want ErrSignedOut", next != "", err)
			}
			err = svc.SignOutElsewhere(t.Context(), user.ID, hashOf(token), c.now)
			if !errors.Is(err, auth.ErrSignedOut) {
				t.Errorf("SignOutElsewhere: %v, want ErrSignedOut", err)
			}
			if after := sessionsOf(t, pool, user); after != before {
				t.Errorf("sessions went from %d to %d", before, after)
			}
		})
	}
}

func TestRenewAndSignOutElsewhereAcceptASessionJustBeforeItsEnd(t *testing.T) {
	t.Parallel()
	svc := newService(t, testdb.New(t), baseConfig())
	token, user := mustSignIn(t, svc, verified("sub-1", "a@example.test"), t0, "")
	now := t0.Add(14*day - tick)
	if _, _, err := svc.Renew(t.Context(), user.ID, hashOf(token), now); err != nil {
		t.Errorf("Renew: %v", err)
	}
	if err := svc.SignOutElsewhere(t.Context(), user.ID, hashOf(token), now); err != nil {
		t.Errorf("SignOutElsewhere: %v", err)
	}
}

// ---- signing out elsewhere ----

func TestSignOutElsewhereEndsEveryOtherSessionOfThatPersonOnly(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	svc := newService(t, pool, baseConfig())
	var mine []string
	var me storage.User
	for range 4 {
		var token string
		token, me = mustSignIn(t, svc, verified("sub-1", "a@example.test"), t0, "")
		mine = append(mine, token)
	}
	theirs, them := mustSignIn(t, svc, verified("sub-2", "b@example.test"), t0, "")
	kept := mine[1]

	if err := svc.SignOutElsewhere(t.Context(), me.ID, hashOf(kept), t0); err != nil {
		t.Fatalf("SignOutElsewhere: %v", err)
	}
	for i, token := range mine {
		requireEnded(t, svc, token, t0, i != 1)
	}
	requireEnded(t, svc, theirs, t0, false)
	if n, m := sessionsOf(t, pool, me), sessionsOf(t, pool, them); n != 1 || m != 1 {
		t.Errorf("sessions: %d of the person and %d of the other, want 1 and 1", n, m)
	}
	// Again, with nothing left to end.
	if err := svc.SignOutElsewhere(t.Context(), me.ID, hashOf(kept), t0); err != nil {
		t.Errorf("a second SignOutElsewhere: %v", err)
	}
	use(t, svc, kept, t0)
}

// ---- a renewal racing a sign-out elsewhere ----

// holdSessionWrites makes every transaction that inserts or deletes sessions,
// as event says, wait before it commits. waitFor returns once that many
// backends of this database wait on a lock, or done is closed; release lets
// the held transaction go on.
func holdSessionWrites(t *testing.T, pool *pgxpool.Pool, event string) (waitFor func(waiting int, done <-chan struct{}), release func()) {
	t.Helper()
	owner := testdb.Owner(t, pool)
	for _, sql := range []string{
		`CREATE FUNCTION test_hold() RETURNS trigger LANGUAGE plpgsql AS
		 $$ BEGIN PERFORM pg_advisory_xact_lock(4242); RETURN NULL; END $$`,
		"CREATE TRIGGER test_hold AFTER " + event + " ON sessions FOR EACH STATEMENT EXECUTE FUNCTION test_hold()",
	} {
		if _, err := owner.Exec(t.Context(), sql); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	conn, err := owner.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(conn.Release)
	if _, err := conn.Exec(t.Context(), "SELECT pg_advisory_lock(4242)"); err != nil {
		t.Fatal(err)
	}
	released := false
	release = func() {
		if released {
			return
		}
		released = true
		if _, err := conn.Exec(t.Context(), "SELECT pg_advisory_unlock(4242)"); err != nil {
			t.Error(err)
		}
	}
	waitFor = func(waiting int, done <-chan struct{}) {
		t.Helper()
		for {
			select {
			case <-done:
				return
			default:
			}
			n := count(t, owner, `SELECT count(DISTINCT l.pid) FROM pg_locks l
				JOIN pg_stat_activity a ON a.pid = l.pid
				WHERE NOT l.granted AND a.datname = current_database()`)
			if n >= waiting {
				return
			}
		}
	}
	return waitFor, release
}

// start runs do on a goroutine; done is closed when it has returned, and
// result then returns its error.
func start(do func() error) (done <-chan struct{}, result func() error) {
	ch := make(chan struct{})
	var err error
	go func() {
		defer close(ch)
		err = do()
	}()
	return ch, func() error {
		<-ch
		return err
	}
}

// A session being renewed while its owner signs out elsewhere is either
// deleted with the rest or refused (docs/sign-in.md, "Signing out everywhere
// else"), whichever of the two gets there first.
func TestARenewalRacingASignOutElsewhereLeavesOnlyTheKeptSession(t *testing.T) {
	t.Parallel()
	for name, renewFirst := range map[string]bool{"the renewal is under way": true, "the sign-out is under way": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			pool := testdb.New(t)
			svc := newService(t, pool, baseConfig())
			stolen, user := mustSignIn(t, svc, verified("sub-1", "a@example.test"), t0, "")
			kept, _ := mustSignIn(t, svc, verified("sub-1", "a@example.test"), t0, "")
			event := "DELETE"
			if renewFirst {
				event = "INSERT"
			}
			waitFor, release := holdSessionWrites(t, pool, event)
			defer release()

			var renewed string
			renew := func() (err error) {
				renewed, _, err = svc.Renew(t.Context(), user.ID, hashOf(stolen), t0)
				return err
			}
			signOut := func() error { return svc.SignOutElsewhere(t.Context(), user.ID, hashOf(kept), t0) }
			first, second := renew, signOut
			if !renewFirst {
				first, second = signOut, renew
			}
			firstDone, firstResult := start(first)
			waitFor(1, firstDone)
			secondDone, secondResult := start(second)
			waitFor(2, secondDone)
			release()

			renewErr, signOutErr := firstResult(), secondResult()
			if !renewFirst {
				renewErr, signOutErr = signOutErr, renewErr
			}
			if signOutErr != nil {
				t.Fatalf("SignOutElsewhere: %v", signOutErr)
			}
			if renewErr != nil && !errors.Is(renewErr, auth.ErrSignedOut) {
				t.Fatalf("Renew: %v, want success or ErrSignedOut", renewErr)
			}
			if renewErr == nil {
				requireEnded(t, svc, renewed, t0, true)
			}
			requireEnded(t, svc, kept, t0, false)
			if n := sessionsOf(t, pool, user); n != 1 {
				t.Errorf("the user has %d sessions, want only the kept one", n)
			}
		})
	}
}

func TestOfTwoSignOutsElsewhereAtOnceOneIsRefused(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	svc := newService(t, pool, baseConfig())
	one, user := mustSignIn(t, svc, verified("sub-1", "a@example.test"), t0, "")
	two, _ := mustSignIn(t, svc, verified("sub-1", "a@example.test"), t0, "")
	waitFor, release := holdSessionWrites(t, pool, "DELETE")
	defer release()

	firstDone, first := start(func() error { return svc.SignOutElsewhere(t.Context(), user.ID, hashOf(one), t0) })
	waitFor(1, firstDone)
	secondDone, second := start(func() error { return svc.SignOutElsewhere(t.Context(), user.ID, hashOf(two), t0) })
	waitFor(2, secondDone)
	release()

	if err := first(); err != nil {
		t.Errorf("the first: %v", err)
	}
	if err := second(); !errors.Is(err, auth.ErrSignedOut) {
		t.Errorf("the second, whose session the first ended: %v, want ErrSignedOut", err)
	}
	requireEnded(t, svc, one, t0, false)
	if n := sessionsOf(t, pool, user); n != 1 {
		t.Errorf("the user has %d sessions, want 1", n)
	}
}
