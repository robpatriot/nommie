//go:build integration

package api_test

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"connectrpc.com/connect"

	"github.com/robpatriot/nommie/internal/account"
	"github.com/robpatriot/nommie/internal/api"
	"github.com/robpatriot/nommie/internal/auth"
	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
	"github.com/robpatriot/nommie/internal/ratelimit"
)

// apiServer serves api.NewHandler behind the trace middleware.
func apiServer(t *testing.T, a *accounts, limits api.Limits, proxies ratelimit.Proxies) (*httptest.Server, *sink) {
	t.Helper()
	logs := &sink{}
	h := api.NewHandler(api.Config{Log: slogTo(logs), Auth: a.svc, Accounts: account.New(a.pool), Proxies: proxies, Limits: limits})
	return start(t, h), logs
}

func generous() api.Limits {
	return api.Limits{Calls: roomy, SignIn: roomy, StreamsPerUser: manyStreams, StreamsPerAddress: manyStreams}
}

func TestGetMeReturnsTheSignedInUser(t *testing.T) {
	t.Parallel()
	a := newAccounts(t, func(c *auth.Config) { c.AdminEmail = "boss@example.test" })
	srv, _ := apiServer(t, a, generous(), ratelimit.Proxies{})
	base := srv.URL + api.Prefix

	cases := []struct {
		name, subject, email, display string
		admin                         bool
	}{
		{"an ordinary user", "sub-alice", "alice@example.test", "Alice", false},
		{"the admin", "sub-boss", "boss@example.test", "Boss", true},
	}
	for _, c := range cases {
		token, user := a.signIn(c.subject, c.email, c.display)
		res, err := callUnary(t, base, srv.Client(), cookie(token))
		if err != nil {
			t.Fatalf("%s: GetMe: %v", c.name, err)
		}
		got := res.Msg.GetUser()
		if got.GetId() != int64(user.ID) {
			t.Errorf("%s: id = %d, want %d", c.name, got.GetId(), int64(user.ID))
		}
		if got.GetDisplayName() != c.display {
			t.Errorf("%s: display name = %q, want %q", c.name, got.GetDisplayName(), c.display)
		}
		if got.GetAdmin() != c.admin {
			t.Errorf("%s: admin = %v, want %v", c.name, got.GetAdmin(), c.admin)
		}
	}
}

func TestGetMeAnswersEachUserWithTheirOwnRecord(t *testing.T) {
	t.Parallel()
	a := newAccounts(t, nil)
	srv, _ := apiServer(t, a, generous(), ratelimit.Proxies{})
	tokenA, userA := a.signIn("sub-a", "a@example.test", "Ann")
	tokenB, userB := a.signIn("sub-b", "b@example.test", "Bea")
	for _, c := range []struct {
		token string
		id    int64
		name  string
	}{{tokenA, int64(userA.ID), "Ann"}, {tokenB, int64(userB.ID), "Bea"}} {
		res, err := callUnary(t, srv.URL+api.Prefix, srv.Client(), cookie(c.token))
		if err != nil {
			t.Fatal(err)
		}
		if res.Msg.GetUser().GetId() != c.id || res.Msg.GetUser().GetDisplayName() != c.name {
			t.Errorf("got %v, want id %d name %s", res.Msg.GetUser(), c.id, c.name)
		}
	}
	if userA.ID == userB.ID {
		t.Error("two people have one id")
	}
}

func TestGetMeSignedOutIsUnauthenticated(t *testing.T) {
	t.Parallel()
	a := newAccounts(t, nil)
	srv, _ := apiServer(t, a, generous(), ratelimit.Proxies{})
	base := srv.URL + api.Prefix
	want := failure{connect.CodeUnauthenticated, nommiev1.ErrorCode_ERROR_CODE_UNAUTHENTICATED, nil}

	gone, _ := a.signIn("sub-gone", "gone@example.test", "Gone")
	if err := a.svc.SignOut(t.Context(), gone); err != nil {
		t.Fatal(err)
	}
	for name, header := range map[string]http.Header{
		"no cookie":            nil,
		"an unknown session":   cookie("not-a-session-token"),
		"an empty cookie":      cookie(""),
		"a different cookie":   {"Cookie": {"other=value"}},
		"a session signed out": cookie(gone),
	} {
		t.Run(name, func(t *testing.T) {
			_, err := callUnary(t, base, srv.Client(), header)
			requireFailure(t, err, metaOf(t, err), want)
		})
	}
}

// A session that ended is signed out, and the call refuses it so.
func TestGetMeWithAnEndedSessionIsUnauthenticated(t *testing.T) {
	t.Parallel()
	a := newAccounts(t, nil)
	srv, _ := apiServer(t, a, generous(), ratelimit.Proxies{})
	// Signed in long before the idle lifetime, so the session has ended.
	long := time.Now().Add(-auth.IdleLifetime - time.Hour)
	token, _, err := a.svc.SignIn(t.Context(), auth.Identity{
		Subject: "sub-old", Email: "old@example.test", EmailVerified: true,
	}, long, "")
	if err != nil {
		t.Fatal(err)
	}
	_, err = callUnary(t, srv.URL+api.Prefix, srv.Client(), cookie(token))
	requireFailure(t, err, metaOf(t, err), failure{connect.CodeUnauthenticated, nommiev1.ErrorCode_ERROR_CODE_UNAUTHENTICATED, nil})
}

