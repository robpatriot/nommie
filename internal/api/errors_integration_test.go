//go:build integration

package api_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robpatriot/nommie/internal/api"
	"github.com/robpatriot/nommie/internal/apierror"
	"github.com/robpatriot/nommie/internal/auth"
	"github.com/robpatriot/nommie/internal/engine"
	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
	"github.com/robpatriot/nommie/internal/ratelimit"
	"github.com/robpatriot/nommie/internal/storage"
	"github.com/robpatriot/nommie/internal/testdb"
)

// accounts is a sign-in service on a database of the test's own.
type accounts struct {
	t    *testing.T
	pool *pgxpool.Pool
	svc  *auth.Service
}

func newAccounts(t *testing.T, configure func(*auth.Config)) *accounts {
	t.Helper()
	pool := testdb.New(t)
	cfg := authConfig()
	if configure != nil {
		configure(&cfg)
	}
	svc, err := auth.New(pool, discard(), cfg)
	if err != nil {
		t.Fatalf("auth.New: %v", err)
	}
	return &accounts{t: t, pool: pool, svc: svc}
}

// front is what stands before a call: a limit no test comes near, then the
// middleware that looks up the session.
func (a *accounts) front() func(http.Handler) http.Handler {
	return through(discard(), roomy, ratelimit.Proxies{}, a.svc.Middleware)
}

// signIn gives the person a session as of now, which is the instant the
// middleware checks it at.
func (a *accounts) signIn(subject, email, name string) (string, storage.User) {
	a.t.Helper()
	token, user, err := a.svc.SignIn(a.t.Context(), auth.Identity{
		Subject: subject, Email: email, EmailVerified: true, Name: name,
	}, time.Now(), "")
	if err != nil {
		a.t.Fatalf("SignIn(%s): %v", subject, err)
	}
	return token, user
}

// makeAdmin makes the user an admin, as a grant would, but records nothing
// in the audit log. The user's next call finds them an admin.
func (a *accounts) makeAdmin(id engine.PlayerID) {
	a.t.Helper()
	err := pgx.BeginFunc(a.t.Context(), a.pool, func(tx pgx.Tx) error {
		return storage.SetUserAdmin(a.t.Context(), tx, id, true)
	})
	if err != nil {
		a.t.Fatalf("making user %d an admin: %v", id, err)
	}
}

// A call the interceptor admits: signed in, within the limit. What it does
// next is the test's own.
type outcome struct {
	name string
	// fail is what the call returns or does.
	fail func() error
	// want is the response it must produce.
	want failure
	// cause is text inside the error that must be logged and never sent.
	cause string
}

func outcomes() []outcome {
	deadline := fmt.Errorf("querying: %w", context.DeadlineExceeded)
	return []outcome{
		{
			name: "unauthenticated",
			fail: func() error { return apierror.New(nommiev1.ErrorCode_ERROR_CODE_UNAUTHENTICATED) },
			want: failure{connect.CodeUnauthenticated, nommiev1.ErrorCode_ERROR_CODE_UNAUTHENTICATED, nil},
		},
		{
			name: "rate limited with its parameter",
			fail: func() error {
				return apierror.New(nommiev1.ErrorCode_ERROR_CODE_RATE_LIMITED, api.RetryAfterParam, "9")
			},
			want: failure{connect.CodeResourceExhausted, nommiev1.ErrorCode_ERROR_CODE_RATE_LIMITED, map[string]string{api.RetryAfterParam: "9"}},
		},
		{
			name: "service unavailable with a cause",
			fail: func() error {
				return apierror.Wrap(errors.New(secret), nommiev1.ErrorCode_ERROR_CODE_SERVICE_UNAVAILABLE)
			},
			want:  failure{connect.CodeUnavailable, nommiev1.ErrorCode_ERROR_CODE_SERVICE_UNAVAILABLE, nil},
			cause: secret,
		},
		{
			name: "timeout",
			fail: func() error { return apierror.New(nommiev1.ErrorCode_ERROR_CODE_TIMEOUT) },
			want: failure{connect.CodeDeadlineExceeded, nommiev1.ErrorCode_ERROR_CODE_TIMEOUT, nil},
		},
		{
			name:  "internal with a cause",
			fail:  func() error { return apierror.Wrap(errors.New(secret), nommiev1.ErrorCode_ERROR_CODE_INTERNAL) },
			want:  failure{connect.CodeInternal, nommiev1.ErrorCode_ERROR_CODE_INTERNAL, nil},
			cause: secret,
		},
		{
			name:  "a plain wrapped error",
			fail:  func() error { return fmt.Errorf("loading the game: %w", errors.New(secret)) },
			want:  failure{connect.CodeInternal, nommiev1.ErrorCode_ERROR_CODE_INTERNAL, nil},
			cause: secret,
		},
		{
			// A step ran out of a time limit of its own while the call's
			// context is live: not a timeout of the call.
			name: "an inner deadline while the call is live",
			fail: func() error { return deadline },
			want: failure{connect.CodeInternal, nommiev1.ErrorCode_ERROR_CODE_INTERNAL, nil},
			// The chain is logged: its outer text.
			cause: "querying",
		},
		{
			name: "an apierror inside a wrapped chain",
			fail: func() error {
				return fmt.Errorf("loading %s: %w", secret, apierror.New(nommiev1.ErrorCode_ERROR_CODE_UNAUTHENTICATED))
			},
			want:  failure{connect.CodeUnauthenticated, nommiev1.ErrorCode_ERROR_CODE_UNAUTHENTICATED, nil},
			cause: secret,
		},
		{
			name:  "a panic",
			fail:  func() error { panic(secret) },
			want:  failure{connect.CodeInternal, nommiev1.ErrorCode_ERROR_CODE_INTERNAL, nil},
			cause: secret,
		},
	}
}

