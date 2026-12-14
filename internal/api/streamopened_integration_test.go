//go:build integration

package api_test

import (
	"context"
	"log/slog"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"connectrpc.com/connect"

	"github.com/robpatriot/nommie/internal/api"
	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
	"github.com/robpatriot/nommie/internal/ratelimit"
	"github.com/robpatriot/nommie/internal/trace"
)

const streamOpened = "stream opened"

// tracedTo returns a logger that records into the sink and adds the trace id
// of the context to each line, as the server's own logger does.
func tracedTo(s *sink) *slog.Logger {
	return slog.New(trace.NewLogHandler(&attrSink{sink: s}))
}

// attrSink is a handler that keeps the attributes added with WithAttrs, which
// the trace handler may use to add the id, and records into a sink.
type attrSink struct {
	sink  *sink
	attrs []slog.Attr
}

func (h *attrSink) Enabled(context.Context, slog.Level) bool { return true }

func (h *attrSink) WithAttrs(a []slog.Attr) slog.Handler {
	return &attrSink{sink: h.sink, attrs: append(append([]slog.Attr(nil), h.attrs...), a...)}
}

func (h *attrSink) WithGroup(string) slog.Handler { return h }

func (h *attrSink) Handle(ctx context.Context, r slog.Record) error {
	r = r.Clone()
	r.AddAttrs(h.attrs...)
	return h.sink.Handle(ctx, r)
}

func opened(s *sink) []logged {
	var out []logged
	for _, l := range s.all() {
		if l.msg == streamOpened {
			out = append(out, l)
		}
	}
	return out
}

// An admitted stream is logged once, at info, naming its procedure and
// carrying the trace id the response carries, before the handler runs.
func TestAnAdmittedStreamIsLoggedOnceBeforeItsHandlerRuns(t *testing.T) {
	t.Parallel()
	a := newAccounts(t, nil)
	token, _ := a.signIn("sub-1", "one@example.test", "One")
	logs := &sink{}

	var seenAtStart atomic.Int64
	impl := streamFunc(func(context.Context, *connect.Request[nommiev1.GetMeRequest], *connect.ServerStream[nommiev1.GetMeResponse]) error {
		seenAtStart.Store(int64(len(opened(logs))))
		return nil
	})
	srv := serveStream(t, impl, api.NewInterceptor(tracedTo(logs)), a.front())
	header, err := callStream(t, srv.URL, srv.Client(), cookie(token))
	if err != nil {
		t.Fatalf("the stream failed: %v", err)
	}

	lines := opened(logs)
	if len(lines) != 1 {
		t.Fatalf("%d lines say %q, want 1: %v", len(lines), streamOpened, lines)
	}
	if got := seenAtStart.Load(); got != 1 {
		t.Errorf("%d such lines were logged when the handler started, want 1", got)
	}
	line := lines[0]
	if line.level != slog.LevelInfo {
		t.Errorf("level = %v, want info", line.level)
	}
	if line.attrs["procedure"] != getMe {
		t.Errorf("procedure = %q, want %q", line.attrs["procedure"], getMe)
	}
	id := line.attrs[trace.LogKey]
	if !trace.Valid(id) {
		t.Errorf("the line's trace id %q is not well-formed", id)
	}
	if got := header.Get(trace.Header); got != id {
		t.Errorf("line trace id %q, response %s %q: they must be equal", id, trace.Header, got)
	}
}

// The line holds nothing that identifies the caller.
func TestTheStreamOpenedLineHoldsNoPersonalData(t *testing.T) {
	t.Parallel()
	a := newAccounts(t, nil)
	const email, name = "distinctive.person@example.test", "Distinctive Person"
	token, user := a.signIn("sub-distinct", email, name)
	logs := &sink{}
	impl := streamFunc(func(context.Context, *connect.Request[nommiev1.GetMeRequest], *connect.ServerStream[nommiev1.GetMeResponse]) error {
		return nil
	})
	srv := serveStream(t, impl, api.NewInterceptor(tracedTo(logs)), a.front())
	if _, err := callStream(t, srv.URL, srv.Client(), cookie(token)); err != nil {
		t.Fatalf("the stream failed: %v", err)
	}
	lines := opened(logs)
	if len(lines) != 1 {
		t.Fatalf("%d lines say %q, want 1", len(lines), streamOpened)
	}
	text := lines[0].text()
	for _, personal := range []string{email, name, "sub-distinct", "127.0.0.1", "::1"} {
		if strings.Contains(text, personal) {
			t.Errorf("the line holds %q: %v", personal, lines[0])
		}
	}
	for k, v := range lines[0].attrs {
		if v == strconv.FormatInt(int64(user.ID), 10) {
			t.Errorf("attribute %s holds the user id: %v", k, lines[0])
		}
	}
}

// A unary call by a signed-in caller logs no such line.
func TestAnAdmittedUnaryCallLogsNoStreamOpenedLine(t *testing.T) {
	t.Parallel()
	a := newAccounts(t, nil)
	token, _ := a.signIn("sub-1", "one@example.test", "One")
	logs := &sink{}
	impl := userFunc(func(context.Context, *connect.Request[nommiev1.GetMeRequest]) (*connect.Response[nommiev1.GetMeResponse], error) {
		return connect.NewResponse(&nommiev1.GetMeResponse{}), nil
	})
	srv := serveUnary(t, impl, api.NewInterceptor(tracedTo(logs)), a.front())
	if _, err := callUnary(t, srv.URL, srv.Client(), cookie(token)); err != nil {
		t.Fatalf("the call failed: %v", err)
	}
	if lines := opened(logs); len(lines) != 0 {
		t.Errorf("a unary call logged %v", lines)
	}
}

// A stream refused for the rate limit, from a caller who has a valid session,
// logs no such line.
func TestASignedInStreamOverTheLimitLogsNoStreamOpenedLine(t *testing.T) {
	t.Parallel()
	a := newAccounts(t, nil)
	token, _ := a.signIn("sub-1", "one@example.test", "One")
	logs := &sink{}
	impl := streamFunc(func(context.Context, *connect.Request[nommiev1.GetMeRequest], *connect.ServerStream[nommiev1.GetMeResponse]) error {
		return nil
	})
	srv := serveStream(t, impl, api.NewInterceptor(tracedTo(logs)),
		through(tracedTo(logs), slow(1), ratelimit.Proxies{}, a.svc.Middleware))
	if _, err := callStream(t, srv.URL, srv.Client(), cookie(token)); err != nil {
		t.Fatalf("the stream within the limit failed: %v", err)
	}
	_, err := callStream(t, srv.URL, srv.Client(), cookie(token))
	if connect.CodeOf(err) != connect.CodeResourceExhausted {
		t.Fatalf("the second stream: %v, want it rate limited", err)
	}
	if lines := opened(logs); len(lines) != 1 {
		t.Errorf("%d %q lines for one admitted and one refused stream, want 1: %v", len(lines), streamOpened, lines)
	}
}
