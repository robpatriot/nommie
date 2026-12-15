//go:build integration

package auth_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/robpatriot/nommie/internal/auth"
	"github.com/robpatriot/nommie/internal/fakeidp"
)

// requireFailure checks that the last callback sent the browser to the home
// page with the reason, and that no session came of it.
func requireFailure(t *testing.T, b *browser, reason string) {
	t.Helper()
	cb := b.rec.find(t, auth.CallbackPath)
	if cb.status < 300 || cb.status > 399 {
		t.Fatalf("the callback answered %d, want a redirect", cb.status)
	}
	loc, err := url.Parse(cb.location)
	if err != nil {
		t.Fatalf("Location %q: %v", cb.location, err)
	}
	if loc.Host != "" || loc.Path != "/" {
		t.Errorf("the callback redirects to %q, want the home page", cb.location)
	}
	if got := loc.Query().Get(auth.ErrorParam); got != reason {
		t.Errorf("%s = %q, want %q", auth.ErrorParam, got, reason)
	}
	if set := b.rec.sessionCookiesSet(); len(set) != 0 {
		t.Errorf("a session cookie was set by a failed sign-in")
	}
	if got := b.session(); got != "" {
		t.Errorf("the browser holds a session after a failed sign-in")
	}
}

func TestSignInSucceeds(t *testing.T) {
	t.Parallel()
	s := newSite(t, siteOptions{})
	b := s.newBrowser()

	final := b.signIn(t, fakeidp.Identity{Subject: "sub-alice", Email: "  Alice@Example.TEST", EmailVerified: true, Name: "Alice"}, "/games/7?tab=scores#bids")
	if final.status != http.StatusOK {
		t.Fatalf("the sign-in ended with status %d", final.status)
	}
	if final.url.Path != "/games/7" || final.url.Query().Get("tab") != "scores" {
		t.Errorf("landed at %s, want /games/7?tab=scores", final.url)
	}

	cb := b.rec.find(t, auth.CallbackPath)
	if cb.status < 300 || cb.status > 399 {
		t.Errorf("the callback answered %d, want a redirect", cb.status)
	}
	if cb.location != "/games/7?tab=scores#bids" {
		t.Errorf("the callback redirects to %q, want the return address", cb.location)
	}
	set := b.rec.sessionCookiesSet()
	if len(set) != 1 {
		t.Fatalf("%d session cookies set, want 1", len(set))
	}
	c := set[0]
	if !c.HttpOnly {
		t.Error("the session cookie is not HttpOnly")
	}
	if c.SameSite != http.SameSiteLaxMode {
		t.Errorf("SameSite = %v, want Lax", c.SameSite)
	}
	if c.Secure {
		t.Error("the session cookie is Secure on a plain http site")
	}
	if c.Name != s.sessionCookie() {
		t.Errorf("cookie name %q on a plain http site, want %q", c.Name, s.sessionCookie())
	}
	if c.Path != "/" {
		t.Errorf("Path = %q, want /", c.Path)
	}
	if c.MaxAge != int(auth.AbsoluteLifetime.Seconds()) {
		t.Errorf("MaxAge = %d, want 90 days (%d)", c.MaxAge, int(auth.AbsoluteLifetime.Seconds()))
	}

	who := b.get(s.url + "/api/whoami")
	if who.status != http.StatusOK || !strings.Contains(who.body, "email=alice@example.test") || !strings.Contains(who.body, "name=Alice") {
		t.Errorf("whoami = %d %q", who.status, who.body)
	}
	if n := userCount(t, s.pool); n != 1 {
		t.Errorf("users = %d, want 1", n)
	}
	if n := sessionCount(t, s.pool); n != 1 {
		t.Errorf("sessions = %d, want 1", n)
	}
	// The token the browser holds is not what the database holds.
	if _, err := s.svc.Authenticate(t.Context(), c.Value, time.Now()); err != nil {
		t.Errorf("Authenticate(cookie): %v", err)
	}
	if n := count(t, s.pool, "SELECT count(*) FROM sessions WHERE token_hash = convert_to($1, 'UTF8')", c.Value); n != 0 {
		t.Error("the session token is stored as it is")
	}
}

