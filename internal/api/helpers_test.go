package api_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robpatriot/nommie/internal/api"
	"github.com/robpatriot/nommie/internal/auth"
	"github.com/robpatriot/nommie/internal/gen/compatibility"
	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
	"github.com/robpatriot/nommie/internal/gen/nommie/v1/nommiev1connect"
	"github.com/robpatriot/nommie/internal/openstreams"
	"github.com/robpatriot/nommie/internal/trace"
)

// secret is a value that must never reach a response: tests put it in the
// cause of an error and look for it in what the caller receives.
const secret = "SECRET-CAUSE-7731"

const getMe = nommiev1connect.UserServiceGetMeProcedure

// A sink records what is logged, every attribute flattened to text.
type sink struct {
	mu      sync.Mutex
	records []logged
}

type logged struct {
	level slog.Level
	msg   string
	attrs map[string]string
}

// text is the whole line as one string, for searching.
func (l logged) text() string {
	var b strings.Builder
	b.WriteString(l.msg)
	for k, v := range l.attrs {
		fmt.Fprintf(&b, " %s=%s", k, v)
	}
	return b.String()
}

func (s *sink) Enabled(context.Context, slog.Level) bool { return true }
func (s *sink) WithAttrs([]slog.Attr) slog.Handler       { return s }
func (s *sink) WithGroup(string) slog.Handler            { return s }
func (s *sink) Handle(_ context.Context, r slog.Record) error {
	l := logged{level: r.Level, msg: r.Message, attrs: map[string]string{}}
	r.Attrs(func(a slog.Attr) bool {
		l.attrs[a.Key] = a.Value.Resolve().String()
		return true
	})
	s.mu.Lock()
	defer s.mu.Unlock()
	s.records = append(s.records, l)
	return nil
}

func (s *sink) all() []logged {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]logged(nil), s.records...)
}

// about returns the lines that name the procedure, other than the one a
// stream logs as it opens: they are the lines that say how a call ended.
func (s *sink) about(procedure string) []logged {
	var out []logged
	for _, l := range s.all() {
		if l.attrs["procedure"] == procedure && l.msg != "stream opened" {
			out = append(out, l)
		}
	}
	return out
}

func slogTo(s *sink) *slog.Logger { return slog.New(s) }

// manyStreams is a limit on open streams that no test of another rule comes
// near.
const manyStreams = 1 << 20

// newInterceptor returns an interceptor whose limits on open streams no test
// of another rule comes near.
func newInterceptor(log *slog.Logger) *api.Interceptor {
	return api.NewInterceptor(log, uncheckedStreams(), manyStreams, manyStreams)
}

// uncheckedStreams returns a list of open streams that is never run: it
// counts them, and ends none with its session.
func uncheckedStreams() *openstreams.List {
	return openstreams.New(nil, nil, discard())
}

func discard() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

const publicURL = "http://localhost:8080"

// sessionCookie is the name of the session cookie on the site of authConfig.
var sessionCookie = auth.SessionCookieName(publicURL)

func authConfig() auth.Config {
	return auth.Config{
		PublicURL:    publicURL,
		IssuerURL:    "http://localhost:9000",
		ClientID:     "client-id",
		ClientSecret: "client-secret",
	}
}

// signedOutOnly returns a sign-in service that holds no database. It can only
// tell that a request carries no session, which is all a signed-out test
// needs.
func signedOutOnly(t testing.TB) *auth.Service {
	t.Helper()
	svc, err := auth.New((*pgxpool.Pool)(nil), discard(), authConfig())
	if err != nil {
		t.Fatalf("auth.New: %v", err)
	}
	return svc
}

// newHTTPClient returns a client with connections of its own. A test server
// that closes also closes the idle connections of http.DefaultTransport, which
// loses an answer with no body that is arriving on one in a parallel test.
func newHTTPClient(t testing.TB) *http.Client {
	t.Helper()
	client := &http.Client{Transport: &http.Transport{}}
	t.Cleanup(client.CloseIdleConnections)
	return client
}

// start serves h behind the trace middleware, which the production server
// also puts in front.
func start(t testing.TB, h http.Handler) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(trace.Middleware(h))
	t.Cleanup(srv.Close)
	return srv
}

type userFunc func(context.Context, *connect.Request[nommiev1.GetMeRequest]) (*connect.Response[nommiev1.GetMeResponse], error)

func (f userFunc) GetMe(ctx context.Context, r *connect.Request[nommiev1.GetMeRequest]) (*connect.Response[nommiev1.GetMeResponse], error) {
	return f(ctx, r)
}

