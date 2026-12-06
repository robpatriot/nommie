package api_test

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	"github.com/robpatriot/nommie/internal/api"
	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
	"github.com/robpatriot/nommie/internal/ratelimit"
)

// roomy is a limit no test of another rule comes near.
var roomy = ratelimit.Limit{Burst: 1000, Every: time.Millisecond}

// slow allows its burst and then nothing for the length of any test.
func slow(burst int) ratelimit.Limit { return ratelimit.Limit{Burst: burst, Every: time.Hour} }

// through returns the handler in front of a call, as the server builds it: the
// limit on calls, then identify (nil for none) to work out the user.
func through(log *slog.Logger, limit ratelimit.Limit, proxies ratelimit.Proxies, identify func(http.Handler) http.Handler) func(http.Handler) http.Handler {
	if identify == nil {
		identify = func(h http.Handler) http.Handler { return h }
	}
	return func(calls http.Handler) http.Handler {
		return api.LimitCalls(ratelimit.NewByAddress(log, limit, proxies), identify, calls)
	}
}

func metaOf(t testing.TB, err error) http.Header {
	t.Helper()
	var ce *connect.Error
	if !errors.As(err, &ce) {
		t.Fatalf("not a connect error: %v", err)
	}
	return ce.Meta()
}

// A call with no session is answered signed out; one whose session was never
// looked up by the middleware is answered unavailable, never signed out.
func TestRefusedCallsOfEachKind(t *testing.T) {
	cases := []struct {
		name     string
		throughM bool
		want     nommiev1.ErrorCode
		wantConn connect.Code
	}{
		{"signed out", true, nommiev1.ErrorCode_ERROR_CODE_UNAUTHENTICATED, connect.CodeUnauthenticated},
		{"session could not be looked up", false, nommiev1.ErrorCode_ERROR_CODE_SERVICE_UNAVAILABLE, connect.CodeUnavailable},
	}
	for _, c := range cases {
		var identify func(http.Handler) http.Handler
		if c.throughM {
			identify = signedOutOnly(t).Middleware
		}
		want := failure{connect: c.wantConn, code: c.want}

		t.Run(c.name+"/unary", func(t *testing.T) {
			logs := &sink{}
			srv := serveUnary(t, unreachable(t), api.NewInterceptor(slogTo(logs)), through(slogTo(logs), roomy, ratelimit.Proxies{}, identify))
			_, err := callUnary(t, srv.URL, srv.Client(), nil)
			if err == nil {
				t.Fatal("the call succeeded")
			}
			detail := requireFailure(t, err, metaOf(t, err), want)
			requireNoLeak(t, err, metaOf(t, err), detail, secret)
			requireLoggedOnce(t, logs, c.want.String())
		})
		t.Run(c.name+"/stream", func(t *testing.T) {
			logs := &sink{}
			srv := serveStream(t, unreachableStream(t), api.NewInterceptor(slogTo(logs)), through(slogTo(logs), roomy, ratelimit.Proxies{}, identify))
			header, err := callStream(t, srv.URL, srv.Client(), nil)
			if err == nil {
				t.Fatal("the stream ended without an error")
			}
			requireFailure(t, err, header, want)
			requireLoggedOnce(t, logs, c.want.String())
		})
	}
}

func TestSignedOutCallsAreLimitedByAddress(t *testing.T) {
	logs := &sink{}
	srv := serveUnary(t, unreachable(t), api.NewInterceptor(slogTo(logs)),
		through(slogTo(logs), slow(2), ratelimit.Proxies{}, signedOutOnly(t).Middleware))

	for i := range 2 {
		_, err := callUnary(t, srv.URL, srv.Client(), nil)
		requireFailure(t, err, metaOf(t, err), failure{
			connect: connect.CodeUnauthenticated, code: nommiev1.ErrorCode_ERROR_CODE_UNAUTHENTICATED,
		})
		if t.Failed() {
			t.Fatalf("call %d within the limit was not answered signed out", i)
		}
	}
	_, err := callUnary(t, srv.URL, srv.Client(), nil)
	if err == nil {
		t.Fatal("a call over the limit succeeded")
	}
	requireFailure(t, err, metaOf(t, err), failure{
		connect: connect.CodeResourceExhausted, code: nommiev1.ErrorCode_ERROR_CODE_RATE_LIMITED,
		params: map[string]string{api.RetryAfterParam: detail3600(t, err)},
	})
}