func TestSessionCookieIsSecureOnHTTPS(t *testing.T) {
	t.Parallel()
	s := newSite(t, siteOptions{https: true})
	b := s.newBrowser()

	final := b.signIn(t, person("sub-1", "a@example.test"), "/lobby")
	if final.status != http.StatusOK || final.url.Path != "/lobby" {
		t.Fatalf("landed at %s with status %d, want /lobby", final.url, final.status)
	}
	set := b.rec.sessionCookiesSet()
	if len(set) != 1 {
		t.Fatalf("%d session cookies set, want 1", len(set))
	}
	c := set[0]
	if !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode {
		t.Errorf("session cookie Secure=%v HttpOnly=%v SameSite=%v, want Secure, HttpOnly and Lax", c.Secure, c.HttpOnly, c.SameSite)
	}
	if want := auth.HostPrefix + auth.SessionCookie; c.Name != want {
		t.Errorf("cookie name %q, want %q", c.Name, want)
	}
	if c.Path != "/" || c.Domain != "" {
		t.Errorf("Path=%q Domain=%q, want path / and no domain", c.Path, c.Domain)
	}
	if who := b.get(s.url + "/api/whoami"); who.status != http.StatusOK {
		t.Errorf("whoami = %d, want signed in", who.status)
	}
}

func TestHTTPSSiteIgnoresTheUnprefixedSessionCookie(t *testing.T) {
	t.Parallel()
	s := newSite(t, siteOptions{https: true})
	token, _ := mustSignIn(t, s.svc, verified("sub-1", "a@example.test"), time.Now(), "")
	b := s.newBrowser()
	whoami := func(name string) int {
		t.Helper()
		return b.step(http.MethodGet, s.url+"/api/whoami", withCookie(&http.Cookie{Name: name, Value: token})).status
	}
	if got := whoami(auth.HostPrefix + auth.SessionCookie); got != http.StatusOK {
		t.Errorf("token under the prefixed name: %d, want signed in", got)
	}
	if got := whoami(auth.SessionCookie); got != http.StatusUnauthorized {
		t.Errorf("token under the unprefixed name: %d, want 401", got)
	}
}

func TestHTTPSSignOutClearsThePrefixedCookie(t *testing.T) {
	t.Parallel()
	s := newSite(t, siteOptions{https: true})
	b := s.newBrowser()
	b.signIn(t, person("sub-1", "a@example.test"), "/")
	if r := b.step(http.MethodPost, s.url+auth.SignOutPath); r.status != http.StatusNoContent {
		t.Fatalf("sign-out answered %d, want 204", r.status)
	}
	cleared := false
	for _, c := range b.rec.find(t, auth.SignOutPath).cookies {
		if c.Name == auth.HostPrefix+auth.SessionCookie && c.MaxAge < 0 && c.Path == "/" && c.Domain == "" {
			cleared = true
		}
	}
	if !cleared {
		t.Error("sign-out did not clear the prefixed cookie")
	}
	if b.session() != "" {
		t.Error("the browser still holds the cookie")
	}
}

