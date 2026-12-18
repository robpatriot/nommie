package api_test

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"testing"

	"connectrpc.com/connect"

	"github.com/robpatriot/nommie/internal/api"
	"github.com/robpatriot/nommie/internal/auth"
	"github.com/robpatriot/nommie/internal/gen/compatibility"
	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
	"github.com/robpatriot/nommie/internal/ratelimit"
)

const tooOld = nommiev1.ErrorCode_ERROR_CODE_CLIENT_TOO_OLD

// header names the compatibility header with the values, which may be none.
func header(values ...string) http.Header {
	return http.Header{http.CanonicalHeaderKey(api.CompatibilityHeader): values}
}

// refusedCases are the requests criterion 2 says are refused, with the number
// the server reads from each.
func refusedCases() []struct {
	name   string
	header http.Header
	sent   string
} {
	lower := strconv.Itoa(compatibility.Number - 1)
	return []struct {
		name   string
		header http.Header
		sent   string
	}{
		{"a lower number", header(lower), lower},
		{"zero", header("0"), "0"},
		{"no header", header(), "0"},
		{"an empty header", header(""), "0"},
		{"minus one", header("-1"), "0"},
		{"a decimal point", header("1.0"), "0"},
		{"a plus sign", header("+1"), "0"},
		{"a trailing letter", header("1a"), "0"},
		{"an inner space", header("1 2"), "0"},
		{"a word", header("one"), "0"},
		{"ten digits", header("1234567890"), "0"},
		{"ten zeros", header("0000000000"), "0"},
	}
}

func tooOldFailure(sent string) failure {
	return failure{connect.CodeFailedPrecondition, tooOld, map[string]string{
		"sent": sent, "required": strconv.Itoa(compatibility.Number),
	}}
}

// The header's name is the one the specification gives.
func TestCompatibilityHeaderName(t *testing.T) {
	if api.CompatibilityHeader != "X-Nommie-Compatibility" {
		t.Errorf("CompatibilityHeader = %q", api.CompatibilityHeader)
	}
}

// ClientCompatibility reads one to nine decimal digits and nothing else; any
// other request counts as number 0.
func TestClientCompatibilityReadsTheNumber(t *testing.T) {
	cases := []struct {
		name   string
		header http.Header
		number int
		sent   bool
	}{
		{"seven", header("7"), 7, true},
		{"leading zeros are digits", header("007"), 7, true},
		{"zero", header("0"), 0, true},
		{"nine digits", header("999999999"), 999999999, true},
		{"no header", header(), 0, false},
		{"no headers at all", http.Header{}, 0, false},
		{"empty", header(""), 0, false},
		{"minus", header("-1"), 0, false},
		{"decimal", header("1.0"), 0, false},
		{"plus", header("+1"), 0, false},
		{"letter", header("1a"), 0, false},
		{"space", header("1 2"), 0, false},
		{"word", header("one"), 0, false},
		{"ten digits", header("1234567890"), 0, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			number, sent := api.ClientCompatibility(c.header)
			if number != c.number || sent != c.sent {
				t.Errorf("ClientCompatibility = (%d, %v), want (%d, %v)", number, sent, c.number, c.sent)
			}
		})
	}
}

// Criterion 2, 3, 4 and 6 for a unary call: a refused call does not run, is
// answered in the one shape of error, and is logged once, whether or not
// anyone is signed in.
func TestAUnaryCallOfAnOldPageIsRefused(t *testing.T) {
	for _, c := range refusedCases() {
		t.Run(c.name, func(t *testing.T) {
			logs := &sink{}
			srv := serveUnary(t, unreachable(t), api.NewInterceptor(slogTo(logs)),
				through(slogTo(logs), roomy, ratelimit.Proxies{}, signedOutOnly(t).Middleware))
			_, err := callUnary(t, srv.URL, srv.Client(), c.header)
			if err == nil {
				t.Fatal("the call succeeded")
			}
			requireFailure(t, err, metaOf(t, err), tooOldFailure(c.sent))
			line := requireLoggedOnce(t, logs, tooOld.String())
			if line.msg != "call failed" || line.level != slog.LevelInfo {
				t.Errorf("logged %q at %v, want \"call failed\" at info", line.msg, line.level)
			}
		})
	}
}

// Criterion 2, 3 and 4 for a stream.
func TestAStreamOfAnOldPageIsRefused(t *testing.T) {
	for _, c := range refusedCases() {
		t.Run(c.name, func(t *testing.T) {
			logs := &sink{}
			srv := serveStream(t, unreachableStream(t), api.NewInterceptor(slogTo(logs)),
				through(slogTo(logs), roomy, ratelimit.Proxies{}, signedOutOnly(t).Middleware))
			header, err := callStream(t, srv.URL, srv.Client(), c.header)
			if err == nil {
				t.Fatal("the stream ended without an error")
			}
			requireFailure(t, err, header, tooOldFailure(c.sent))
			line := requireLoggedOnce(t, logs, tooOld.String())
			if line.msg != "call failed" || line.level != slog.LevelInfo {
				t.Errorf("logged %q at %v, want \"call failed\" at info", line.msg, line.level)
			}
			for _, l := range logs.all() {
				if l.msg == "stream opened" {
					t.Errorf("a refused stream logged %v", l)
				}
			}
		})
	}
}