func (userFunc) SetDisplayName(context.Context, *connect.Request[nommiev1.SetDisplayNameRequest]) (*connect.Response[nommiev1.SetDisplayNameResponse], error) {
	return nil, errors.New("not served")
}

func (userFunc) SetSetting(context.Context, *connect.Request[nommiev1.SetSettingRequest]) (*connect.Response[nommiev1.SetSettingResponse], error) {
	return nil, errors.New("not served")
}

func (userFunc) WatchUser(context.Context, *connect.Request[nommiev1.WatchUserRequest], *connect.ServerStream[nommiev1.WatchUserResponse]) error {
	return errors.New("not served")
}

type streamFunc func(context.Context, *connect.Request[nommiev1.GetMeRequest], *connect.ServerStream[nommiev1.GetMeResponse]) error

// unreachable is a call that fails the test if it runs.
func unreachable(t testing.TB) userFunc {
	return func(context.Context, *connect.Request[nommiev1.GetMeRequest]) (*connect.Response[nommiev1.GetMeResponse], error) {
		t.Error("the call ran, though the interceptor should have refused it")
		return connect.NewResponse(&nommiev1.GetMeResponse{}), nil
	}
}

func unreachableStream(t testing.TB) streamFunc {
	return func(context.Context, *connect.Request[nommiev1.GetMeRequest], *connect.ServerStream[nommiev1.GetMeResponse]) error {
		t.Error("the stream ran, though the interceptor should have refused it")
		return nil
	}
}

// serveUnary serves impl as the user service, with the interceptor, behind
// wrap (which may be nil).
func serveUnary(t testing.TB, impl nommiev1connect.UserServiceHandler, in connect.Interceptor, wrap func(http.Handler) http.Handler) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	path, h := nommiev1connect.NewUserServiceHandler(impl, connect.WithInterceptors(in))
	mux.Handle(path, h)
	return start(t, wrapped(mux, wrap))
}

// serveStream serves impl as a server stream at the procedure of GetMe.
func serveStream(t testing.TB, impl streamFunc, in connect.Interceptor, wrap func(http.Handler) http.Handler) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.Handle(getMe, connect.NewServerStreamHandler(getMe, impl, connect.WithInterceptors(in)))
	return start(t, wrapped(mux, wrap))
}

func wrapped(h http.Handler, wrap func(http.Handler) http.Handler) http.Handler {
	if wrap == nil {
		return h
	}
	return wrap(h)
}

// compatible returns the option that makes a client send this build's
// compatibility number with every call and stream, as the page does.
func compatible() connect.ClientOption {
	return connect.WithInterceptors(sendsCompatibility{})
}

type sendsCompatibility struct{}

func (sendsCompatibility) WrapUnary(next connect.UnaryFunc) connect.UnaryFunc {
	return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
		withCompatibility(req.Header())
		return next(ctx, req)
	}
}

func (sendsCompatibility) WrapStreamingClient(next connect.StreamingClientFunc) connect.StreamingClientFunc {
	return func(ctx context.Context, spec connect.Spec) connect.StreamingClientConn {
		conn := next(ctx, spec)
		withCompatibility(conn.RequestHeader())
		return conn
	}
}

func (sendsCompatibility) WrapStreamingHandler(next connect.StreamingHandlerFunc) connect.StreamingHandlerFunc {
	return next
}

// withCompatibility gives a request's headers this build's compatibility
// number, unless they already name the header: a test that names it, even
// with no value, means what it sent.
func withCompatibility(h http.Header) {
	if _, named := h[http.CanonicalHeaderKey(api.CompatibilityHeader)]; named {
		return
	}
	h.Set(api.CompatibilityHeader, strconv.Itoa(compatibility.Number))
}

// requestHeader copies header for a request, with this build's
// compatibility number unless header names it. A header named with no values
// is left out, so a test can send none.
func requestHeader(header http.Header) http.Header {
	out := http.Header{}
	for k, vs := range header {
		for _, v := range vs {
			out.Add(k, v)
		}
	}
	if _, named := header[http.CanonicalHeaderKey(api.CompatibilityHeader)]; !named {
		out.Set(api.CompatibilityHeader, strconv.Itoa(compatibility.Number))
	}
	return out
}

// compatibleRequest returns a request of GetMe that carries this build's
// compatibility number, for a test that calls the interceptor directly.
func compatibleRequest() *connect.Request[nommiev1.GetMeRequest] {
	req := connect.NewRequest(&nommiev1.GetMeRequest{})
	maps.Copy(req.Header(), requestHeader(nil))
	return req
}