func TestSignInRedirectsToTheProvider(t *testing.T) {
	t.Parallel()
	s := newSite(t, siteOptions{})
	b := s.newBrowser()

	first := b.begin("")
	second := b.begin("")
	loc, err := url.Parse(first)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(first, s.idpURL+"/") {
		t.Errorf("redirected to %q, want the provider at %s", first, s.idpURL)
	}
	q := loc.Query()
	if got := q.Get("client_id"); got != clientID {
		t.Errorf("client_id = %q, want %q", got, clientID)
	}
	if got := q.Get("redirect_uri"); got != s.url+auth.CallbackPath {
		t.Errorf("redirect_uri = %q, want %q", got, s.url+auth.CallbackPath)
	}
	if got := q.Get("response_type"); got != "code" {
		t.Errorf("response_type = %q, want code", got)
	}
	if q.Get("code_challenge") == "" || q.Get("code_challenge_method") != "S256" {
		t.Errorf("no PKCE challenge: code_challenge=%q method=%q", q.Get("code_challenge"), q.Get("code_challenge_method"))
	}
	if q.Get("state") == "" {
		t.Error("no state")
	}
	other, err := url.Parse(second)
	if err != nil {
		t.Fatal(err)
	}
	if other.Query().Get("state") == q.Get("state") {
		t.Error("two attempts share a state")
	}
	if other.Query().Get("code_challenge") == q.Get("code_challenge") {
		t.Error("two attempts share a PKCE challenge")
	}

	// The attempt is kept in a short-lived cookie, and no session exists.
	var attempt *http.Cookie
	for _, h := range b.rec.hops {
		for _, c := range h.cookies {
			if c.Name == s.sessionCookie() {
				t.Errorf("sign-in set a session cookie")
			}
			attempt = c
		}
	}
	if attempt == nil {
		t.Fatal("sign-in set no cookie for the attempt")
	}
	if !attempt.HttpOnly || attempt.SameSite != http.SameSiteLaxMode {
		t.Errorf("attempt cookie HttpOnly=%v SameSite=%v, want HttpOnly and Lax", attempt.HttpOnly, attempt.SameSite)
	}
	if attempt.MaxAge != 600 {
		t.Errorf("attempt cookie MaxAge = %d, want 600 (ten minutes)", attempt.MaxAge)
	}
	if attempt.Name != s.attemptCookie() {
		t.Errorf("attempt cookie name %q on a plain http site, want %q", attempt.Name, s.attemptCookie())
	}
	if attempt.Path != "/" {
		t.Errorf("attempt cookie Path = %q, want /", attempt.Path)
	}
	if userCount(t, s.pool) != 0 || sessionCount(t, s.pool) != 0 {
		t.Error("starting a sign-in left rows behind")
	}
}

func TestAttemptCookieIsSecureOnHTTPS(t *testing.T) {
	t.Parallel()
	s := newSite(t, siteOptions{https: true})
	b := s.newBrowser()
	b.begin("")
	hop := b.rec.find(t, auth.SignInPath)
	if len(hop.cookies) != 1 {
		t.Fatalf("attempt cookies %+v, want one", hop.cookies)
	}
	c := hop.cookies[0]
	if c.Name != auth.HostPrefix+"nommie_sign_in" {
		t.Errorf("attempt cookie name %q, want %q", c.Name, auth.HostPrefix+"nommie_sign_in")
	}
	if !c.Secure || !c.HttpOnly || c.Path != "/" || c.Domain != "" {
		t.Errorf("attempt cookie Secure=%v HttpOnly=%v Path=%q Domain=%q, want Secure, HttpOnly, path / and no domain", c.Secure, c.HttpOnly, c.Path, c.Domain)
	}
}

func TestReturnAddressOverHTTP(t *testing.T) {
	t.Parallel()
	s := newSite(t, siteOptions{})
	cases := []struct{ name, returnTo, want string }{
		{"none", "", "/"},
		{"a page", "/games/12", "/games/12"},
		{"a page with a query", "/games/12?tab=a", "/games/12?tab=a"},
		{"another site", "https://evil.test/", "/"},
		{"protocol-relative", "//evil.test/x", "/"},
		{"backslash", "/\\evil.test", "/"},
		{"under the api", "/api/auth/sign-out", "/"},
		{"script", "javascript:alert(1)", "/"},
		{"dot-dot segment", "/games/../admin", "/"},
		{"encoded dot-dot segment", "/games/%2e%2e/admin", "/"},
		{"dot segment", "/./games", "/"},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b := s.newBrowser()
			final := b.signIn(t, person("sub-"+tc.name, "p"+string(rune('a'+i))+"@example.test"), tc.returnTo)
			if final.status != http.StatusOK {
				t.Fatalf("ended with status %d", final.status)
			}
			if got := b.rec.find(t, auth.CallbackPath).location; got != tc.want {
				t.Errorf("redirected to %q, want %q", got, tc.want)
			}
		})
	}
}

