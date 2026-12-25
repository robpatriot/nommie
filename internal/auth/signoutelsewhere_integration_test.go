//go:build integration

package auth_test

import (
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/robpatriot/nommie/internal/auth"
	"github.com/robpatriot/nommie/internal/storage"
	"github.com/robpatriot/nommie/internal/testdb"
)

var bothEndpoints = []string{auth.RenewSessionPath, auth.SignOutElsewherePath}

// post makes the request with the session token as its cookie, if any, and
// returns the answer and the response's Set-Cookie headers.
func (s *site) post(path, token string, mods ...func(*http.Request)) (reply, []*http.Cookie) {
	s.t.Helper()
	b := s.newBrowser()
	if token != "" {
		mods = append(mods, withCookie(&http.Cookie{Name: s.sessionCookie(), Value: token}))
	}
	r := b.step(http.MethodPost, s.url+path, mods...)
	return r, b.rec.find(s.t, path).cookies
}

func TestThePathsOfTheTwoEndpoints(t *testing.T) {
	t.Parallel()
	if auth.RenewSessionPath != "/api/auth/renew-session" || auth.SignOutElsewherePath != "/api/auth/sign-out-elsewhere" {
		t.Errorf("paths %q and %q", auth.RenewSessionPath, auth.SignOutElsewherePath)
	}
}

func TestRenewSessionSetsACookieThatLastsUntilTheOldSessionsNinetyDays(t *testing.T) {
	t.Parallel()
	for name, https := range map[string]bool{"http": false, "https": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newSite(t, siteOptions{https: https})
			// Thirty days old, and used often enough to be alive.
			began := time.Now().Add(-30 * day).Truncate(time.Microsecond)
			token, user := mustSignIn(t, s.svc, verified("sub-1", "a@example.test"), began, "")
			use(t, s.svc, token, began.Add(13*day))
			use(t, s.svc, token, began.Add(25*day))
			end := began.Add(90 * day)

			held := token
			for i := range 3 {
				before := time.Now()
				r, cookies := s.post(auth.RenewSessionPath, held)
				after := time.Now()
				if r.status != http.StatusNoContent {
					t.Fatalf("renewal %d answered %d, want 204", i+1, r.status)
				}
				if len(cookies) != 1 {
					t.Fatalf("renewal %d set %d cookies, want 1", i+1, len(cookies))
				}
				c := cookies[0]
				if c.Name != s.sessionCookie() || c.Value == "" || c.Value == held {
					t.Fatalf("renewal %d set cookie %q, want the session cookie with a new token", i+1, c.Name)
				}
				if !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Secure != https || c.Path != "/" || c.Domain != "" {
					t.Errorf("cookie HttpOnly=%v SameSite=%v Secure=%v Path=%q Domain=%q", c.HttpOnly, c.SameSite, c.Secure, c.Path, c.Domain)
				}
				// Whole seconds, so a second of rounding either way.
				lowest, highest := int(end.Sub(after).Seconds())-1, int(end.Sub(before).Seconds())+1
				if c.MaxAge < lowest || c.MaxAge > highest {
					t.Errorf("renewal %d: MaxAge = %d, want between %d and %d, the time left of the 90 days", i+1, c.MaxAge, lowest, highest)
				}
				stored, err := storedSession(t, s.pool, c.Value)
				if err != nil {
					t.Fatal(err)
				}
				if !stored.ExpiresAt.Equal(end) || stored.User.ID != user.ID {
					t.Errorf("renewal %d: the new session expires at %v, want %v", i+1, stored.ExpiresAt, end)
				}
				// The old session goes on working.
				use(t, s.svc, held, time.Now())
				held = c.Value
			}
			if n := sessionsOf(t, s.pool, user); n != 4 {
				t.Errorf("the user has %d sessions, want 4", n)
			}
		})
	}
}

