package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"
	"time"

	"github.com/robpatriot/nommie/internal/api"
	"github.com/robpatriot/nommie/internal/trace"
)

const (
	livenessPath  = "/healthz"
	readinessPath = "/readyz"
	versionPath   = "/api/version"
	// readinessTimeout bounds the readiness query, so that a database that
	// does not answer reads as not ready and not as a hung call.
	readinessTimeout = 2 * time.Second
)

// A pinger runs a trivial query against the database. The pool is one.
type pinger interface {
	Ping(ctx context.Context) error
}

// newHandler returns the server's whole HTTP handler: the health checks, the
// commit the server was built from, and api for everything else under /api/.
// Every request gets a trace id first, so that the line logged for it
// carries one.
func newHandler(log *slog.Logger, db pinger, commit string, api http.Handler) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+livenessPath, handleLiveness)
	mux.Handle("GET "+readinessPath, handleReadiness(log, db))
	// More specific than "/api/", so it wins for GET. Any other method falls
	// through to api, which knows no such call.
	mux.Handle("GET "+versionPath, handleVersion(commit))
	mux.Handle("/api/", api)
	return trace.Middleware(logRequests(log, mux))
}

// handleLiveness answers whenever the process can serve HTTP. It checks no
// dependency, so a database outage never gets the process restarted.
func handleLiveness(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

// handleReadiness answers whether the server can reach the database now.
// Nothing remembers the answer: each call asks again.
func handleReadiness(log *slog.Logger, db pinger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), readinessTimeout)
		defer cancel()
		if err := db.Ping(ctx); err != nil {
			log.WarnContext(r.Context(), "not ready", "error", err)
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

// handleVersion answers the commit the server was built from, so that a
// deploy can be confirmed from outside. It needs no session and touches
// neither the database nor any limit: refusing it would cost as much as
// answering.
func handleVersion(commit string) http.Handler {
	body, err := json.Marshal(struct {
		Commit string `json:"commit"`
	}{commit})
	if err != nil {
		// A struct of one string always encodes.
		panic(err)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(body)
	})
}

// logRequests logs one line for each request, when it ends. A health
// check that succeeds is not logged: a monitor calls one every few seconds.
//
// The line names the path and never the query, which can carry a secret such
// as a sign-in code. It names the compatibility number a page sent, when it
// sent a well-formed one, so that the pages a rise of the number would refuse
// can be counted beforehand, and likewise the page's build id, so that the
// builds still in use can be.
//
// A handler that panics is logged here too, with its trace id, and its
// request line reports status 500. The connection is then aborted. Left to
// itself the HTTP server would print the panic as plain text with no id.
func logRequests(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w}
		defer func() {
			status := rec.status()
			panicked := recover()
			if panicked != nil {
				status = http.StatusInternalServerError
				// A handler panics with this value to abort a response on
				// purpose; it is not a fault.
				if panicked != http.ErrAbortHandler {
					log.ErrorContext(r.Context(), "handler panicked",
						"panic", fmt.Sprint(panicked),
						"stack", string(debug.Stack()),
					)
				}
			}
			healthCheck := r.URL.Path == livenessPath || r.URL.Path == readinessPath
			if !healthCheck || status >= http.StatusBadRequest {
				attrs := []any{
					"method", r.Method,
					"path", r.URL.Path,
					"status", status,
					"duration_ms", time.Since(start).Milliseconds(),
				}
				if number, sent := api.ClientCompatibility(r.Header); sent {
					attrs = append(attrs, "compatibility", number)
				}
				if id, sent := api.ClientBuild(r.Header); sent {
					attrs = append(attrs, "build", id)
				}
				log.InfoContext(r.Context(), "request", attrs...)
			}
			if panicked != nil {
				// Already logged: this value ends the response without the
				// HTTP server printing the panic a second time.
				panic(http.ErrAbortHandler)
			}
		}()
		next.ServeHTTP(rec, r)
	})
}

// A statusRecorder notes the status a handler answers with.
type statusRecorder struct {
	http.ResponseWriter
	code int
}

func (r *statusRecorder) WriteHeader(code int) {
	if r.code == 0 {
		r.code = code
	}
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Write(b []byte) (int, error) {
	if r.code == 0 {
		r.code = http.StatusOK
	}
	return r.ResponseWriter.Write(b)
}

// status returns the status sent. A handler that wrote nothing sent 200.
func (r *statusRecorder) status() int {
	if r.code == 0 {
		return http.StatusOK
	}
	return r.code
}

// Unwrap gives http.ResponseController the writer underneath, so that
// flushing a stream and setting its deadlines still work through the
// recorder.
func (r *statusRecorder) Unwrap() http.ResponseWriter {
	return r.ResponseWriter
}

// Flush sends what has been written so far. Code that streams may ask the
// writer for http.Flusher directly and not through a ResponseController.
func (r *statusRecorder) Flush() {
	// The error is that the writer underneath cannot flush, and Flush has no
	// way to report it.
	_ = http.NewResponseController(r.ResponseWriter).Flush()
}