func TestSignInFailures(t *testing.T) {
	t.Parallel()
	restrict := func(cfg *auth.Config) { cfg.Allowlist = allowlist(t, "someone.else@example.test") }
	cases := []struct {
		name      string
		configure func(*auth.Config)
		who       fakeidp.Identity
		faults    []fakeidp.Fault
		want      string
	}{
		{"declined", nil, person("s", "a@example.test"), []fakeidp.Fault{fakeidp.Denied}, auth.SignInCancelled},
		{"provider error", nil, person("s", "a@example.test"), []fakeidp.Fault{fakeidp.ServerError}, auth.SignInFailed},
		{"wrong nonce", nil, person("s", "a@example.test"), []fakeidp.Fault{fakeidp.WrongNonce}, auth.SignInFailed},
		{"wrong audience", nil, person("s", "a@example.test"), []fakeidp.Fault{fakeidp.WrongAudience}, auth.SignInFailed},
		{"wrong issuer", nil, person("s", "a@example.test"), []fakeidp.Fault{fakeidp.WrongIssuer}, auth.SignInFailed},
		{"expired token", nil, person("s", "a@example.test"), []fakeidp.Fault{fakeidp.Expired}, auth.SignInFailed},
		{"bad signature", nil, person("s", "a@example.test"), []fakeidp.Fault{fakeidp.BadSignature}, auth.SignInFailed},
		{"no identity token", nil, person("s", "a@example.test"), []fakeidp.Fault{fakeidp.NoIDToken}, auth.SignInFailed},
		{"token endpoint down", nil, person("s", "a@example.test"), []fakeidp.Fault{fakeidp.TokenEndpointDown}, auth.SignInFailed},
		{"not on the allowlist", restrict, person("s", "a@example.test"), nil, auth.SignInRestricted},
		{"unverified and not on the allowlist", restrict, fakeidp.Identity{Subject: "s", Email: "a@example.test", EmailVerified: false}, nil, auth.SignInUnverified},
		{"unverified email", nil, fakeidp.Identity{Subject: "s", Email: "a@example.test", EmailVerified: false}, nil, auth.SignInUnverified},
		{"no usable email", nil, person("s", "not-an-email"), nil, auth.SignInFailed},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := newSite(t, siteOptions{configure: tc.configure})
			b := s.newBrowser()
			final := b.attemptSignIn(tc.who, "/games/9", tc.faults...)
			if final.url.Path != "/" || final.url.Query().Get(auth.ErrorParam) != tc.want {
				t.Errorf("landed at %s, want /?%s=%s", final.url, auth.ErrorParam, tc.want)
			}
			requireFailure(t, b, tc.want)
			if userCount(t, s.pool) != 0 || sessionCount(t, s.pool) != 0 {
				t.Error("a failed sign-in left rows behind")
			}
		})
	}
}

func TestFailedSignInChangesNoAccount(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		who    fakeidp.Identity
		faults []fakeidp.Fault
	}{
		{"unverified", fakeidp.Identity{Subject: "sub-1", Email: "changed@example.test", EmailVerified: false}, nil},
		{"wrong nonce", person("sub-1", "changed@example.test"), []fakeidp.Fault{fakeidp.WrongNonce}},
		{"bad signature", person("sub-1", "changed@example.test"), []fakeidp.Fault{fakeidp.BadSignature}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := newSite(t, siteOptions{})
			if _, _, err := s.svc.SignIn(t.Context(), verified("sub-1", "original@example.test"), time.Now(), ""); err != nil {
				t.Fatal(err)
			}
			b := s.newBrowser()
			b.attemptSignIn(tc.who, "/", tc.faults...)
			if n := count(t, s.pool, "SELECT count(*) FROM users WHERE subject = 'sub-1' AND email = 'original@example.test'"); n != 1 {
				t.Error("a failed sign-in changed the account")
			}
			if n := sessionCount(t, s.pool); n != 1 {
				t.Errorf("sessions = %d, want only the earlier one", n)
			}
			if b.session() != "" {
				t.Error("the browser holds a session")
			}
		})
	}
}