// callUnary makes the call with the headers and returns the error. The
// call carries this build's compatibility number unless header names the
// header; named with no values, no number is sent.
func callUnary(t testing.TB, base string, hc *http.Client, header http.Header) (*connect.Response[nommiev1.GetMeResponse], error) {
	t.Helper()
	client := nommiev1connect.NewUserServiceClient(hc, base)
	req := connect.NewRequest(&nommiev1.GetMeRequest{})
	maps.Copy(req.Header(), requestHeader(header))
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return client.GetMe(ctx, req)
}

// callStream makes the call as a server stream, reads it to the end, and
// returns the response headers and the error the stream ended with. Its
// headers are as callUnary's.
func callStream(t testing.TB, base string, hc *http.Client, header http.Header) (http.Header, error) {
	t.Helper()
	client := connect.NewClient[nommiev1.GetMeRequest, nommiev1.GetMeResponse](hc, base+getMe)
	req := connect.NewRequest(&nommiev1.GetMeRequest{})
	maps.Copy(req.Header(), requestHeader(header))
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	stream, err := client.CallServerStream(ctx, req)
	if err != nil {
		var ce *connect.Error
		if errors.As(err, &ce) {
			return ce.Meta(), err
		}
		return nil, err
	}
	defer func() { _ = stream.Close() }()
	for stream.Receive() {
	}
	return stream.ResponseHeader(), stream.Err()
}

// failure is what a response must hold.
type failure struct {
	connect connect.Code
	code    nommiev1.ErrorCode
	params  map[string]string
}

// requireFailure checks an error response against the specification of
// "What a response holds" and returns the detail. header is the response
// header, which must carry the trace id the detail names.
func requireFailure(t testing.TB, err error, header http.Header, want failure) *nommiev1.ErrorDetail {
	t.Helper()
	var ce *connect.Error
	if !errors.As(err, &ce) {
		t.Fatalf("the call returned %v, want a connect error", err)
	}
	if ce.Code() != want.connect {
		t.Errorf("connect code = %v, want %v", ce.Code(), want.connect)
	}
	if ce.Message() != want.code.String() {
		t.Errorf("message = %q, want the code's name %q", ce.Message(), want.code.String())
	}
	details := ce.Details()
	if len(details) != 1 {
		t.Fatalf("%d details, want exactly one", len(details))
	}
	msg, verr := details[0].Value()
	if verr != nil {
		t.Fatalf("reading the detail: %v", verr)
	}
	detail, ok := msg.(*nommiev1.ErrorDetail)
	if !ok {
		t.Fatalf("the detail is a %T, want ErrorDetail", msg)
	}
	if detail.GetCode() != want.code {
		t.Errorf("detail code = %v, want %v", detail.GetCode(), want.code)
	}
	if !maps.Equal(detail.GetParams(), want.params) {
		t.Errorf("detail params = %v, want %v", detail.GetParams(), want.params)
	}
	if !trace.Valid(detail.GetTraceId()) {
		t.Errorf("trace id %q is not well-formed", detail.GetTraceId())
	}
	if got := header.Get(trace.Header); got == "" || got != detail.GetTraceId() {
		t.Errorf("detail trace id %q, %s header %q: they must be equal", detail.GetTraceId(), trace.Header, got)
	}
	return detail
}

// requireNoLeak checks that nothing of a cause is in what the caller got.
func requireNoLeak(t testing.TB, err error, header http.Header, detail *nommiev1.ErrorDetail, leak string) {
	t.Helper()
	if strings.Contains(err.Error(), leak) {
		t.Errorf("the error text holds the cause: %v", err)
	}
	for k, vs := range header {
		for _, v := range vs {
			if strings.Contains(v, leak) {
				t.Errorf("header %s holds the cause", k)
			}
		}
	}
	if detail != nil && strings.Contains(detail.String(), leak) {
		t.Errorf("the detail holds the cause: %v", detail)
	}
}

// requireLoggedOnce checks that the call was logged by exactly one line that
// names the procedure and the code, and returns it.
func requireLoggedOnce(t testing.TB, logs *sink, codeName string) logged {
	t.Helper()
	lines := logs.about(getMe)
	if len(lines) != 1 {
		t.Fatalf("%d lines name the procedure, want 1: %v", len(lines), lines)
	}
	if !strings.Contains(lines[0].attrs["code"], codeName) {
		t.Errorf("the line's code is %q, want it to name %s: %v", lines[0].attrs["code"], codeName, lines[0])
	}
	return lines[0]
}

func cookie(token string) http.Header {
	return http.Header{"Cookie": {sessionCookie + "=" + token}}
}
