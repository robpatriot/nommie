package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/robpatriot/nommie/internal/api"
	"github.com/robpatriot/nommie/internal/trace"
)

// A fakeDB answers the readiness query with its error.
type fakeDB struct{ err error }

func (f fakeDB) Ping(context.Context) error { return f.err }

// serveOne sends one request to the whole handler and returns the response
// and the lines logged for it.
func serveOne(t *testing.T, db pinger, r *http.Request) (*httptest.ResponseRecorder, []map[string]any) {
	t.Helper()
	var out bytes.Buffer
	log := slog.New(trace.NewLogHandler(slog.NewJSONHandler(&out, nil)))
	rec := httptest.NewRecorder()
	newHandler(log, db, "development", http.NotFoundHandler()).ServeHTTP(rec, r)

	var lines []map[string]any
	for _, raw := range bytes.Split(bytes.TrimSpace(out.Bytes()), []byte("\n")) {
		if len(raw) == 0 {
			continue
		}
		var line map[string]any
		if err := json.Unmarshal(raw, &line); err != nil {
			t.Fatalf("reading log line %q: %v", raw, err)
		}
		lines = append(lines, line)
	}
	return rec, lines
}

func TestReadiness(t *testing.T) {
	tests := []struct {
		name string
		db   fakeDB
		want int
	}{
		{"database answers", fakeDB{}, http.StatusNoContent},
		{"database does not answer", fakeDB{err: errors.New("down")}, http.StatusServiceUnavailable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec, _ := serveOne(t, tt.db, httptest.NewRequest(http.MethodGet, readinessPath, nil))
			if rec.Code != tt.want {
				t.Errorf("got status %d, want %d", rec.Code, tt.want)
			}
		})
	}
}

func TestLivenessIgnoresTheDatabase(t *testing.T) {
	db := fakeDB{err: errors.New("down")}
	rec, _ := serveOne(t, db, httptest.NewRequest(http.MethodGet, livenessPath, nil))
	if rec.Code != http.StatusNoContent {
		t.Errorf("got status %d, want %d", rec.Code, http.StatusNoContent)
	}
}

func TestRequestLog(t *testing.T) {
	down := fakeDB{err: errors.New("down")}
	tests := []struct {
		name       string
		db         fakeDB
		path       string
		wantLogged bool
		wantStatus int
	}{
		{"liveness passing", fakeDB{}, livenessPath, false, 0},
		{"readiness passing", fakeDB{}, readinessPath, false, 0},
		{"readiness failing", down, readinessPath, true, http.StatusServiceUnavailable},
		{"unknown path", fakeDB{}, "/nope", true, http.StatusNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tt.path+"?code=secret", nil)
			rec, lines := serveOne(t, tt.db, req)

			var requests []map[string]any
			for _, line := range lines {
				if line["msg"] == "request" {
					requests = append(requests, line)
				}
			}
			if !tt.wantLogged {
				if len(requests) != 0 {
					t.Fatalf("got request lines %v, want none", requests)
				}
				return
			}
			if len(requests) != 1 {
				t.Fatalf("got %d request lines, want 1: %v", len(requests), lines)
			}
			line := requests[0]
			if got := line["status"]; got != float64(tt.wantStatus) {
				t.Errorf("logged status %v, want %d", got, tt.wantStatus)
			}
			if got := line["path"]; got != tt.path {
				t.Errorf("logged path %v, want %q without its query", got, tt.path)
			}
			if got, want := line[trace.LogKey], rec.Header().Get(trace.Header); got != want || want == "" {
				t.Errorf("logged trace id %v, want the response's %q", got, want)
			}
		})
	}
}

// A flushRecorder notes that it was flushed.
type flushRecorder struct {
	http.ResponseWriter
	flushed bool
}

func (f *flushRecorder) Flush() { f.flushed = true }

