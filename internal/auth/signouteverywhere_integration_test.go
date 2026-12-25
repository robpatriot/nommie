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

// whoami returns the status of a request made with the session token.
func (s *site) whoami(token string) int {
	s.t.Helper()
	return s.newBrowser().get(s.url+"/api/whoami", withCookie(&http.Cookie{Name: s.sessionCookie(), Value: token})).status
}

// refuse makes the database refuse every row that event touches in sessions.
func refuse(t *testing.T, s *site, event string) {
	t.Helper()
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
}

func TestThePathOfSigningOutEverywhere(t *testing.T) {
	t.Parallel()
	if auth.SignOutEverywherePath != "/api/auth/sign-out-everywhere" {
		t.Errorf("path %q", auth.SignOutEverywherePath)
	}
}

func TestSignOutEverywhereAnswers204AndClearsTheCookie(t *testing.T) {
	t.Parallel()
	for name, https := range map[string]bool{"http": false, "https": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newSite(t, siteOptions{https: https})
			token, _ := mustSignIn(t, s.svc, verified("sub-1", "a@example.test"), time.Now(), "")

			r, cookies := s.post(auth.SignOutEverywherePath, token)
			if r.status != http.StatusNoContent {
				t.Fatalf("answered %d, want 204", r.status)
			}
			if len(cookies) != 1 {
				t.Fatalf("set %d cookies, want 1", len(cookies))
			}
			c := cookies[0]
			if c.Name != s.sessionCookie() || c.Value != "" || c.MaxAge >= 0 {
				t.Errorf("cookie %q with a value = %t and MaxAge %d, want the session cookie cleared", c.Name, c.Value != "", c.MaxAge)
			}
			// A browser replaces a cookie only by one of the same path and
			// accepts a prefixed one only when it is secure.
			if !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Secure != https || c.Path != "/" || c.Domain != "" {
				t.Errorf("cookie HttpOnly=%v SameSite=%v Secure=%v Path=%q Domain=%q", c.HttpOnly, c.SameSite, c.Secure, c.Path, c.Domain)
			}
		})
	}
}

func TestSignOutEverywhereEndsEverySessionOfThatPersonOnly(t *testing.T) {
	t.Parallel()
	s := newSite(t, siteOptions{})
	b := s.newBrowser()
	b.signIn(t, person("sub-1", "a@example.test"), "/")
	mine := b.session()
	now := time.Now()
	other, me := mustSignIn(t, s.svc, verified("sub-1", "a@example.test"), now, "")
	theirs, them := mustSignIn(t, s.svc, verified("sub-2", "b@example.test"), now, "")
	// Signed in at a past instant, so already past its end and still stored.
	mustSignIn(t, s.svc, verified("sub-1", "a@example.test"), now.Add(-15*day), "")

	if r := b.step(http.MethodPost, s.url+auth.SignOutEverywherePath); r.status != http.StatusNoContent {
		t.Fatalf("answered %d, want 204", r.status)
	}
	if b.session() != "" {
		t.Error("the browser still holds a session cookie")
	}
	for name, token := range map[string]string{"the caller's session": mine, "another device": other} {
		if got := s.whoami(token); got != http.StatusUnauthorized {
			t.Errorf("%s: whoami = %d, want 401", name, got)
		}
	}
	if got := s.whoami(theirs); got != http.StatusOK {
		t.Errorf("someone else: whoami = %d, want 200", got)
	}
	if n, m := sessionsOf(t, s.pool, me), sessionsOf(t, s.pool, them); n != 0 || m != 1 {
		t.Errorf("sessions: %d of the person and %d of the other, want 0 and 1", n, m)
	}

	b.signIn(t, person("sub-1", "a@example.test"), "/")
	if who := b.get(s.url + "/api/whoami"); who.status != http.StatusOK {
		t.Errorf("signed in again: whoami = %d, want 200", who.status)
	}
}

func TestSignOutEverywhereAnswers401WithNoLiveSessionAndChangesNothing(t *testing.T) {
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
		r, cookies := s.post(auth.SignOutEverywherePath, token)
		if r.status != http.StatusUnauthorized {
			t.Errorf("%s answered %d, want 401", name, r.status)
		}
		if len(cookies) != 0 {
			t.Errorf("%s set %d cookies, want none", name, len(cookies))
		}
	}
	if after := sessionCount(t, s.pool); after != before {
		t.Errorf("sessions went from %d to %d", before, after)
	}
	use(t, s.svc, live, time.Now())
}