// A call over the limit is answered RATE_LIMITED whoever makes it, and its
// session is not looked up: the service here has no database, so looking up
// the made-up session would fail the test with a panic.
func TestACallOverTheLimitIsRateLimitedWhoeverMakesIt(t *testing.T) {
	logs := &sink{}
	srv := serveUnary(t, unreachable(t), api.NewInterceptor(slogTo(logs)),
		through(slogTo(logs), slow(1), ratelimit.Proxies{}, signedOutOnly(t).Middleware))
	if _, err := callUnary(t, srv.URL, srv.Client(), nil); err == nil {
		t.Fatal("the first call succeeded")
	}
	for name, header := range map[string]http.Header{
		"signed out":          nil,
		"a made-up cookie":    cookie("made-up-token"),
		"an unrelated cookie": {"Cookie": {"other=value"}},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := callUnary(t, srv.URL, srv.Client(), header)
			requireFailure(t, err, metaOf(t, err), failure{
				connect: connect.CodeResourceExhausted, code: nommiev1.ErrorCode_ERROR_CODE_RATE_LIMITED,
				params: map[string]string{api.RetryAfterParam: detail3600(t, err)},
			})
		})
	}
}

// detail3600 reads the retry_after of a rate-limited error, checks it is a
// whole number of seconds of at least 1 and at most the interval of the
// limit (an hour), and returns it as sent.
func detail3600(t testing.TB, err error) string {
	t.Helper()
	var ce *connect.Error
	if !errors.As(err, &ce) || len(ce.Details()) != 1 {
		t.Fatalf("no single detail in %v", err)
	}
	msg, verr := ce.Details()[0].Value()
	if verr != nil {
		t.Fatal(verr)
	}
	detail := msg.(*nommiev1.ErrorDetail)
	got, ok := detail.GetParams()[api.RetryAfterParam]
	if !ok {
		t.Fatalf("no %s parameter: %v", api.RetryAfterParam, detail.GetParams())
	}
	n, convErr := strconv.Atoi(got)
	if convErr != nil || n < 1 || n > 3600 {
		t.Fatalf("%s = %q, want whole seconds from 1 to 3600", api.RetryAfterParam, got)
	}
	return got
}

func TestRetryAfterParameterName(t *testing.T) {
	if api.RetryAfterParam != "retry_after" {
		t.Errorf("RetryAfterParam = %q, want retry_after", api.RetryAfterParam)
	}
}

// A stream served through LimitCalls is refused the same way.
func TestStreamsAreLimitedLikeCalls(t *testing.T) {
	logs := &sink{}
	srv := serveStream(t, unreachableStream(t), api.NewInterceptor(slogTo(logs)),
		through(slogTo(logs), slow(2), ratelimit.Proxies{}, signedOutOnly(t).Middleware))
	for range 2 {
		header, err := callStream(t, srv.URL, srv.Client(), nil)
		requireFailure(t, err, header, failure{
			connect: connect.CodeUnauthenticated, code: nommiev1.ErrorCode_ERROR_CODE_UNAUTHENTICATED,
		})
	}
	header, err := callStream(t, srv.URL, srv.Client(), nil)
	if err == nil {
		t.Fatal("a stream over the limit ended without an error")
	}
	requireFailure(t, err, header, failure{
		connect: connect.CodeResourceExhausted, code: nommiev1.ErrorCode_ERROR_CODE_RATE_LIMITED,
		params: map[string]string{api.RetryAfterParam: detail3600(t, err)},
	})
}

func TestStreamAndUnaryCallsShareTheCount(t *testing.T) {
	logs := &sink{}
	limit := ratelimit.NewByAddress(slogTo(logs), slow(1), ratelimit.Proxies{})
	identify := signedOutOnly(t).Middleware
	in := api.NewInterceptor(slogTo(logs))
	unary := serveUnary(t, unreachable(t), in, func(h http.Handler) http.Handler {
		return api.LimitCalls(limit, identify, h)
	})
	stream := serveStream(t, unreachableStream(t), in, func(h http.Handler) http.Handler {
		return api.LimitCalls(limit, identify, h)
	})
	_, err := callUnary(t, unary.URL, unary.Client(), nil)
	if connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("first call: %v", err)
	}
	_, streamErr := callStream(t, stream.URL, stream.Client(), nil)
	if connect.CodeOf(streamErr) != connect.CodeResourceExhausted {
		t.Fatalf("a stream from the same address after the burst: %v", streamErr)
	}
}

func TestRateLimitedCallIsLoggedOnce(t *testing.T) {
	logs := &sink{}
	srv := serveUnary(t, unreachable(t), api.NewInterceptor(slogTo(logs)),
		through(slogTo(logs), slow(1), ratelimit.Proxies{}, signedOutOnly(t).Middleware))
	_, _ = callUnary(t, srv.URL, srv.Client(), nil)
	_, _ = callUnary(t, srv.URL, srv.Client(), nil)
	lines := logs.about(getMe)
	if len(lines) != 2 {
		t.Fatalf("%d lines for two refused calls, want 2: %v", len(lines), lines)
	}
}