func TestStatusRecorderPassesFlushThrough(t *testing.T) {
	tests := []struct {
		name  string
		flush func(http.ResponseWriter) error
	}{
		{"as http.Flusher", func(w http.ResponseWriter) error {
			f, ok := w.(http.Flusher)
			if !ok {
				return errors.New("the writer is no http.Flusher")
			}
			f.Flush()
			return nil
		}},
		{"through a ResponseController", func(w http.ResponseWriter) error {
			return http.NewResponseController(w).Flush()
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			under := &flushRecorder{ResponseWriter: httptest.NewRecorder()}
			if err := tt.flush(&statusRecorder{ResponseWriter: under}); err != nil {
				t.Fatalf("flushing: %v", err)
			}
			if !under.flushed {
				t.Error("the writer underneath was not flushed")
			}
		})
	}
}

func TestStatusRecorderStatus(t *testing.T) {
	tests := []struct {
		name string
		act  func(http.ResponseWriter)
		want int
	}{
		{"nothing written", func(http.ResponseWriter) {}, http.StatusOK},
		{"body only", func(w http.ResponseWriter) { _, _ = w.Write([]byte("x")) }, http.StatusOK},
		{"header", func(w http.ResponseWriter) { w.WriteHeader(http.StatusTeapot) }, http.StatusTeapot},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := &statusRecorder{ResponseWriter: httptest.NewRecorder()}
			tt.act(rec)
			if got := rec.status(); got != tt.want {
				t.Errorf("got status %d, want %d", got, tt.want)
			}
		})
	}
}

func TestRequestLogOfAPanickingHandler(t *testing.T) {
	tests := []struct {
		name      string
		value     any
		wantFault bool
	}{
		{"a fault", "boom", true},
		{"a deliberate abort", http.ErrAbortHandler, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			log := slog.New(trace.NewLogHandler(slog.NewJSONHandler(&out, nil)))
			handler := trace.Middleware(logRequests(log, http.HandlerFunc(
				func(http.ResponseWriter, *http.Request) { panic(tt.value) },
			)))

			const id = "0123456789abcdef0123456789abcdef"
			req := httptest.NewRequest(http.MethodGet, "/x", nil)
			req.Header.Set(trace.Header, id)
			func() {
				defer func() {
					if got := recover(); got != http.ErrAbortHandler {
						t.Errorf("the handler panicked with %v, want http.ErrAbortHandler", got)
					}
				}()
				handler.ServeHTTP(httptest.NewRecorder(), req)
			}()

			var faults, requests int
			for _, raw := range bytes.Split(bytes.TrimSpace(out.Bytes()), []byte("\n")) {
				var line map[string]any
				if err := json.Unmarshal(raw, &line); err != nil {
					t.Fatalf("reading log line %q: %v", raw, err)
				}
				if line[trace.LogKey] != id {
					t.Errorf("line without the trace id: %s", raw)
				}
				switch line["msg"] {
				case "handler panicked":
					faults++
				case "request":
					requests++
					if line["status"] != float64(http.StatusInternalServerError) {
						t.Errorf("logged status %v, want 500", line["status"])
					}
				}
			}
			if requests != 1 {
				t.Errorf("got %d request lines, want 1", requests)
			}
			if got := faults == 1; got != tt.wantFault {
				t.Errorf("got %d fault lines, want fault logged: %t", faults, tt.wantFault)
			}
		})
	}
}

