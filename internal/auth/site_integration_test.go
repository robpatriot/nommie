//go:build integration

package auth_test

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robpatriot/nommie/internal/auth"
	"github.com/robpatriot/nommie/internal/fakeidp"
	"github.com/robpatriot/nommie/internal/testdb"
)

const (
	clientID     = "test-client"
	clientSecret = "test-secret"
	// httpsHost is the name a site served over https is reached at. The
	// listener is plain http; a browser's transport maps the name to it.
	httpsHost = "nommie.test"
)

// A site is the sign-in endpoints behind the middleware, served beside a
// fake identity provider, both on real listeners.
type site struct {
	t    *testing.T
	pool *pgxpool.Pool
	svc  *auth.Service
	idp  *fakeidp.Provider
	// url is the public URL; direct is where the site is really listening.
	url, direct, idpURL string
	https               bool
}

type siteOptions struct {
	https     bool
	configure func(*auth.Config)
}

func newSite(t *testing.T, o siteOptions) *site {
	t.Helper()
	pool := testdb.New(t)
	siteSrv := httptest.NewUnstartedServer(nil)
	idpSrv := httptest.NewUnstartedServer(nil)
	t.Cleanup(siteSrv.Close)
	t.Cleanup(idpSrv.Close)

	s := &site{
		t: t, pool: pool, https: o.https,
		direct: "http://" + siteSrv.Listener.Addr().String(),
		idpURL: "http://" + idpSrv.Listener.Addr().String(),
	}
	s.url = s.direct
	if o.https {
		s.url = "https://" + httpsHost
	}

	cfg := baseConfig()
	cfg.PublicURL = s.url
	cfg.IssuerURL = s.idpURL
	cfg.ClientID = clientID
	cfg.ClientSecret = clientSecret
	if o.configure != nil {
		o.configure(&cfg)
	}
	s.svc = newService(t, pool, cfg)

	idp, err := fakeidp.New(s.idpURL, fakeidp.Client{ID: clientID, Secret: clientSecret, RedirectURL: s.url + auth.CallbackPath})
	if err != nil {
		t.Fatalf("fakeidp.New: %v", err)
	}
	s.idp = idp

	mux := http.NewServeMux()
	s.svc.Register(mux)
	mux.HandleFunc("GET /api/whoami", func(w http.ResponseWriter, r *http.Request) {
		user, err := auth.UserFrom(r.Context())
		switch {
		case errors.Is(err, auth.ErrSignedOut):
			w.WriteHeader(http.StatusUnauthorized)
		case err != nil:
			w.WriteHeader(http.StatusServiceUnavailable)
		default:
			_, _ = fmt.Fprintf(w, "id=%d email=%s name=%s admin=%t", user.ID, user.Email, user.DisplayName, user.Admin)
		}
	})
	mux.HandleFunc("GET /api/ping", func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, "pong")
	})
	mux.HandleFunc("POST /api/change", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, "page")
	})
	siteSrv.Config.Handler = s.svc.Middleware(mux)
	idpSrv.Config.Handler = idp
	siteSrv.Start()
	idpSrv.Start()
	return s
}

// hop is one response a browser received, redirects included.
type hop struct {
	method   string
	url      *url.URL
	status   int
	location string
	cookies  []*http.Cookie
}

type recorder struct {
	base http.RoundTripper
	hops []hop
}

func (r *recorder) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := r.base.RoundTrip(req)
	if err == nil {
		r.hops = append(r.hops, hop{
			method: req.Method, url: req.URL, status: resp.StatusCode,
			location: resp.Header.Get("Location"), cookies: resp.Cookies(),
		})
	}
	return resp, err
}

// find returns the last response from the path.
func (r *recorder) find(t testing.TB, path string) hop {
	t.Helper()
	for i := len(r.hops) - 1; i >= 0; i-- {
		if r.hops[i].url.Path == path {
			return r.hops[i]
		}
	}
	t.Fatalf("the browser received no response from %s", path)
	return hop{}
}

// sessionCookies lists every Set-Cookie of the session cookie that was not
// a deletion.
func (r *recorder) sessionCookiesSet() []*http.Cookie {
	var set []*http.Cookie
	for _, h := range r.hops {
		for _, c := range h.cookies {
			if isSessionCookie(c.Name) && c.Value != "" && c.MaxAge >= 0 {
				set = append(set, c)
			}
		}
	}
	return set
}

// toListener sends over base a request for the https host to the plain listener,
// leaving the request the client sees as it was.
type toListener struct {
	base   http.RoundTripper
	direct string
}

func (tl toListener) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Host != httpsHost {
		return tl.base.RoundTrip(req)
	}
	target, err := url.Parse(tl.direct)
	if err != nil {
		return nil, err
	}
	r2 := req.Clone(req.Context())
	r2.URL.Scheme = "http"
	r2.URL.Host = target.Host
	r2.Host = httpsHost
	resp, err := tl.base.RoundTrip(r2)
	if resp != nil {
		resp.Request = req
	}
	return resp, err
}

// A browser holds cookies and follows redirects, or stops at each.
type browser struct {
	s       *site
	jar     *cookiejar.Jar
	rec     *recorder
	follow  *http.Client
	stepper *http.Client
}