func forwardedFor(v string) http.Header {
	return http.Header{ratelimit.ForwardedHeader: {v}}
}

func answeredSignedOut(t *testing.T, err error) bool {
	t.Helper()
	var ce *connect.Error
	if !errors.As(err, &ce) {
		t.Fatalf("not a connect error: %v", err)
	}
	if ce.Code() != connect.CodeUnauthenticated && ce.Code() != connect.CodeResourceExhausted {
		t.Fatalf("unexpected answer %v", err)
	}
	return ce.Code() == connect.CodeUnauthenticated
}

// The test server's connection is on the loopback address, which "private"
// trusts as a proxy.
func TestForwardedAddressesAreCountedByTheRule(t *testing.T) {
	proxies, err := ratelimit.ParseProxies("private")
	if err != nil {
		t.Fatal(err)
	}
	srv := serveUnary(t, unreachable(t), api.NewInterceptor(discard()),
		through(discard(), slow(1), proxies, signedOutOnly(t).Middleware))
	call := func(header http.Header) bool {
		_, err := callUnary(t, srv.URL, srv.Client(), header)
		return answeredSignedOut(t, err)
	}
	if !call(forwardedFor("203.0.113.1")) {
		t.Fatal("first caller was limited")
	}
	if !call(forwardedFor("203.0.113.2")) {
		t.Fatal("a caller at another forwarded address shares the first's count")
	}
	if call(forwardedFor("6.6.6.6, 203.0.113.1")) {
		t.Fatal("the first caller, behind a forged entry, escaped its limit")
	}
	if call(forwardedFor("203.0.113.2, 127.0.0.2")) {
		t.Fatal("the second caller, behind a second trusted proxy, escaped its limit")
	}
}

func TestSignedOutCallsAreCountedByIPv6Slash64AndIPv4Address(t *testing.T) {
	proxies, err := ratelimit.ParseProxies("private")
	if err != nil {
		t.Fatal(err)
	}
	srv := serveUnary(t, unreachable(t), api.NewInterceptor(discard()),
		through(discard(), slow(1), proxies, signedOutOnly(t).Middleware))
	call := func(addr string) bool {
		_, err := callUnary(t, srv.URL, srv.Client(), forwardedFor(addr))
		return answeredSignedOut(t, err)
	}
	if !call("2001:db8:1:2::1") {
		t.Fatal("first IPv6 caller was limited")
	}
	if call("2001:db8:1:2:ffff::5") {
		t.Error("two addresses in one /64 have separate counts")
	}
	if !call("2001:db8:1:3::1") {
		t.Error("an address in another /64 shares the count")
	}
	if !call("192.0.2.1") {
		t.Fatal("first IPv4 caller was limited")
	}
	if !call("192.0.2.2") {
		t.Error("IPv4 neighbours share a count")
	}
	if call("192.0.2.1") {
		t.Error("the same IPv4 address has a fresh count")
	}
}

func TestAnUntrustedForwardedHeaderIsNotBelieved(t *testing.T) {
	srv := serveUnary(t, unreachable(t), api.NewInterceptor(discard()),
		through(discard(), slow(1), ratelimit.Proxies{}, signedOutOnly(t).Middleware))
	_, err := callUnary(t, srv.URL, srv.Client(), forwardedFor("203.0.113.1"))
	if !answeredSignedOut(t, err) {
		t.Fatal("the first call was limited")
	}
	_, err = callUnary(t, srv.URL, srv.Client(), forwardedFor("203.0.113.2"))
	if answeredSignedOut(t, err) {
		t.Fatal("a caller chose its own address through a header nobody vouches for")
	}
}

// The line for an ignored forwarding header is written for calls too, and
// never holds an address.
func TestAnIgnoredHeaderOnACallIsLoggedWithoutAnAddress(t *testing.T) {
	logs := &sink{}
	srv := serveUnary(t, unreachable(t), api.NewInterceptor(slogTo(logs)),
		through(slogTo(logs), roomy, ratelimit.Proxies{}, signedOutOnly(t).Middleware))
	for range 3 {
		_, _ = callUnary(t, srv.URL, srv.Client(), forwardedFor("203.0.113.77"))
	}
	var named []logged
	for _, l := range logs.all() {
		if l.attrs["procedure"] == "" {
			named = append(named, l)
		}
	}
	if len(named) != 1 {
		t.Fatalf("%d lines about the header for three calls, want 1: %v", len(named), named)
	}
	if !strings.Contains(named[0].text(), "TRUSTED_PROXIES") {
		t.Errorf("the line does not name TRUSTED_PROXIES: %v", named[0])
	}
	for _, l := range logs.all() {
		if strings.Contains(l.text(), "203.0.113.77") || strings.Contains(l.text(), "127.0.0.1") {
			t.Errorf("a line holds an address: %v", l)
		}
	}
}