func TestSignOutElsewhereAnswers204AndLeavesTheCookie(t *testing.T) {
	t.Parallel()
	s := newSite(t, siteOptions{})
	now := time.Now()
	kept, me := mustSignIn(t, s.svc, verified("sub-1", "a@example.test"), now, "")
	other, _ := mustSignIn(t, s.svc, verified("sub-1", "a@example.test"), now, "")
	theirs, _ := mustSignIn(t, s.svc, verified("sub-2", "b@example.test"), now, "")

	r, cookies := s.post(auth.SignOutElsewherePath, kept)
	if r.status != http.StatusNoContent {
		t.Fatalf("answered %d, want 204", r.status)
	}
	if len(cookies) != 0 {
		t.Errorf("set cookies %+v, want none", cookies)
	}
	if _, err := s.svc.Authenticate(t.Context(), other, time.Now()); !errors.Is(err, auth.ErrSignedOut) {
		t.Errorf("the other session: %v, want ErrSignedOut", err)
	}
	use(t, s.svc, kept, time.Now())
	use(t, s.svc, theirs, time.Now())
	if n := sessionsOf(t, s.pool, me); n != 1 {
		t.Errorf("the user has %d sessions, want 1", n)
	}
}

func TestTheTwoCallsSignOutACopyOfTheOldCookieAndKeepTheBrowser(t *testing.T) {
	t.Parallel()
	s := newSite(t, siteOptions{})
	b := s.newBrowser()
	b.signIn(t, person("sub-1", "a@example.test"), "/")
	old := b.session()
	elsewhere, _ := mustSignIn(t, s.svc, verified("sub-1", "a@example.test"), time.Now(), "")

	for _, path := range bothEndpoints {
		if r := b.step(http.MethodPost, s.url+path); r.status != http.StatusNoContent {
			t.Fatalf("%s answered %d, want 204", path, r.status)
		}
	}
	held := b.session()
	if held == "" || held == old {
		t.Fatal("the browser does not hold a new session")
	}
	if who := b.get(s.url + "/api/whoami"); who.status != http.StatusOK {
		t.Errorf("the browser: whoami = %d, want 200", who.status)
	}
	for name, token := range map[string]string{"the old cookie": old, "another browser": elsewhere} {
		r := s.newBrowser().get(s.url+"/api/whoami", withCookie(&http.Cookie{Name: s.sessionCookie(), Value: token}))
		if r.status != http.StatusUnauthorized {
			t.Errorf("%s: whoami = %d, want 401", name, r.status)
		}
	}
	if n := sessionCount(t, s.pool); n != 1 {
		t.Errorf("sessions = %d, want 1", n)
	}
}

func TestTheTwoEndpointsAnswer401WithNoLiveSessionAndChangeNothing(t *testing.T) {
	t.Parallel()
	s := newSite(t, siteOptions{})
	now := time.Now()
	gone, _ := mustSignIn(t, s.svc, verified("sub-1", "a@example.test"), now, "")
	if err := s.svc.SignOut(t.Context(), gone); err != nil {
		t.Fatal(err)
	}
	// A live session of the same person, which must survive.
	live, _ := mustSignIn(t, s.svc, verified("sub-1", "a@example.test"), now, "")
	// The ended ones last: a sign-in removes those already ended.
	aged, _ := mustSignIn(t, s.svc, verified("sub-1", "a@example.test"), now.Add(-91*day), "")
	for at := now.Add(-91 * day).Add(13 * day); at.Before(now.Add(-day)); at = at.Add(13 * day) {
		use(t, s.svc, aged, at)
	}
	// Signed in at a past instant, this one tidies nothing that is live then.
	idle, _ := mustSignIn(t, s.svc, verified("sub-1", "a@example.test"), now.Add(-15*day), "")
	before := sessionCount(t, s.pool)

	for name, token := range map[string]string{
		"no session": "", "an unknown session": "no-such-session", "signed out": gone,
		"fourteen days unused": idle, "ninety days old": aged,
	} {
		for _, path := range bothEndpoints {
			r, cookies := s.post(path, token)
			if r.status != http.StatusUnauthorized {
				t.Errorf("%s with %s answered %d, want 401", path, name, r.status)
			}
			for _, c := range cookies {
				if c.Value != "" {
					t.Errorf("%s with %s set a cookie", path, name)
				}
			}
		}
	}
	if after := sessionCount(t, s.pool); after != before {
		t.Errorf("sessions went from %d to %d", before, after)
	}
	use(t, s.svc, live, time.Now())
}

