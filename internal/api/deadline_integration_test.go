//go:build integration

package api_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	"github.com/robpatriot/nommie/internal/api"
	"github.com/robpatriot/nommie/internal/auth"
	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
	"github.com/robpatriot/nommie/internal/trace"
)

// signedInContext returns the context of a request of a signed-in session, as
// the middleware gives it to a call.
func signedInContext(t *testing.T, a *accounts, token string) context.Context {
	t.Helper()
	captured := make(chan context.Context, 1)
	h := a.svc.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		captured <- r.Context()
	}))
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "/", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Cookie", auth.SessionCookie+"="+token)
	h.ServeHTTP(discardWriter{}, req)
	return trace.WithID(<-captured, trace.NewID())
}

// The call's own deadline passing is a timeout of the call.
func TestTheCallsOwnDeadlineIsATimeout(t *testing.T) {
	a := newAccounts(t, nil)
	token, _ := a.signIn("sub-1", "one@example.test", "One")
	logs := &sink{}
	in := api.NewInterceptor(slogTo(logs))

	// The deadline has passed by the time the call returns.
	ctx, cancel := context.WithDeadline(signedInContext(t, a, token), time.Now().Add(-time.Second))
	defer cancel()
	call := in.WrapUnary(func(ctx context.Context, _ connect.AnyRequest) (connect.AnyResponse, error) {
		return nil, ctx.Err()
	})
	_, err := call(ctx, connect.NewRequest(&nommiev1.GetMeRequest{}))

	var ce *connect.Error
	if !errors.As(err, &ce) {
		t.Fatalf("got %v, want a connect error", err)
	}
	if ce.Code() != connect.CodeDeadlineExceeded {
		t.Errorf("code = %v, want deadline_exceeded", ce.Code())
	}
	if len(ce.Details()) != 1 {
		t.Fatalf("%d details, want 1", len(ce.Details()))
	}
	msg, verr := ce.Details()[0].Value()
	if verr != nil {
		t.Fatal(verr)
	}
	if got := msg.(*nommiev1.ErrorDetail).GetCode(); got != nommiev1.ErrorCode_ERROR_CODE_TIMEOUT {
		t.Errorf("detail code = %v, want TIMEOUT", got)
	}
	requireOneLineWithCode(t, logs, "TIMEOUT")
}

// requireOneLineWithCode is requireLoggedOnce for a call made directly, which
// has no procedure.
func requireOneLineWithCode(t *testing.T, logs *sink, codeName string) {
	t.Helper()
	lines := logs.all()
	if len(lines) != 1 {
		t.Fatalf("%d lines logged, want 1: %v", len(lines), lines)
	}
	if got := lines[0].attrs["code"]; !strings.Contains(got, codeName) {
		t.Errorf("the line's code is %q, want %s", got, codeName)
	}
}

// The same error from a step that ran out of its own limit, while the call's
// context is live, is an internal fault.
func TestAnInnerDeadlineWithALiveCallIsInternal(t *testing.T) {
	a := newAccounts(t, nil)
	token, _ := a.signIn("sub-1", "one@example.test", "One")
	logs := &sink{}
	in := api.NewInterceptor(slogTo(logs))

	ctx := signedInContext(t, a, token)
	call := in.WrapUnary(func(context.Context, connect.AnyRequest) (connect.AnyResponse, error) {
		inner, cancel := context.WithTimeout(context.Background(), time.Nanosecond)
		defer cancel()
		<-inner.Done()
		return nil, inner.Err()
	})
	_, err := call(ctx, connect.NewRequest(&nommiev1.GetMeRequest{}))
	var ce *connect.Error
	if !errors.As(err, &ce) {
		t.Fatalf("got %v, want a connect error", err)
	}
	if ce.Code() != connect.CodeInternal {
		t.Errorf("code = %v, want internal", ce.Code())
	}
	requireOneLineWithCode(t, logs, "INTERNAL")
}