func TestCallbackWithNoAttempt(t *testing.T) {
	t.Parallel()
	s := newSite(t, siteOptions{})
	b := s.newBrowser()
	r := b.step(http.MethodGet, s.url+auth.CallbackPath+"?code=anything&state=anything")
	if r.status < 300 || r.status > 399 {
		t.Fatalf("status %d, want a redirect", r.status)
	}
	requireFailure(t, b, auth.SignInFailed)
	if userCount(t, s.pool) != 0 || sessionCount(t, s.pool) != 0 {
		t.Error("rows were created")
	}
}

func TestCallbackWithTheWrongState(t *testing.T) {
	t.Parallel()
	for _, state := range []string{"wrong-state", ""} {
		t.Run("state="+state, func(t *testing.T) {
			t.Parallel()
			s := newSite(t, siteOptions{})
			b := s.newBrowser()
			s.idp.SignInNext(person("sub-1", "a@example.test"))
			cb, err := url.Parse(b.authorize(b.begin("/games/1")))
			if err != nil {
				t.Fatal(err)
			}
			q := cb.Query()
			q.Set("state", state)
			cb.RawQuery = q.Encode()
			b.step(http.MethodGet, cb.String())
			requireFailure(t, b, auth.SignInFailed)
			if userCount(t, s.pool) != 0 || sessionCount(t, s.pool) != 0 {
				t.Error("rows were created")
			}
		})
	}
}

func TestCallbackWithTheStateOfAnotherBrowser(t *testing.T) {
	t.Parallel()
	s := newSite(t, siteOptions{})
	victim, attacker := s.newBrowser(), s.newBrowser()
	s.idp.SignInNext(person("sub-1", "a@example.test"))
	cb := attacker.authorize(attacker.begin("/"))
	// The attacker's answer is delivered to a browser that began its own
	// attempt.
	victim.begin("/")
	victim.step(http.MethodGet, cb)
	requireFailure(t, victim, auth.SignInFailed)
	if sessionCount(t, s.pool) != 0 {
		t.Error("a session was created")
	}
}

func TestSecondAttemptReplacesTheFirst(t *testing.T) {
	t.Parallel()
	t.Run("the first no longer completes", func(t *testing.T) {
		t.Parallel()
		s := newSite(t, siteOptions{})
		b := s.newBrowser()
		first := b.begin("/one")
		b.begin("/two")
		s.idp.SignInNext(person("sub-1", "a@example.test"))
		b.step(http.MethodGet, b.authorize(first))
		requireFailure(t, b, auth.SignInFailed)
		if sessionCount(t, s.pool) != 0 {
			t.Error("a session was created")
		}
	})
	t.Run("the second completes", func(t *testing.T) {
		t.Parallel()
		s := newSite(t, siteOptions{})
		b := s.newBrowser()
		b.begin("/one")
		second := b.begin("/two")
		s.idp.SignInNext(person("sub-1", "a@example.test"))
		r := b.step(http.MethodGet, b.authorize(second))
		if r.location != "/two" {
			t.Errorf("redirected to %q, want /two", r.location)
		}
		if b.session() == "" {
			t.Error("no session")
		}
	})
}