func TestTheTwoEndpointsAnswer503WhenTheSessionCannotBeLookedUp(t *testing.T) {
	t.Parallel()
	for _, path := range bothEndpoints {
		t.Run(path, func(t *testing.T) {
			t.Parallel()
			s := newSite(t, siteOptions{})
			token, _ := mustSignIn(t, s.svc, verified("sub-1", "a@example.test"), time.Now(), "")
			s.pool.Close()

			r, cookies := s.post(path, token)
			if r.status != http.StatusServiceUnavailable {
				t.Errorf("answered %d, want 503", r.status)
			}
			if len(cookies) != 0 {
				t.Errorf("set cookies %+v, want none", cookies)
			}
		})
	}
}

// The session is found, and the database then refuses the work.
func TestTheTwoEndpointsAnswer503AndChangeNothingWhenTheirWorkFails(t *testing.T) {
	t.Parallel()
	for path, event := range map[string]string{auth.RenewSessionPath: "INSERT", auth.SignOutElsewherePath: "DELETE"} {
		t.Run(path, func(t *testing.T) {
			t.Parallel()
			s := newSite(t, siteOptions{})
			token, me := mustSignIn(t, s.svc, verified("sub-1", "a@example.test"), time.Now(), "")
			other, _ := mustSignIn(t, s.svc, verified("sub-1", "a@example.test"), time.Now(), "")
			owner := testdb.Owner(t, s.pool)
			for _, sql := range []string{
				`CREATE FUNCTION test_fail() RETURNS trigger LANGUAGE plpgsql AS
				 $$ BEGIN RAISE EXCEPTION 'refused by the test'; END $$`,
				"CREATE TRIGGER test_fail BEFORE " + event + " ON sessions FOR EACH ROW EXECUTE FUNCTION test_fail()",
			} {
				if _, err := owner.Exec(t.Context(), sql); err != nil {
					t.Fatal(err)
				}
			}

			r, cookies := s.post(path, token)
			if r.status != http.StatusServiceUnavailable {
				t.Errorf("answered %d, want 503", r.status)
			}
			if len(cookies) != 0 {
				t.Errorf("set cookies %+v, want none", cookies)
			}
			if n := sessionsOf(t, s.pool, me); n != 2 {
				t.Errorf("the user has %d sessions, want 2", n)
			}
			for _, live := range []string{token, other} {
				if _, err := storedSession(t, s.pool, live); errors.Is(err, storage.ErrNoSession) {
					t.Error("a session was deleted")
				}
			}
		})
	}
}

func TestTheTwoEndpointsRefuseARequestFromAnotherSite(t *testing.T) {
	t.Parallel()
	s := newSite(t, siteOptions{})
	token, me := mustSignIn(t, s.svc, verified("sub-1", "a@example.test"), time.Now(), "")
	mustSignIn(t, s.svc, verified("sub-1", "a@example.test"), time.Now(), "")

	for _, path := range bothEndpoints {
		for header, value := range map[string]string{"Sec-Fetch-Site": "cross-site", "Origin": "https://evil.test"} {
			r, cookies := s.post(path, token, func(r *http.Request) { r.Header.Set(header, value) })
			if r.status != http.StatusForbidden {
				t.Errorf("%s with %s: %s answered %d, want 403", path, header, value, r.status)
			}
			if len(cookies) != 0 {
				t.Errorf("%s set a cookie", path)
			}
		}
	}
	if n := sessionsOf(t, s.pool, me); n != 2 {
		t.Errorf("the user has %d sessions, want 2", n)
	}
}
