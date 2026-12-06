// Package trace gives every request an id that ties its log lines to the
// error a user sees (D-21).
package trace

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"net/http"
)

// Header is the request and response header that carries the id.
const Header = "X-Trace-Id"

// LogKey is the attribute that carries the id on a log line.
const LogKey = "trace_id"

// idBytes is the length of an id before it is written as hex.
const idBytes = 16

// NewID returns a fresh random id.
func NewID() string {
	var b [idBytes]byte
	// crypto/rand.Read never fails: it ends the process if the system has no
	// randomness to give.
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// Valid reports whether id is well-formed: 32 lower-case hex characters.
func Valid(id string) bool {
	if len(id) != 2*idBytes {
		return false
	}
	for _, c := range []byte(id) {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

type contextKey struct{}

// WithID returns a context that carries the id.
func WithID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, contextKey{}, id)
}

// ID returns the id the context carries, or "" if it carries none.
func ID(ctx context.Context) string {
	id, _ := ctx.Value(contextKey{}).(string)
	return id
}

// Middleware gives each request its id: the one the client sent if it is
// well-formed, and otherwise a fresh one. The id is put in the request's
// context and on the response.
//
// A client's id is used for matching logs only. It is chosen by the client,
// so it identifies nobody and proves nothing.
func Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get(Header)
		if !Valid(id) {
			id = NewID()
		}
		w.Header().Set(Header, id)
		next.ServeHTTP(w, r.WithContext(WithID(r.Context(), id)))
	})
}

// NewLogHandler returns a handler that adds the context's id to every record
// it passes to next. A line carries the id only when it is logged with the
// request's context: log.InfoContext, not log.Info.
//
// The id is always a top-level attribute, so one search finds every line of
// a request, whatever groups the logger that wrote it has.
func NewLogHandler(next slog.Handler) slog.Handler {
	return logHandler{root: next, next: next, derive: func(h slog.Handler) slog.Handler { return h }}
}

// A logHandler remembers how its logger was derived from the root one. An
// attribute added to a handler lands inside the groups opened before it, so
// the id cannot be added to next: it is added to the root, and the
// derivation is applied again on top.
type logHandler struct {
	root slog.Handler
	// next is derive(root), kept for the lines that carry no id.
	next   slog.Handler
	derive func(slog.Handler) slog.Handler
}

func (h logHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.next.Enabled(ctx, level)
}

func (h logHandler) Handle(ctx context.Context, record slog.Record) error {
	id := ID(ctx)
	if id == "" {
		return h.next.Handle(ctx, record)
	}
	withID := h.root.WithAttrs([]slog.Attr{slog.String(LogKey, id)})
	return h.derive(withID).Handle(ctx, record)
}

func (h logHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return h.derived(func(next slog.Handler) slog.Handler { return next.WithAttrs(attrs) })
}

func (h logHandler) WithGroup(name string) slog.Handler {
	return h.derived(func(next slog.Handler) slog.Handler { return next.WithGroup(name) })
}

// derived returns the handler one step further from the root.
func (h logHandler) derived(step func(slog.Handler) slog.Handler) logHandler {
	return logHandler{
		root:   h.root,
		next:   step(h.next),
		derive: func(root slog.Handler) slog.Handler { return step(h.derive(root)) },
	}
}