func TestCallbackCannotBeReplayed(t *testing.T) {
	t.Parallel()
	s := newSite(t, siteOptions{})
	b := s.newBrowser()
	s.idp.SignInNext(person("sub-1", "a@example.test"))
	cbLocation := b.authorize(b.begin("/"))
	cbURL, err := url.Parse(cbLocation)
	if err != nil {
		t.Fatal(err)
	}
	var attempt []*http.Cookie
	for _, c := range b.jar.Cookies(cbURL) {
		if c.Name != s.sessionCookie() {
			attempt = append(attempt, c)
		}
	}
	if len(attempt) == 0 {
		t.Fatal("the browser holds no attempt cookie")
	}

	first := b.step(http.MethodGet, cbLocation)
	if first.location != "/" || b.session() == "" {
		t.Fatalf("the first callback: Location %q, session %q", first.location, b.session())
	}
	signedIn := b.session()

	// The same browser, once the attempt cookie has been used up.
	b.step(http.MethodGet, cbLocation)
	requireFailureKeeping(t, b, auth.SignInFailed)

	// Another browser that presents the attempt cookie it copied.
	thief := s.newBrowser()
	thief.step(http.MethodGet, cbLocation, func(r *http.Request) {
		for _, c := range attempt {
			r.AddCookie(c)
		}
	})
	requireFailure(t, thief, auth.SignInFailed)

	if n := sessionCount(t, s.pool); n != 1 {
		t.Errorf("sessions = %d, want 1", n)
	}
	if n := userCount(t, s.pool); n != 1 {
		t.Errorf("users = %d, want 1", n)
	}
	if _, err := s.svc.Authenticate(t.Context(), signedIn, time.Now()); err != nil {
		t.Errorf("the session of the first callback: %v", err)
	}
}

// requireFailureKeeping is requireFailure for a browser that was already
// signed in: it checks the redirect only.
func requireFailureKeeping(t *testing.T, b *browser, reason string) {
	t.Helper()
	cb := b.rec.find(t, auth.CallbackPath)
	loc, err := url.Parse(cb.location)
	if err != nil {
		t.Fatal(err)
	}
	if loc.Path != "/" || loc.Query().Get(auth.ErrorParam) != reason {
		t.Errorf("the callback redirects to %q, want /?%s=%s", cb.location, auth.ErrorParam, reason)
	}
}

func TestSignInWhenTheProviderIsDown(t *testing.T) {
	t.Parallel()
	down := func(cfg *auth.Config) {
		// Nothing listens at this address once its server is closed.
		dead := newClosedServerURL(t)
		cfg.IssuerURL = dead
	}
	s := newSite(t, siteOptions{configure: down})
	b := s.newBrowser()
	final := b.get(b.signInURL("/games/1"))
	if final.url.Path != "/" || final.url.Query().Get(auth.ErrorParam) != auth.SignInFailed {
		t.Errorf("landed at %s, want /?%s=%s", final.url, auth.ErrorParam, auth.SignInFailed)
	}
	if b.session() != "" || sessionCount(t, s.pool) != 0 {
		t.Error("a session came of a sign-in with the provider down")
	}
	// The site itself works: nothing needed the provider to start.
	if r := b.get(s.url + "/api/ping"); r.status != http.StatusOK {
		t.Errorf("ping = %d", r.status)
	}
}

func TestSignInWhenTheDatabaseIsDown(t *testing.T) {
	t.Parallel()
	s := newSite(t, siteOptions{})
	b := s.newBrowser()
	s.idp.SignInNext(person("sub-1", "a@example.test"))
	cb := b.authorize(b.begin("/"))
	s.pool.Close()
	b.step(http.MethodGet, cb)
	requireFailure(t, b, auth.SignInFailed)
}

func TestSignInAgainEndsTheSessionHeld(t *testing.T) {
	t.Parallel()
	s := newSite(t, siteOptions{})
	b := s.newBrowser()
	b.signIn(t, person("sub-1", "a@example.test"), "/")
	first := b.session()
	b.signIn(t, person("sub-1", "a@example.test"), "/")
	second := b.session()
	if first == "" || second == "" || first == second {
		t.Fatalf("sessions %q then %q, want two different ones", first, second)
	}
	if _, err := s.svc.Authenticate(t.Context(), first, time.Now()); err == nil {
		t.Error("the first session still works")
	}
	if _, err := s.svc.Authenticate(t.Context(), second, time.Now()); err != nil {
		t.Errorf("the second session: %v", err)
	}
	if n := sessionCount(t, s.pool); n != 1 {
		t.Errorf("sessions = %d, want 1", n)
	}
	if n := userCount(t, s.pool); n != 1 {
		t.Errorf("users = %d, want 1", n)
	}
}

