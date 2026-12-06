package trace_test

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"testing"

	"github.com/robpatriot/nommie/internal/trace"
)

func TestLogHandlerKeepsTheIDTopLevel(t *testing.T) {
	const id = "0123456789abcdef0123456789abcdef"
	tests := []struct {
		name   string
		derive func(*slog.Logger) *slog.Logger
	}{
		{"plain", func(l *slog.Logger) *slog.Logger { return l }},
		{"group", func(l *slog.Logger) *slog.Logger { return l.WithGroup("g") }},
		{"attrs then group", func(l *slog.Logger) *slog.Logger { return l.With("a", 1).WithGroup("g") }},
		{"group then attrs", func(l *slog.Logger) *slog.Logger { return l.WithGroup("g").With("a", 1) }},
		{"two groups", func(l *slog.Logger) *slog.Logger { return l.WithGroup("g").WithGroup("h") }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			log := tt.derive(slog.New(trace.NewLogHandler(slog.NewJSONHandler(&out, nil))))
			log.InfoContext(trace.WithID(t.Context(), id), "line", "k", "v")

			var line map[string]any
			if err := json.Unmarshal(out.Bytes(), &line); err != nil {
				t.Fatalf("reading log line %q: %v", out.Bytes(), err)
			}
			if got := line[trace.LogKey]; got != id {
				t.Errorf("top-level %s is %v, want %q; line: %s", trace.LogKey, got, id, out.Bytes())
			}
		})
	}
}

// The derived logger's own attributes and groups must survive the id being
// added beneath them.
func TestLogHandlerKeepsDerivedAttributes(t *testing.T) {
	var out bytes.Buffer
	log := slog.New(trace.NewLogHandler(slog.NewJSONHandler(&out, nil))).With("a", "1").WithGroup("g").With("b", "2")
	log.InfoContext(trace.WithID(t.Context(), "0123456789abcdef0123456789abcdef"), "line", "k", "v")

	var line struct {
		A string
		G struct{ B, K string }
	}
	if err := json.Unmarshal(out.Bytes(), &line); err != nil {
		t.Fatalf("reading log line %q: %v", out.Bytes(), err)
	}
	if line.A != "1" || line.G.B != "2" || line.G.K != "v" {
		t.Errorf("got %+v, want a=1 and g.b=2 and g.k=v; line: %s", line, out.Bytes())
	}
}