func (s *site) newBrowser() *browser {
	jar, err := cookiejar.New(nil)
	if err != nil {
		s.t.Fatal(err)
	}
	// Its own, since a parallel test's server that closes also closes the idle
	// connections of http.DefaultTransport, and an answer with no body that is
	// arriving on one is lost.
	transport := &http.Transport{}
	s.t.Cleanup(transport.CloseIdleConnections)
	var base http.RoundTripper = transport
	if s.https {
		base = toListener{base: transport, direct: s.direct}
	}
	rec := &recorder{base: base}
	return &browser{
		s: s, jar: jar, rec: rec,
		follow: &http.Client{Jar: jar, Transport: rec},
		stepper: &http.Client{
			Jar: jar, Transport: rec,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

type reply struct {
	status   int
	location string
	body     string
	url      *url.URL
}

func (b *browser) send(c *http.Client, req *http.Request) reply {
	b.s.t.Helper()
	resp, err := c.Do(req)
	if err != nil {
		b.s.t.Fatalf("%s %s: %v", req.Method, req.URL, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		b.s.t.Fatal(err)
	}
	return reply{status: resp.StatusCode, location: resp.Header.Get("Location"), body: string(body), url: resp.Request.URL}
}

func (b *browser) request(method, target string, mods ...func(*http.Request)) *http.Request {
	req, err := http.NewRequestWithContext(b.s.t.Context(), method, target, nil)
	if err != nil {
		b.s.t.Fatal(err)
	}
	for _, m := range mods {
		m(req)
	}
	return req
}

// get navigates, following redirects.
func (b *browser) get(target string, mods ...func(*http.Request)) reply {
	b.s.t.Helper()
	return b.send(b.follow, b.request(http.MethodGet, target, mods...))
}

// step makes one request and stops at a redirect.
func (b *browser) step(method, target string, mods ...func(*http.Request)) reply {
	b.s.t.Helper()
	return b.send(b.stepper, b.request(method, target, mods...))
}

func withCookie(c *http.Cookie) func(*http.Request) {
	return func(r *http.Request) { r.AddCookie(c) }
}

func (b *browser) signInURL(returnTo string) string {
	u := b.s.url + auth.SignInPath
	if returnTo != "" {
		u += "?" + url.Values{auth.ReturnParam: {returnTo}}.Encode()
	}
	return u
}

// begin starts an attempt and returns where the identity provider is asked.
func (b *browser) begin(returnTo string) string {
	b.s.t.Helper()
	r := b.step(http.MethodGet, b.signInURL(returnTo))
	if r.status < 300 || r.status > 399 || r.location == "" {
		b.s.t.Fatalf("sign-in answered %d with Location %q, want a redirect", r.status, r.location)
	}
	return r.location
}

// authorize visits the identity provider, which has been scripted, and
// returns the address it sends the browser back to.
func (b *browser) authorize(idpLocation string) string {
	b.s.t.Helper()
	r := b.step(http.MethodGet, idpLocation)
	if r.status < 300 || r.status > 399 || r.location == "" {
		b.s.t.Fatalf("the provider answered %d with Location %q, want a redirect", r.status, r.location)
	}
	return r.location
}

// signIn runs a whole sign-in that must succeed, ending where the browser
// lands. The test stops here if it fails: signed out, a browser still gets
// the answers of a successful sign-out, so a later check may not notice.
// t is the running test, which is not the site's when subtests share a site.
func (b *browser) signIn(t testing.TB, who fakeidp.Identity, returnTo string) reply {
	t.Helper()
	r := b.attemptSignIn(who, returnTo)
	reason := r.url.Query().Get(auth.ErrorParam)
	if reason != "" || b.session() == "" {
		t.Fatalf("sign-in failed: landed at %s with status %d, %s = %q, session cookie held: %t",
			r.url, r.status, auth.ErrorParam, reason, b.session() != "")
	}
	return r
}

// attemptSignIn runs a whole sign-in as the person the provider is scripted
// to answer as, ending where the browser lands, whether or not it succeeds.
func (b *browser) attemptSignIn(who fakeidp.Identity, returnTo string, faults ...fakeidp.Fault) reply {
	b.s.t.Helper()
	b.s.idp.SignInNext(who, faults...)
	return b.get(b.signInURL(returnTo))
}

// session returns the session cookie the browser holds.
func (b *browser) session() string {
	u, err := url.Parse(b.s.url)
	if err != nil {
		b.s.t.Fatal(err)
	}
	for _, c := range b.jar.Cookies(u) {
		if isSessionCookie(c.Name) {
			return c.Value
		}
	}
	return ""
}

// isSessionCookie accepts the session cookie under any of its names: bare,
// with a plain-http site's port after it, or with the prefix of an https
// site.
func isSessionCookie(name string) bool {
	return strings.HasPrefix(strings.TrimPrefix(name, auth.HostPrefix), auth.SessionCookie)
}

// sessionCookie returns the name of the session cookie on this site.
func (s *site) sessionCookie() string {
	return auth.SessionCookieName(s.url)
}

// attemptCookie returns the name of the cookie of a sign-in attempt on this
// site, when it is a plain-http one: the name ends with the site's port.
func (s *site) attemptCookie() string {
	u, err := url.Parse(s.url)
	if err != nil {
		s.t.Fatal(err)
	}
	return "nommie_sign_in_" + u.Port()
}

func person(subject, email string) fakeidp.Identity {
	return fakeidp.Identity{Subject: subject, Email: email, EmailVerified: true, Name: "Test Person"}
}
