//go:build integration

package api_test

import (
	"context"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robpatriot/nommie/internal/account"
	"github.com/robpatriot/nommie/internal/api"
	"github.com/robpatriot/nommie/internal/auth"
	"github.com/robpatriot/nommie/internal/ratelimit"
)

// queryCounter counts the queries a pool sends.
type queryCounter struct{ n atomic.Int64 }

func (c *queryCounter) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	c.n.Add(1)
	return ctx
}

func (c *queryCounter) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// tracedService returns a sign-in service on the accounts' database whose
// queries are counted.
func tracedService(t *testing.T, a *accounts) (*auth.Service, *queryCounter) {
	t.Helper()
	counter := &queryCounter{}
	cfg := a.pool.Config()
	cfg.ConnConfig.Tracer = counter
	traced, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(traced.Close)
	svc, err := auth.New(traced, discard(), authConfig())
	if err != nil {
		t.Fatal(err)
	}
	return svc, counter
}

// A call over the limit is refused before its session is looked up, so it
// costs no query. The first call, within the limit, does look it up: that is
// what makes the count of zero mean something.
func TestARefusedCallCostsNoQuery(t *testing.T) {
	t.Parallel()
	a := newAccounts(t, nil)
	token, _ := a.signIn("sub-1", "one@example.test", "One")
	svc, counter := tracedService(t, a)
	h := api.NewHandler(api.Config{
		Log: discard(), Auth: svc, Accounts: account.New(a.pool),
		Limits: api.Limits{Calls: slow(1), SignIn: roomy, StreamsPerUser: manyStreams, StreamsPerAddress: manyStreams},
	})
	srv := start(t, h)
	base := srv.URL + api.Prefix

	before := counter.n.Load()
	if _, err := callUnary(t, base, srv.Client(), cookie(token)); err != nil {
		t.Fatalf("the first call: %v", err)
	}
	if counter.n.Load() == before {
		t.Fatal("a call within the limit sent no query: the session was not looked up, so this test cannot tell anything")
	}

	before = counter.n.Load()
	_, err := callUnary(t, base, srv.Client(), cookie(token))
	if connect.CodeOf(err) != connect.CodeResourceExhausted {
		t.Fatalf("the second call: %v, want rate limited", err)
	}
	if after := counter.n.Load(); after != before {
		t.Errorf("a refused call sent %d queries, want none", after-before)
	}
	_, err = callUnary(t, base, srv.Client(), cookie("made-up-token"))
	if connect.CodeOf(err) != connect.CodeResourceExhausted {
		t.Fatalf("a call with a made-up cookie: %v, want rate limited", err)
	}
	if after := counter.n.Load(); after != before {
		t.Errorf("a refused call sent %d queries, want none", after-before)
	}
}

// A sign-in endpoint applies its limit before it looks up the session, so a
// refused request costs no query.
func TestARefusedSignInRequestCostsNoQuery(t *testing.T) {
	t.Parallel()
	a := newAccounts(t, nil)
	token, _ := a.signIn("sub-1", "one@example.test", "One")
	svc, counter := tracedService(t, a)
	h := api.NewHandler(api.Config{
		Log: discard(), Auth: svc, Accounts: account.New(a.pool),
		Limits: api.Limits{Calls: roomy, SignIn: ratelimit.Limit{Burst: 1, Every: time.Hour}, StreamsPerUser: manyStreams, StreamsPerAddress: manyStreams},
	})
	srv := start(t, h)

	// The callback of an attempt nobody made does nothing of its own, so any
	// query is the lookup of the session.
	get := func() int {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+auth.CallbackPath, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Cookie", sessionCookie+"="+token)
		client := *srv.Client()
		client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		return res.StatusCode
	}

	before := counter.n.Load()
	if got := get(); got == http.StatusTooManyRequests {
		t.Fatal("the first request was refused")
	}
	if counter.n.Load() == before {
		t.Fatal("a request within the limit sent no query: the session was not looked up, so this test cannot tell anything")
	}
	before = counter.n.Load()
	if got := get(); got != http.StatusTooManyRequests {
		t.Fatalf("status %d over the limit, want 429", got)
	}
	if after := counter.n.Load(); after != before {
		t.Errorf("a refused request sent %d queries, want none", after-before)
	}
}