func TestSignOutOverHTTP(t *testing.T) {
	t.Parallel()
	s := newSite(t, siteOptions{})
	b := s.newBrowser()
	b.signIn(t, person("sub-1", "a@example.test"), "/")
	token := b.session()

	r := b.step(http.MethodPost, s.url+auth.SignOutPath)
	if r.status != http.StatusNoContent {
		t.Fatalf("sign-out answered %d, want 204", r.status)
	}
	hop := b.rec.find(t, auth.SignOutPath)
	var cleared bool
	for _, c := range hop.cookies {
		if c.Name == s.sessionCookie() && (c.MaxAge < 0 || c.Value == "") {
			cleared = true
		}
	}
	if !cleared {
		t.Errorf("sign-out did not clear the cookie: %+v", hop.cookies)
	}
	if b.session() != "" {
		t.Error("the browser still holds the cookie")
	}
	if _, err := s.svc.Authenticate(t.Context(), token, time.Now()); err == nil {
		t.Error("the session survives sign-out")
	}
	if who := b.get(s.url + "/api/whoami"); who.status != http.StatusUnauthorized {
		t.Errorf("whoami after sign-out = %d, want 401", who.status)
	}
	if n := sessionCount(t, s.pool); n != 0 {
		t.Errorf("sessions = %d, want 0", n)
	}
	if n := userCount(t, s.pool); n != 1 {
		t.Errorf("users = %d, want 1", n)
	}
	// Again, with the cookie gone.
	if r := b.step(http.MethodPost, s.url+auth.SignOutPath); r.status != http.StatusNoContent {
		t.Errorf("second sign-out answered %d, want 204", r.status)
	}
}

func TestSignOutWhenNobodyIsSignedIn(t *testing.T) {
	t.Parallel()
	s := newSite(t, siteOptions{})
	b := s.newBrowser()
	if r := b.step(http.MethodPost, s.url+auth.SignOutPath); r.status != http.StatusNoContent {
		t.Errorf("without a cookie: %d, want 204", r.status)
	}
	unknown := withCookie(&http.Cookie{Name: s.sessionCookie(), Value: "no-such-session"})
	if r := b.step(http.MethodPost, s.url+auth.SignOutPath, unknown); r.status != http.StatusNoContent {
		t.Errorf("with an unknown session: %d, want 204", r.status)
	}
}

func TestCrossSiteRequests(t *testing.T) {
	t.Parallel()
	s := newSite(t, siteOptions{})
	token, _ := mustSignIn(t, s.svc, verified("sub-1", "a@example.test"), time.Now(), "")
	b := s.newBrowser()
	do := func(method, path string, headers map[string]string, host string) int {
		t.Helper()
		mods := []func(*http.Request){
			withCookie(&http.Cookie{Name: s.sessionCookie(), Value: token}),
			func(r *http.Request) {
				for k, v := range headers {
					r.Header.Set(k, v)
				}
				if host != "" {
					r.Host = host
				}
			},
		}
		return b.step(method, s.url+path, mods...).status
	}
	cross := map[string]string{"Sec-Fetch-Site": "cross-site"}

	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch} {
		if got := do(method, "/api/change", cross, ""); got != http.StatusForbidden {
			t.Errorf("%s with Sec-Fetch-Site: cross-site = %d, want 403", method, got)
		}
	}
	if got := do(http.MethodPost, "/api/change", map[string]string{"Origin": "https://evil.test"}, ""); got != http.StatusForbidden {
		t.Errorf("POST with another Origin = %d, want 403", got)
	}
	if got := do(http.MethodPost, auth.SignOutPath, cross, ""); got != http.StatusForbidden {
		t.Errorf("cross-site sign-out = %d, want 403", got)
	}
	if _, err := s.svc.Authenticate(t.Context(), token, time.Now()); err != nil {
		t.Errorf("a refused sign-out ended the session: %v", err)
	}

	if got := do(http.MethodPost, "/api/change", map[string]string{"Sec-Fetch-Site": "same-origin"}, ""); got != http.StatusNoContent {
		t.Errorf("same-origin POST = %d, want 204", got)
	}
	if got := do(http.MethodPost, "/api/change", map[string]string{"Origin": s.url}, ""); got != http.StatusNoContent {
		t.Errorf("POST from the public origin = %d, want 204", got)
	}
	if got := do(http.MethodPost, "/api/change", nil, ""); got != http.StatusNoContent {
		t.Errorf("POST with neither header = %d, want 204", got)
	}
	// Behind a proxy the host the server sees may not be the public one; the
	// public origin is trusted whatever it is.
	if got := do(http.MethodPost, "/api/change", map[string]string{"Origin": s.url}, "proxy.internal"); got != http.StatusNoContent {
		t.Errorf("POST from the public origin through a proxy = %d, want 204", got)
	}

	for _, method := range []string{http.MethodGet, http.MethodHead, http.MethodOptions} {
		if got := do(method, "/api/ping", cross, ""); got == http.StatusForbidden {
			t.Errorf("%s with Sec-Fetch-Site: cross-site = 403, want it let through", method)
		}
		if got := do(method, "/api/ping", map[string]string{"Origin": "https://evil.test"}, ""); got == http.StatusForbidden {
			t.Errorf("%s with another Origin = 403, want it let through", method)
		}
	}
}

