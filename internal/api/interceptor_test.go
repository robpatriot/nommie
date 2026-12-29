package api_test

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"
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
			srv := serveUnary(t, unreachable(t), newInterceptor(slogTo(logs)), through(slogTo(logs), roomy, ratelimit.Proxies{}, identify))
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
			srv := serveStream(t, unreachableStream(t), newInterceptor(slogTo(logs)), through(slogTo(logs), roomy, ratelimit.Proxies{}, identify))
			header, err := callStream(t, srv.URL, srv.Client(), nil)
			if err == nil {
				t.Fatal("the stream ended without an error")
			}
			requireFailure(t, err, header, want)
			requireLoggedOnce(t, logs, c.want.String())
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