func TestVersion(t *testing.T) {
	const built = "0123456789abcdef0123456789abcdef01234567"
	// No session cookie is sent, and the database does not answer.
	rec := httptest.NewRecorder()
	newHandler(slog.New(slog.DiscardHandler), fakeDB{err: errors.New("down")}, built, http.NotFoundHandler()).
		ServeHTTP(rec, httptest.NewRequest(http.MethodGet, versionPath, nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("got status %d, want 200", rec.Code)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", got)
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", got)
	}
	if got, want := rec.Body.String(), `{"commit":"`+built+`"}`; got != want {
		t.Errorf("body = %s, want %s", got, want)
	}
}

func TestVersionAnswersOnlyGet(t *testing.T) {
	rec := httptest.NewRecorder()
	newHandler(slog.New(slog.DiscardHandler), fakeDB{}, "abc", http.NotFoundHandler()).
		ServeHTTP(rec, httptest.NewRequest(http.MethodPost, versionPath, nil))
	if rec.Code == http.StatusOK {
		t.Errorf("POST %s answered 200", versionPath)
	}
}

// A build that does not set the commit with the linker, as go test and
// go run build it, reports "development".
func TestVersionWithoutACommit(t *testing.T) {
	rec := httptest.NewRecorder()
	newHandler(slog.New(slog.DiscardHandler), fakeDB{}, commit, http.NotFoundHandler()).
		ServeHTTP(rec, httptest.NewRequest(http.MethodGet, versionPath, nil))
	if got, want := rec.Body.String(), `{"commit":"development"}`; got != want {
		t.Errorf("body = %s, want %s", got, want)
	}
}

func TestRequestLineNamesTheBuild(t *testing.T) {
	tests := []struct {
		name   string
		header []string
		want   any
	}{
		{"an id", []string{"0123456789ab"}, "0123456789ab"},
		{"all letters", []string{"abcdefabcdef"}, "abcdefabcdef"},
		{"no header", nil, nil},
		{"an empty header", []string{""}, nil},
		{"eleven characters", []string{"0123456789a"}, nil},
		{"thirteen characters", []string{"0123456789abc"}, nil},
		{"an upper-case letter", []string{"0123456789aB"}, nil},
		{"a letter past f", []string{"0123456789ag"}, nil},
		{"a space", []string{"012345 789ab"}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			log := slog.New(slog.NewJSONHandler(&out, nil))
			handler := logRequests(log, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusNoContent)
			}))
			req := httptest.NewRequest(http.MethodPost, "/api/nommie.v1.UserService/GetMe", nil)
			req.Header.Set(api.CompatibilityHeader, "3")
			for _, v := range tt.header {
				req.Header.Add(api.BuildHeader, v)
			}
			handler.ServeHTTP(httptest.NewRecorder(), req)

			var line map[string]any
			if err := json.Unmarshal(bytes.TrimSpace(out.Bytes()), &line); err != nil {
				t.Fatalf("reading log line %q: %v", out.Bytes(), err)
			}
			if line["msg"] != "request" {
				t.Fatalf("logged %q, want the request line", line["msg"])
			}
			if got := line["compatibility"]; got != float64(3) {
				t.Errorf("compatibility = %#v, want 3 beside the build", got)
			}
			got, present := line["build"]
			if tt.want == nil {
				if present {
					t.Errorf("the line carries build %v, want none", got)
				}
				return
			}
			if got != tt.want {
				t.Errorf("build = %#v, want %v", got, tt.want)
			}
		})
	}
}

func TestRequestLineNamesTheCompatibilityNumber(t *testing.T) {
	tests := []struct {
		name   string
		header []string
		want   any
	}{
		{"a number", []string{"12"}, float64(12)},
		{"leading zeros", []string{"007"}, float64(7)},
		{"zero", []string{"0"}, float64(0)},
		{"nine digits", []string{"999999999"}, float64(999999999)},
		{"no header", nil, nil},
		{"an empty header", []string{""}, nil},
		{"negative", []string{"-1"}, nil},
		{"a fraction", []string{"1.0"}, nil},
		{"a sign", []string{"+1"}, nil},
		{"a letter", []string{"1a"}, nil},
		{"two numbers", []string{"1 2"}, nil},
		{"a word", []string{"one"}, nil},
		{"ten digits", []string{"1234567890"}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			log := slog.New(slog.NewJSONHandler(&out, nil))
			handler := logRequests(log, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusNoContent)
			}))
			req := httptest.NewRequest(http.MethodPost, "/api/nommie.v1.UserService/GetMe", nil)
			for _, v := range tt.header {
				req.Header.Add(api.CompatibilityHeader, v)
			}
			handler.ServeHTTP(httptest.NewRecorder(), req)

			var line map[string]any
			if err := json.Unmarshal(bytes.TrimSpace(out.Bytes()), &line); err != nil {
				t.Fatalf("reading log line %q: %v", out.Bytes(), err)
			}
			if line["msg"] != "request" {
				t.Fatalf("logged %q, want the request line", line["msg"])
			}
			got, present := line["compatibility"]
			if tt.want == nil {
				if present {
					t.Errorf("the line carries compatibility %v, want none", got)
				}
				return
			}
			if got != tt.want {
				t.Errorf("compatibility = %#v, want the number %v", got, tt.want)
			}
		})
	}
}