// A session that could not be looked up is never answered as signed out.
func TestGetMeWhenTheSessionCannotBeLookedUpIsUnavailable(t *testing.T) {
	t.Parallel()
	a := newAccounts(t, nil)
	srv, logs := apiServer(t, a, generous(), ratelimit.Proxies{})
	token, _ := a.signIn("sub-1", "one@example.test", "One")
	a.pool.Close()

	_, err := callUnary(t, srv.URL+api.Prefix, srv.Client(), cookie(token))
	header := metaOf(t, err)
	detail := requireFailure(t, err, header, failure{connect.CodeUnavailable, nommiev1.ErrorCode_ERROR_CODE_SERVICE_UNAVAILABLE, nil})
	requireNoLeak(t, err, header, detail, "pool")
	requireLoggedOnce(t, logs, "SERVICE_UNAVAILABLE")
}

// from names the address a call comes from, through the trusted proxy that
// the test's loopback connection is.
func from(addr string, token string) http.Header {
	h := http.Header{}
	if token != "" {
		h = cookie(token)
	}
	h.Set(ratelimit.ForwardedHeader, addr)
	return h
}

func privateProxies(t *testing.T) ratelimit.Proxies {
	t.Helper()
	p, err := ratelimit.ParseProxies("private")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func requireRateLimited(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("a call over the limit succeeded")
	}
	requireFailure(t, err, metaOf(t, err), failure{
		connect.CodeResourceExhausted, nommiev1.ErrorCode_ERROR_CODE_RATE_LIMITED,
		map[string]string{api.RetryAfterParam: detail3600(t, err)},
	})
}

// Everyone at one address shares its count, signed in or not, whichever
// session they hold.
func TestCallsAtOneAddressShareOneCount(t *testing.T) {
	t.Parallel()
	a := newAccounts(t, nil)
	srv, logs := apiServer(t, a, api.Limits{Calls: slow(4), SignIn: roomy, StreamsPerUser: manyStreams, StreamsPerAddress: manyStreams}, privateProxies(t))
	base := srv.URL + api.Prefix
	tokenA, _ := a.signIn("sub-a", "a@example.test", "Ann")
	tokenB, _ := a.signIn("sub-b", "b@example.test", "Bea")
	const addr = "203.0.113.1"

	// Two different sessions and a signed-out caller, one address.
	if _, err := callUnary(t, base, srv.Client(), from(addr, tokenA)); err != nil {
		t.Fatalf("first session: %v", err)
	}
	if _, err := callUnary(t, base, srv.Client(), from(addr, tokenB)); err != nil {
		t.Fatalf("second session: %v", err)
	}
	_, err := callUnary(t, base, srv.Client(), from(addr, ""))
	requireFailure(t, err, metaOf(t, err), failure{connect.CodeUnauthenticated, nommiev1.ErrorCode_ERROR_CODE_UNAUTHENTICATED, nil})
	if _, err := callUnary(t, base, srv.Client(), from(addr, tokenA)); err != nil {
		t.Fatalf("fourth call of the address: %v", err)
	}

	// Four have been counted: whoever calls next is over the limit.
	for name, token := range map[string]string{
		"first session": tokenA, "second session": tokenB, "signed out": "", "a made-up cookie": "made-up",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := callUnary(t, base, srv.Client(), from(addr, token))
			requireRateLimited(t, err)
		})
	}
	if n := len(logs.about(getMe)); n < 5 {
		t.Errorf("%d lines for the refused calls", n)
	}

	// Another address has a count of its own.
	if _, err := callUnary(t, base, srv.Client(), from("203.0.113.2", tokenA)); err != nil {
		t.Errorf("a caller at another address was refused: %v", err)
	}
}

func TestCallsAtDifferentAddressesAreCountedApart(t *testing.T) {
	t.Parallel()
	a := newAccounts(t, nil)
	srv, _ := apiServer(t, a, api.Limits{Calls: slow(1), SignIn: roomy, StreamsPerUser: manyStreams, StreamsPerAddress: manyStreams}, privateProxies(t))
	base := srv.URL + api.Prefix
	token, _ := a.signIn("sub-a", "a@example.test", "Ann")

	if _, err := callUnary(t, base, srv.Client(), from("203.0.113.1", token)); err != nil {
		t.Fatal(err)
	}
	_, err := callUnary(t, base, srv.Client(), from("203.0.113.1", token))
	requireRateLimited(t, err)
	// The same session at another address.
	if _, err := callUnary(t, base, srv.Client(), from("203.0.113.2", token)); err != nil {
		t.Errorf("the same session at another address was refused: %v", err)
	}
	// IPv4 neighbours do not share a count.
	if _, err := callUnary(t, base, srv.Client(), from("203.0.113.3", token)); err != nil {
		t.Errorf("an IPv4 neighbour was refused: %v", err)
	}
	// An IPv6 /64 does.
	if _, err := callUnary(t, base, srv.Client(), from("2001:db8:1:2::1", token)); err != nil {
		t.Fatal(err)
	}
	_, err = callUnary(t, base, srv.Client(), from("2001:db8:1:2::2", token))
	requireRateLimited(t, err)
	if _, err := callUnary(t, base, srv.Client(), from("2001:db8:1:3::1", token)); err != nil {
		t.Errorf("an address in another /64 was refused: %v", err)
	}
}

