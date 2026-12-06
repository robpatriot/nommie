package trace_test

import (
	"bytes"
	"context"
	"encoding/json"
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

func TestContextID(t *testing.T) {
	if got := trace.ID(context.Background()); got != "" {
		t.Errorf("ID of a bare context = %q, want empty", got)
	}
	ctx := trace.WithID(context.Background(), clientID)
	if got := trace.ID(ctx); got != clientID {
		t.Errorf("ID = %q, want %q", got, clientID)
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
		"missing":   nil,
		"empty":     {trace.Header: ""},
		"short":     {trace.Header: "abc"},
		"upper":     {trace.Header: strings.ToUpper(clientID)},
		"not hex":   {trace.Header: strings.Repeat("z", 32)},
		"too long":  {trace.Header: clientID + clientID},
		"injection": {trace.Header: "abc def"},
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

func TestMiddlewareFreshIDPerRequest(t *testing.T) {
	a, _ := serve(t, nil)
	b, _ := serve(t, nil)
	if a == b {
		t.Errorf("two requests got the same id %q", a)
	}
}

// logLine writes one record through a handler built by build and decodes it.
func logLine(t *testing.T, ctx context.Context, build func(slog.Handler) slog.Handler) map[string]any {
	t.Helper()
	var buf bytes.Buffer
	log := slog.New(build(trace.NewLogHandler(slog.NewJSONHandler(&buf, nil))))
	log.InfoContext(ctx, "hello")
	var line map[string]any
	if err := json.Unmarshal(buf.Bytes(), &line); err != nil {
		t.Fatalf("decoding %q: %v", buf.String(), err)
	}
	return line
}

func identity(h slog.Handler) slog.Handler { return h }

func TestLogHandlerAddsID(t *testing.T) {
	builders := map[string]func(slog.Handler) slog.Handler{
		"plain":     identity,
		"WithAttrs": func(h slog.Handler) slog.Handler { return h.WithAttrs([]slog.Attr{slog.String("k", "v")}) },
		"WithGroup": func(h slog.Handler) slog.Handler { return h.WithGroup("g") },
		"both": func(h slog.Handler) slog.Handler {
			return h.WithAttrs([]slog.Attr{slog.String("k", "v")}).WithGroup("g")
		},
		"group,attr": func(h slog.Handler) slog.Handler {
			return h.WithGroup("g").WithAttrs([]slog.Attr{slog.String("k", "v")})
		},
	}
	for name, build := range builders {
		t.Run(name, func(t *testing.T) {
			with := logLine(t, trace.WithID(context.Background(), clientID), build)
			found := false
			var walk func(m map[string]any)
			walk = func(m map[string]any) {
				for k, v := range m {
					if k == trace.LogKey && v == clientID {
						found = true
					}
					if sub, ok := v.(map[string]any); ok {
						walk(sub)
					}
				}
			}
			walk(with)
			if !found {
				t.Errorf("line has no %s=%s: %v", trace.LogKey, clientID, with)
			}

			without := logLine(t, context.Background(), build)
			if _, ok := without[trace.LogKey]; ok {
				t.Errorf("line without an id carries %s: %v", trace.LogKey, without)
			}
			if g, ok := without["g"].(map[string]any); ok {
				if _, ok := g[trace.LogKey]; ok {
					t.Errorf("line without an id carries %s: %v", trace.LogKey, without)
				}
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