func TestSignOutEverywhereAnswers503WhenTheSessionCannotBeLookedUp(t *testing.T) {
	t.Parallel()
	s := newSite(t, siteOptions{})
	token, _ := mustSignIn(t, s.svc, verified("sub-1", "a@example.test"), time.Now(), "")
	owner := testdb.Owner(t, s.pool)
	s.pool.Close()

	r, cookies := s.post(auth.SignOutEverywherePath, token)
	if r.status != http.StatusServiceUnavailable {
		t.Errorf("answered %d, want 503", r.status)
	}
	if len(cookies) != 0 {
		t.Errorf("set cookies %+v, want none", cookies)
	}
	if n := count(t, owner, "SELECT count(*) FROM sessions"); n != 1 {
		t.Errorf("sessions = %d, want 1", n)
	}
}

// The session is found, and the database then refuses the deletion.
func TestSignOutEverywhereAnswers503AndChangesNothingWhenTheDeletionFails(t *testing.T) {
	t.Parallel()
	s := newSite(t, siteOptions{})
	token, me := mustSignIn(t, s.svc, verified("sub-1", "a@example.test"), time.Now(), "")
	other, _ := mustSignIn(t, s.svc, verified("sub-1", "a@example.test"), time.Now(), "")
	refuse(t, s, "DELETE")

	r, cookies := s.post(auth.SignOutEverywherePath, token)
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
}

func TestSignOutEverywhereRefusesARequestFromAnotherSite(t *testing.T) {
	t.Parallel()
	s := newSite(t, siteOptions{})
	token, me := mustSignIn(t, s.svc, verified("sub-1", "a@example.test"), time.Now(), "")
	mustSignIn(t, s.svc, verified("sub-1", "a@example.test"), time.Now(), "")

	for header, value := range map[string]string{"Sec-Fetch-Site": "cross-site", "Origin": "https://other.test"} {
		r, cookies := s.post(auth.SignOutEverywherePath, token, func(r *http.Request) { r.Header.Set(header, value) })
		if r.status != http.StatusForbidden {
			t.Errorf("with %s: %s answered %d, want 403", header, value, r.status)
		}
		if len(cookies) != 0 {
			t.Errorf("with %s: set a cookie", header)
		}
	}
	if n := sessionsOf(t, s.pool, me); n != 2 {
		t.Errorf("the user has %d sessions, want 2", n)
	}
}

func TestSigningOutEndsOnlyThatBrowsersSession(t *testing.T) {
	t.Parallel()
	s := newSite(t, siteOptions{})
	b := s.newBrowser()
	b.signIn(t, person("sub-1", "a@example.test"), "/")
	ended := b.session()
	elsewhere, _ := mustSignIn(t, s.svc, verified("sub-1", "a@example.test"), time.Now(), "")

	if r := b.step(http.MethodPost, s.url+auth.SignOutPath); r.status != http.StatusNoContent {
		t.Fatalf("answered %d, want 204", r.status)
	}
	if got := s.whoami(ended); got != http.StatusUnauthorized {
		t.Errorf("the ended session: whoami = %d, want 401", got)
	}
	if got := s.whoami(elsewhere); got != http.StatusOK {
		t.Errorf("another device: whoami = %d, want 200", got)
	}
}

func TestTheServiceSignsOutEverywhere(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	svc := newService(t, pool, baseConfig())
	var mine []string
	var me storage.User
	for range 3 {
		var token string
		token, me = mustSignIn(t, svc, verified("sub-1", "a@example.test"), t0, "")
		mine = append(mine, token)
	}
	theirs, them := mustSignIn(t, svc, verified("sub-2", "b@example.test"), t0, "")

	if err := svc.SignOutEverywhere(t.Context(), me.ID); err != nil {
		t.Fatalf("SignOutEverywhere: %v", err)
	}
	for _, token := range mine {
		requireEnded(t, svc, token, t0, true)
		if _, err := svc.Authenticate(t.Context(), token, t0); !errors.Is(err, auth.ErrSignedOut) {
			t.Errorf("Authenticate: %v, want ErrSignedOut", err)
		}
	}
	requireEnded(t, svc, theirs, t0, false)
	if n, m := sessionsOf(t, pool, me), sessionsOf(t, pool, them); n != 0 || m != 1 {
		t.Errorf("sessions: %d of the person and %d of the other, want 0 and 1", n, m)
	}
	// Again, with nothing left to end.
	if err := svc.SignOutEverywhere(t.Context(), me.ID); err != nil {
		t.Errorf("a second SignOutEverywhere: %v", err)
	}
	requireEnded(t, svc, theirs, t0, false)
}