func TestADifferentSessionDoesNotEscapeTheLimit(t *testing.T) {
	t.Parallel()
	a := newAccounts(t, nil)
	srv, _ := apiServer(t, a, api.Limits{Calls: slow(1), SignIn: roomy, StreamsPerUser: manyStreams, StreamsPerAddress: manyStreams}, ratelimit.Proxies{})
	base := srv.URL + api.Prefix
	tokenA, _ := a.signIn("sub-a", "a@example.test", "Ann")
	tokenB, _ := a.signIn("sub-b", "b@example.test", "Bea")
	if _, err := callUnary(t, base, srv.Client(), cookie(tokenA)); err != nil {
		t.Fatal(err)
	}
	_, err := callUnary(t, base, srv.Client(), cookie(tokenB))
	requireRateLimited(t, err)
}

// signInRequest makes the i-th of a run of requests to the sign-in endpoints,
// alternating between two that the server answers without leaving itself: a
// sign-out, and the callback of an attempt nobody made.
func signInRequest(t *testing.T, srv *httptest.Server, i int, forwarded string) *http.Response {
	t.Helper()
	method, path := http.MethodPost, auth.SignOutPath
	if i%2 == 1 {
		method, path = http.MethodGet, auth.CallbackPath
	}
	req, err := http.NewRequestWithContext(t.Context(), method, srv.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if forwarded != "" {
		req.Header.Set(ratelimit.ForwardedHeader, forwarded)
	}
	client := *srv.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	return res
}

func TestSignInEndpointsAreLimitedByAddressWithTheirOwnLimit(t *testing.T) {
	t.Parallel()
	a := newAccounts(t, nil)
	proxies, err := ratelimit.ParseProxies("private")
	if err != nil {
		t.Fatal(err)
	}
	srv, _ := apiServer(t, a, api.Limits{
		Calls:             roomy,
		SignIn:            ratelimit.Limit{Burst: 3, Every: 90 * time.Second},
		StreamsPerUser:    manyStreams,
		StreamsPerAddress: manyStreams,
	}, proxies)

	// The endpoints share one count per address, and the proxy names it.
	for i := range 3 {
		if res := signInRequest(t, srv, i, "203.0.113.1"); res.StatusCode == http.StatusTooManyRequests {
			t.Fatalf("request %d within the burst was refused", i)
		}
	}
	res := signInRequest(t, srv, 3, "203.0.113.1")
	if res.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("status %d over the burst, want 429", res.StatusCode)
	}
	wait, err := strconv.Atoi(res.Header.Get("Retry-After"))
	if err != nil || wait < 1 || wait > 90 {
		t.Errorf("Retry-After = %q, want whole seconds from 1 to 90", res.Header.Get("Retry-After"))
	}
	if got := res.Header.Get("X-Trace-Id"); got == "" {
		t.Error("the 429 carries no trace id")
	}

	// Another address has its own count.
	if res := signInRequest(t, srv, 0, "203.0.113.2"); res.StatusCode == http.StatusTooManyRequests {
		t.Error("a second address was refused")
	}

	// The call limit is separate: the sign-in limit being spent does not
	// touch the calls, which here are not limited.
	_, err = callUnary(t, srv.URL+api.Prefix, srv.Client(), http.Header{ratelimit.ForwardedHeader: {"203.0.113.1"}})
	requireFailure(t, err, metaOf(t, err), failure{connect.CodeUnauthenticated, nommiev1.ErrorCode_ERROR_CODE_UNAUTHENTICATED, nil})
}

func TestTheCallLimitDoesNotSpendTheSignInLimit(t *testing.T) {
	t.Parallel()
	a := newAccounts(t, nil)
	srv, _ := apiServer(t, a, api.Limits{
		Calls:             slow(1),
		SignIn:            ratelimit.Limit{Burst: 1, Every: time.Hour},
		StreamsPerUser:    manyStreams,
		StreamsPerAddress: manyStreams,
	}, ratelimit.Proxies{})
	for range 3 {
		_, _ = callUnary(t, srv.URL+api.Prefix, srv.Client(), nil)
	}
	if res := signInRequest(t, srv, 0, ""); res.StatusCode == http.StatusTooManyRequests {
		t.Fatal("calls of the API were counted against the sign-in endpoints")
	}
}
