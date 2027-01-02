package trace_test

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/robpatriot/nommie/internal/trace"
)

const clientID = "0123456789abcdef0123456789abcdef"

func TestNewID(t *testing.T) {
	seen := map[string]bool{}
	for range 200 {
		id := trace.NewID()
		if !trace.Valid(id) {
			t.Fatalf("NewID() = %q, not well-formed", id)
		}
		if seen[id] {
			t.Fatalf("NewID() repeated %q", id)
		}
		seen[id] = true
	}
}

func TestValid(t *testing.T) {
	cases := []struct {
		id   string
		want bool
	}{
		{clientID, true},
		{strings.Repeat("0", 32), true},
		{strings.Repeat("f", 32), true},
		{"", false},
		{clientID[:31], false},
		{clientID + "0", false},
		{strings.ToUpper(clientID), false},
		{"0123456789abcdef0123456789abcdeg", false},
		{"0123456789abcdef0123456789abcde ", false},
		{" 0123456789abcdef0123456789abcdef", false},
		{"0123456789abcdef0123456789abcde\n", false},
		{"0123456789abcdef-0123456789abcdef", false},
	}
	for _, tc := range cases {
		if got := trace.Valid(tc.id); got != tc.want {
			t.Errorf("Valid(%q) = %v, want %v", tc.id, got, tc.want)
		}
	}
}

// serve runs one request through the middleware and returns the id the
// handler saw in its context and the response.
func serve(t *testing.T, header map[string]string) (seen string, resp *http.Response) {
	t.Helper()
	h := trace.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = trace.ID(r.Context())
	}))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	for k, v := range header {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return seen, rec.Result()
}

func TestMiddlewareKeepsWellFormedClientID(t *testing.T) {
	seen, resp := serve(t, map[string]string{trace.Header: clientID})
	if seen != clientID {
		t.Errorf("context id = %q, want %q", seen, clientID)
	}
	if got := resp.Header.Get(trace.Header); got != clientID {
		t.Errorf("response id = %q, want %q", got, clientID)
	}
}

func TestMiddlewareReplacesBadOrMissingID(t *testing.T) {
	cases := map[string]map[string]string{
		"missing": nil,
		"not hex": {trace.Header: strings.Repeat("z", 32)},
	}
	for name, header := range cases {
		t.Run(name, func(t *testing.T) {
			seen, resp := serve(t, header)
			if !trace.Valid(seen) {
				t.Fatalf("context id = %q, want a well-formed id", seen)
			}
			if bad := header[trace.Header]; seen == bad {
				t.Errorf("kept the client's bad id %q", bad)
			}
			if got := resp.Header.Get(trace.Header); got != seen {
				t.Errorf("response id = %q, context id = %q; want equal", got, seen)
			}
		})
	}
}

func TestLogHandlerEnabledFollowsNext(t *testing.T) {
	next := slog.NewJSONHandler(&bytes.Buffer{}, &slog.HandlerOptions{Level: slog.LevelWarn})
	h := trace.NewLogHandler(next)
	if h.Enabled(context.Background(), slog.LevelInfo) {
		t.Error("Info enabled, want disabled as in next")
	}
	if !h.Enabled(context.Background(), slog.LevelError) {
		t.Error("Error disabled, want enabled as in next")
	}
}
