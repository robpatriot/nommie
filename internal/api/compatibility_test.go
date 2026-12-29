package api_test

import (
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

// Criterion 2, 3, 4 and 6 for a unary call: a refused call does not run, is
// answered in the one shape of error, and is logged once, whether or not
// anyone is signed in.
func TestAUnaryCallOfAnOldPageIsRefused(t *testing.T) {
	for _, c := range refusedCases() {
		t.Run(c.name, func(t *testing.T) {
			logs := &sink{}
			srv := serveUnary(t, unreachable(t), newInterceptor(slogTo(logs)),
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
			srv := serveStream(t, unreachableStream(t), newInterceptor(slogTo(logs)),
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
