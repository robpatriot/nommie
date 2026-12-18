//go:build integration

package api_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robpatriot/nommie/internal/api"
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
	req.Header.Set("Cookie", sessionCookie+"="+token)
	h.ServeHTTP(discardWriter{}, req)
	return trace.WithID(<-captured, trace.NewID())
}

// The call's own deadline passing is a timeout of the call.
func TestTheCallsOwnDeadlineIsATimeout(t *testing.T) {
	t.Parallel()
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
	_, err := call(ctx, compatibleRequest())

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
	t.Parallel()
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
	_, err := call(ctx, compatibleRequest())
	var ce *connect.Error
	if !errors.As(err, &ce) {
		t.Fatalf("got %v, want a connect error", err)
	}
	if ce.Code() != connect.CodeInternal {
		t.Errorf("code = %v, want internal", ce.Code())
	}
	requireOneLineWithCode(t, logs, "INTERNAL")
}

// A unary call that is still running when its time limit passes is ended
// and answered as a timeout. No client set a deadline here: the limit is
// the server's own.
func TestAUnaryCallIsGivenATimeLimit(t *testing.T) {
	t.Parallel()
	a := newAccounts(t, nil)
	token, _ := a.signIn("sub-1", "one@example.test", "One")
	ctx := signedInContext(t, a, token)
	if _, ok := ctx.Deadline(); ok {
		t.Fatal("the request already has a deadline")
	}

	// Inside the bubble time is faked, so the limit passes at once.
	synctest.Test(t, func(t *testing.T) {
		logs := &sink{}
		call := api.NewInterceptor(slogTo(logs)).WrapUnary(func(ctx context.Context, _ connect.AnyRequest) (connect.AnyResponse, error) {
			<-ctx.Done()
			return nil, fmt.Errorf("loading the game: %w", ctx.Err())
		})
		began := time.Now()
		_, err := call(ctx, compatibleRequest())

		if got := time.Since(began); got != 3*time.Second {
			t.Errorf("the call was ended after %v, want 3s", got)
		}
		if got := connect.CodeOf(err); got != connect.CodeDeadlineExceeded {
			t.Errorf("code = %v, want deadline_exceeded", got)
		}
		requireOneLineWithCode(t, logs, "TIMEOUT")
	})
}

// A call that cancels a step of its own once the limit has passed, and
// reports that step's error, has timed out. Its caller has not gone away.
func TestAStepCancelledAtTheTimeLimitIsATimeout(t *testing.T) {
	t.Parallel()
	a := newAccounts(t, nil)
	token, _ := a.signIn("sub-1", "one@example.test", "One")
	ctx := signedInContext(t, a, token)

	synctest.Test(t, func(t *testing.T) {
		logs := &sink{}
		call := api.NewInterceptor(slogTo(logs)).WrapUnary(func(ctx context.Context, _ connect.AnyRequest) (connect.AnyResponse, error) {
			step, cancel := context.WithCancel(context.Background())
			<-ctx.Done()
			cancel()
			return nil, fmt.Errorf("loading the game: %w", step.Err())
		})
		_, err := call(ctx, compatibleRequest())

		if got := connect.CodeOf(err); got != connect.CodeDeadlineExceeded {
			t.Errorf("code = %v, want deadline_exceeded", got)
		}
		requireOneLineWithCode(t, logs, "TIMEOUT")
	})
}

// A stream is given no time limit: it stays open for as long as its caller
// watches.
func TestAStreamIsGivenNoTimeLimit(t *testing.T) {
	t.Parallel()
	a := newAccounts(t, nil)
	token, _ := a.signIn("sub-1", "one@example.test", "One")
	ran := false
	stream := api.NewInterceptor(discard()).WrapStreamingHandler(func(ctx context.Context, _ connect.StreamingHandlerConn) error {
		ran = true
		if deadline, ok := ctx.Deadline(); ok {
			t.Errorf("the stream has a deadline, %v", deadline)
		}
		return nil
	})
	if err := stream(signedInContext(t, a, token), specOnly{}); err != nil {
		t.Fatal(err)
	}
	if !ran {
		t.Fatal("the stream did not run")
	}
}

// specOnly is a stream of which only the description and the request's
// headers are asked. The headers carry this build's compatibility number.
type specOnly struct{ connect.StreamingHandlerConn }

func (specOnly) Spec() connect.Spec { return connect.Spec{Procedure: getMe} }

func (specOnly) RequestHeader() http.Header { return requestHeader(nil) }

// A call that could not reach the database is answered unavailable, with a
// warning in the logs and nothing of the cause in the answer.
//
// Not parallel: the port the test gives up must stay free until the pool
// dials it, and a parallel test starting a server could be handed it.
func TestACallThatCannotReachTheDatabaseIsUnavailable(t *testing.T) {
	a := newAccounts(t, nil)
	token, _ := a.signIn("sub-1", "one@example.test", "One")

	// A pool whose database refuses every connection: the address is of a
	// listener that has closed.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	gone := "postgres://nobody@" + ln.Addr().String() + "/nothing"
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(t.Context(), gone)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	logs := &sink{}
	srv := serveUnary(t, userFunc(func(ctx context.Context, _ *connect.Request[nommiev1.GetMeRequest]) (*connect.Response[nommiev1.GetMeResponse], error) {
		_, err := pool.Begin(ctx)
		return nil, fmt.Errorf("moving in game 7: %w", err)
	}), api.NewInterceptor(slogTo(logs)), a.front())

	_, err = callUnary(t, srv.URL, srv.Client(), cookie(token))
	header := metaOf(t, err)
	detail := requireFailure(t, err, header, failure{connect.CodeUnavailable, nommiev1.ErrorCode_ERROR_CODE_SERVICE_UNAVAILABLE, nil})
	requireNoLeak(t, err, header, detail, "nobody")
	if line := requireLoggedOnce(t, logs, "SERVICE_UNAVAILABLE"); line.level != slog.LevelWarn {
		t.Errorf("logged at %v, want a warning", line.level)
	}
}

// An error the database returned for a statement it ran stays an internal
// fault.
func TestAStatementTheDatabaseRefusesIsInternal(t *testing.T) {
	t.Parallel()
	a := newAccounts(t, nil)
	token, _ := a.signIn("sub-1", "one@example.test", "One")
	logs := &sink{}
	srv := serveUnary(t, userFunc(func(ctx context.Context, _ *connect.Request[nommiev1.GetMeRequest]) (*connect.Response[nommiev1.GetMeResponse], error) {
		_, err := a.pool.Exec(ctx, "SELECT 1/0")
		return nil, fmt.Errorf("moving in game 7: %w", err)
	}), api.NewInterceptor(slogTo(logs)), a.front())

	_, err := callUnary(t, srv.URL, srv.Client(), cookie(token))
	requireFailure(t, err, metaOf(t, err), failure{connect.CodeInternal, nommiev1.ErrorCode_ERROR_CODE_INTERNAL, nil})
	requireLoggedOnce(t, logs, "INTERNAL")
}
