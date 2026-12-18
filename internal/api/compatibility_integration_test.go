//go:build integration

package api_test

import (
	"context"
	"net/http"
	"strconv"
	"sync/atomic"
	"testing"

	"connectrpc.com/connect"

	"github.com/robpatriot/nommie/internal/api"
	"github.com/robpatriot/nommie/internal/gen/compatibility"
	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
	"github.com/robpatriot/nommie/internal/ratelimit"
)

// Criterion 1: a unary call and a stream that send this build's number, or a
// higher one, are served: the handler runs and its answer reaches the caller.
func TestCallsOfACurrentPageAreServed(t *testing.T) {
	t.Parallel()
	a := newAccounts(t, nil)
	token, _ := a.signIn("sub-cur", "cur@example.test", "Cur")

	current := strconv.Itoa(compatibility.Number)
	for name, h := range map[string]http.Header{
		"this build's number": header(current),
		"a higher number":     header(strconv.Itoa(compatibility.Number + 1)),
		"leading zeros":       header("00" + strconv.Itoa(compatibility.Number+6)),
	} {
		h.Set("Cookie", sessionCookie+"="+token)

		t.Run(name+"/unary", func(t *testing.T) {
			var ran atomic.Int32
			impl := userFunc(func(context.Context, *connect.Request[nommiev1.GetMeRequest]) (*connect.Response[nommiev1.GetMeResponse], error) {
				ran.Add(1)
				return connect.NewResponse(&nommiev1.GetMeResponse{}), nil
			})
			srv := serveUnary(t, impl, api.NewInterceptor(discard()),
				through(discard(), roomy, ratelimit.Proxies{}, a.svc.Middleware))
			if _, err := callUnary(t, srv.URL, srv.Client(), h); err != nil {
				t.Fatalf("the call was refused: %v", err)
			}
			if ran.Load() != 1 {
				t.Errorf("the handler ran %d times, want 1", ran.Load())
			}
		})
		t.Run(name+"/stream", func(t *testing.T) {
			var ran atomic.Int32
			impl := func(context.Context, *connect.Request[nommiev1.GetMeRequest], *connect.ServerStream[nommiev1.GetMeResponse]) error {
				ran.Add(1)
				return nil
			}
			srv := serveStream(t, impl, api.NewInterceptor(discard()),
				through(discard(), roomy, ratelimit.Proxies{}, a.svc.Middleware))
			if _, err := callStream(t, srv.URL, srv.Client(), h); err != nil {
				t.Fatalf("the stream was refused: %v", err)
			}
			if ran.Load() != 1 {
				t.Errorf("the handler ran %d times, want 1", ran.Load())
			}
		})
	}
}

// Criterion 2 with a signed-in caller: the refusal does not depend on the
// session, and the handler does not run.
func TestASignedInOldPageIsRefused(t *testing.T) {
	t.Parallel()
	a := newAccounts(t, nil)
	token, _ := a.signIn("sub-old", "old@example.test", "Old")
	h := cookie(token)
	h.Set(api.CompatibilityHeader, strconv.Itoa(compatibility.Number-1))

	srv := serveUnary(t, unreachable(t), api.NewInterceptor(discard()),
		through(discard(), roomy, ratelimit.Proxies{}, a.svc.Middleware))
	_, err := callUnary(t, srv.URL, srv.Client(), h)
	requireFailure(t, err, metaOf(t, err), tooOldFailure(strconv.Itoa(compatibility.Number-1)))
}