func TestUserFromBehindTheMiddleware(t *testing.T) {
	t.Parallel()
	s := newSite(t, siteOptions{})
	b := s.newBrowser()
	now := time.Now()

	whoami := func(token string) reply {
		t.Helper()
		var mods []func(*http.Request)
		if token != "" {
			mods = append(mods, withCookie(&http.Cookie{Name: s.sessionCookie(), Value: token}))
		}
		return b.step(http.MethodGet, s.url+"/api/whoami", mods...)
	}

	live, user := mustSignIn(t, s.svc, verified("sub-live", "live@example.test"), now, "")
	r := whoami(live)
	if r.status != http.StatusOK || !strings.Contains(r.body, "email=live@example.test") {
		t.Errorf("signed in: %d %q", r.status, r.body)
	}
	if want := "id=" + itoa(int64(user.ID)); !strings.Contains(r.body, want) {
		t.Errorf("signed in: %q does not hold %q", r.body, want)
	}

	if got := whoami("").status; got != http.StatusUnauthorized {
		t.Errorf("no cookie: %d, want 401", got)
	}
	if got := whoami("no-such-session").status; got != http.StatusUnauthorized {
		t.Errorf("unknown session: %d, want 401", got)
	}

	// Ended sessions, made by signing in at instants in the past.
	idle, _ := mustSignIn(t, s.svc, verified("sub-idle", "idle@example.test"), now.Add(-15*day), "")
	if got := whoami(idle).status; got != http.StatusUnauthorized {
		t.Errorf("idle for over 14 days: %d, want 401", got)
	}
	old, _ := mustSignIn(t, s.svc, verified("sub-old", "old@example.test"), now.Add(-100*day), "")
	if got := whoami(old).status; got != http.StatusUnauthorized {
		t.Errorf("over 90 days old: %d, want 401", got)
	}

	// Signed out is not an error of the request: other calls go on.
	if got := b.step(http.MethodGet, s.url+"/api/ping").status; got != http.StatusOK {
		t.Errorf("a call that needs no user, signed out: %d, want 200", got)
	}
}

func TestUserFromWhenTheDatabaseIsDown(t *testing.T) {
	t.Parallel()
	s := newSite(t, siteOptions{})
	token, _ := mustSignIn(t, s.svc, verified("sub-1", "a@example.test"), time.Now(), "")
	b := s.newBrowser()
	s.pool.Close()

	r := b.step(http.MethodGet, s.url+"/api/whoami", withCookie(&http.Cookie{Name: s.sessionCookie(), Value: token}))
	if r.status == http.StatusUnauthorized {
		t.Error("an unreachable database was answered as signed out")
	}
	if r.status != http.StatusServiceUnavailable {
		t.Errorf("whoami = %d, want the handler's unavailable answer 503", r.status)
	}
	// Calls that need no user still work.
	if got := b.step(http.MethodGet, s.url+"/api/ping").status; got != http.StatusOK {
		t.Errorf("ping = %d, want 200", got)
	}
}