// Criterion 6: with no session, an old page is told so and not to sign in.
func TestAnOldPageWithNoSessionIsNotToldToSignIn(t *testing.T) {
	srv := serveUnary(t, unreachable(t), api.NewInterceptor(discard()),
		through(discard(), roomy, ratelimit.Proxies{}, signedOutOnly(t).Middleware))
	for _, h := range []http.Header{header("0"), header()} {
		_, err := callUnary(t, srv.URL, srv.Client(), h)
		var ce *connect.Error
		if !errors.As(err, &ce) || ce.Code() == connect.CodeUnauthenticated {
			t.Fatalf("header %v: error %v, want not unauthenticated", h, err)
		}
		requireFailure(t, err, metaOf(t, err), tooOldFailure("0"))
	}
}

// Criterion 1, as far as it can be shown with no database: a call that sends
// this build's number, a higher one, or leading zeros of a higher one, gets
// past the check and meets the session's, which a signed-out caller fails.
// The calls served in full are in the integration tests.
func TestACallOfACurrentPagePassesTheCompatibilityCheck(t *testing.T) {
	current := strconv.Itoa(compatibility.Number)
	for name, h := range map[string]http.Header{
		"this build's number":             header(current),
		"a higher number":                 header(strconv.Itoa(compatibility.Number + 1)),
		"a much higher one":               header("999999999"),
		"leading zeros":                   header("00" + strconv.Itoa(compatibility.Number+6)),
		"the default of the test helpers": nil,
	} {
		want := failure{connect.CodeUnauthenticated, nommiev1.ErrorCode_ERROR_CODE_UNAUTHENTICATED, nil}
		t.Run(name+"/unary", func(t *testing.T) {
			srv := serveUnary(t, unreachable(t), api.NewInterceptor(discard()),
				through(discard(), roomy, ratelimit.Proxies{}, signedOutOnly(t).Middleware))
			_, err := callUnary(t, srv.URL, srv.Client(), h)
			requireFailure(t, err, metaOf(t, err), want)
		})
		t.Run(name+"/stream", func(t *testing.T) {
			srv := serveStream(t, unreachableStream(t), api.NewInterceptor(discard()),
				through(discard(), roomy, ratelimit.Proxies{}, signedOutOnly(t).Middleware))
			rh, err := callStream(t, srv.URL, srv.Client(), h)
			requireFailure(t, err, rh, want)
		})
	}
}

// Criterion 5: a caller over the rate limit is answered so, whatever number it
// sends.
func TestACallerOverTheLimitIsRateLimitedWhateverItSends(t *testing.T) {
	for name, h := range map[string]http.Header{
		"this build's number": header(strconv.Itoa(compatibility.Number)),
		"a higher number":     header(strconv.Itoa(compatibility.Number + 1)),
		"a lower number":      header(strconv.Itoa(compatibility.Number - 1)),
		"no header":           header(),
		"an empty header":     header(""),
		"a malformed one":     header("one"),
	} {
		check := func(t *testing.T, err error) {
			t.Helper()
			var ce *connect.Error
			if !errors.As(err, &ce) || ce.Code() != connect.CodeResourceExhausted {
				t.Fatalf("error %v, want resource_exhausted", err)
			}
			details := ce.Details()
			if len(details) != 1 {
				t.Fatalf("%d details, want 1", len(details))
			}
			msg, verr := details[0].Value()
			if verr != nil {
				t.Fatal(verr)
			}
			d, ok := msg.(*nommiev1.ErrorDetail)
			if !ok || d.GetCode() != nommiev1.ErrorCode_ERROR_CODE_RATE_LIMITED {
				t.Fatalf("detail %v, want RATE_LIMITED", msg)
			}
		}
		t.Run(name+"/unary", func(t *testing.T) {
			srv := serveUnary(t, unreachable(t), api.NewInterceptor(discard()),
				through(discard(), slow(1), ratelimit.Proxies{}, signedOutOnly(t).Middleware))
			_, _ = callUnary(t, srv.URL, srv.Client(), nil) // spends the burst
			_, err := callUnary(t, srv.URL, srv.Client(), h)
			check(t, err)
		})
		t.Run(name+"/stream", func(t *testing.T) {
			srv := serveStream(t, unreachableStream(t), api.NewInterceptor(discard()),
				through(discard(), slow(1), ratelimit.Proxies{}, signedOutOnly(t).Middleware))
			_, _ = callStream(t, srv.URL, srv.Client(), nil)
			_, err := callStream(t, srv.URL, srv.Client(), h)
			check(t, err)
		})
	}
}

// Criterion 8: the sign-in endpoints answer as they do for a request that
// sends the current number, though no header is sent.
func TestSignInEndpointsNeedNoCompatibilityNumber(t *testing.T) {
	h := api.NewHandler(api.Config{Log: discard(), Auth: signedOutOnly(t), Limits: api.DefaultLimits})
	srv := start(t, h)
	client := *srv.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

	do := func(t *testing.T, method, path string, withNumber bool) *http.Response {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), method, srv.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		if withNumber {
			req.Header.Set(api.CompatibilityHeader, strconv.Itoa(compatibility.Number))
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		return res
	}
	for name, e := range map[string]struct{ method, path string }{
		"callback": {http.MethodGet, auth.CallbackPath},
		"sign-out": {http.MethodPost, auth.SignOutPath},
	} {
		t.Run(name, func(t *testing.T) {
			without := do(t, e.method, e.path, false)
			with := do(t, e.method, e.path, true)
			if without.StatusCode != with.StatusCode || without.Header.Get("Location") != with.Header.Get("Location") {
				t.Errorf("with no header: %d to %q; with the number: %d to %q",
					without.StatusCode, without.Header.Get("Location"), with.StatusCode, with.Header.Get("Location"))
			}
		})
	}
}