func TestEveryKindOfFailureIsAnsweredAndLoggedOnce(t *testing.T) {
	t.Parallel()
	a := newAccounts(t, nil)
	token, _ := a.signIn("sub-1", "one@example.test", "One")

	for _, o := range outcomes() {
		t.Run(o.name+"/unary", func(t *testing.T) {
			logs := &sink{}
			in := api.NewInterceptor(slogTo(logs))
			impl := userFunc(func(context.Context, *connect.Request[nommiev1.GetMeRequest]) (*connect.Response[nommiev1.GetMeResponse], error) {
				return nil, o.fail()
			})
			srv := serveUnary(t, impl, in, a.front())
			_, err := callUnary(t, srv.URL, srv.Client(), cookie(token))
			if err == nil {
				t.Fatal("the call succeeded")
			}
			header := metaOf(t, err)
			detail := requireFailure(t, err, header, o.want)
			checkAfter(t, err, header, detail, logs, o)
		})
		t.Run(o.name+"/stream", func(t *testing.T) {
			logs := &sink{}
			in := api.NewInterceptor(slogTo(logs))
			impl := streamFunc(func(context.Context, *connect.Request[nommiev1.GetMeRequest], *connect.ServerStream[nommiev1.GetMeResponse]) error {
				return o.fail()
			})
			srv := serveStream(t, impl, in, a.front())
			header, err := callStream(t, srv.URL, srv.Client(), cookie(token))
			if err == nil {
				t.Fatal("the stream ended without an error")
			}
			detail := requireFailure(t, err, header, o.want)
			checkAfter(t, err, header, detail, logs, o)
		})
	}
}

func checkAfter(t *testing.T, err error, header http.Header, detail *nommiev1.ErrorDetail, logs *sink, o outcome) {
	t.Helper()
	if o.cause != "" {
		requireNoLeak(t, err, header, detail, o.cause)
	}
	line := requireLoggedOnce(t, logs, o.want.code.String())
	if o.cause != "" && !strings.Contains(line.text(), o.cause) {
		t.Errorf("the log line does not hold the cause %q: %v", o.cause, line)
	}
}

func TestTheWholeChainOfCausesIsLogged(t *testing.T) {
	t.Parallel()
	a := newAccounts(t, nil)
	token, _ := a.signIn("sub-1", "one@example.test", "One")
	logs := &sink{}
	in := api.NewInterceptor(slogTo(logs))
	impl := userFunc(func(context.Context, *connect.Request[nommiev1.GetMeRequest]) (*connect.Response[nommiev1.GetMeResponse], error) {
		return nil, fmt.Errorf("outer step: %w", fmt.Errorf("middle step: %w", errors.New("innermost cause")))
	})
	srv := serveUnary(t, impl, in, a.front())
	_, err := callUnary(t, srv.URL, srv.Client(), cookie(token))
	requireFailure(t, err, metaOf(t, err), failure{connect.CodeInternal, nommiev1.ErrorCode_ERROR_CODE_INTERNAL, nil})
	line := requireLoggedOnce(t, logs, "INTERNAL")
	for _, part := range []string{"outer step", "middle step", "innermost cause"} {
		if !strings.Contains(line.text(), part) {
			t.Errorf("the log line lacks %q: %v", part, line)
		}
	}
}

func TestASuccessfulCallIsAnsweredAndNotLoggedAsAFailure(t *testing.T) {
	t.Parallel()
	a := newAccounts(t, nil)
	token, _ := a.signIn("sub-1", "one@example.test", "One")
	logs := &sink{}
	in := api.NewInterceptor(slogTo(logs))
	impl := userFunc(func(context.Context, *connect.Request[nommiev1.GetMeRequest]) (*connect.Response[nommiev1.GetMeResponse], error) {
		return connect.NewResponse(&nommiev1.GetMeResponse{User: &nommiev1.User{Id: 42}}), nil
	})
	srv := serveUnary(t, impl, in, a.front())
	res, err := callUnary(t, srv.URL, srv.Client(), cookie(token))
	if err != nil {
		t.Fatalf("the call failed: %v", err)
	}
	if res.Msg.GetUser().GetId() != 42 {
		t.Errorf("the response was changed: %v", res.Msg)
	}
	if n := len(logs.about(getMe)); n != 0 {
		t.Errorf("%d failure lines for a call that succeeded", n)
	}
}

// A call whose caller went away is answered canceled, with no detail.
func TestACancelledCallIsAnsweredCanceledWithoutDetail(t *testing.T) {
	t.Parallel()
	a := newAccounts(t, nil)
	token, _ := a.signIn("sub-1", "one@example.test", "One")

	// Take the request context a signed-in request has, then cancel it.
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
	ctx, cancel := context.WithCancel(<-captured)
	cancel()

	in := api.NewInterceptor(discard())
	call := in.WrapUnary(func(ctx context.Context, _ connect.AnyRequest) (connect.AnyResponse, error) {
		return nil, ctx.Err()
	})
	_, err = call(ctx, connect.NewRequest(&nommiev1.GetMeRequest{}))
	var ce *connect.Error
	if !errors.As(err, &ce) {
		t.Fatalf("got %v, want a connect error", err)
	}
	if ce.Code() != connect.CodeCanceled {
		t.Errorf("code = %v, want canceled", ce.Code())
	}
	if len(ce.Details()) != 0 {
		t.Errorf("%d details, want none", len(ce.Details()))
	}
}

type discardWriter struct{}

func (discardWriter) Header() http.Header         { return http.Header{} }
func (discardWriter) Write(b []byte) (int, error) { return len(b), nil }
func (discardWriter) WriteHeader(int)             {}
