package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

func finishNothing(context.Context) error { return nil }

func TestLiveness(t *testing.T) {
	tests := []struct {
		name   string
		method string
		path   string
		want   int
	}{
		{"get", http.MethodGet, "/healthz", http.StatusNoContent},
		{"wrong method", http.MethodPost, "/healthz", http.StatusMethodNotAllowed},
		{"unknown path", http.MethodGet, "/nope", http.StatusNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			newHandler(slog.New(slog.DiscardHandler), fakeDB{}, "development", http.NotFoundHandler()).ServeHTTP(rec, httptest.NewRequest(tt.method, tt.path, nil))
			if rec.Code != tt.want {
				t.Errorf("%s %s: got status %d, want %d", tt.method, tt.path, rec.Code, tt.want)
			}
		})
	}
}

func TestServeStopsCleanlyOnCancel(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listening: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	log := slog.New(slog.DiscardHandler)
	go func() {
		done <- serve(ctx, log, ln, newHandler(log, fakeDB{}, "development", http.NotFoundHandler()), func() {}, finishNothing)
	}()

	// Without keep-alive the connection is closed before shutdown begins.
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
	resp, err := client.Get("http://" + ln.Addr().String() + "/healthz")
	if err != nil {
		t.Fatalf("calling the running server: %v", err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Errorf("got status %d, want %d", resp.StatusCode, http.StatusNoContent)
	}

	cancel()
	if err := <-done; err != nil {
		t.Errorf("serve returned %v after cancel, want nil", err)
	}
	// Closed again, not dialled: another test's server may have its port.
	if err := ln.Close(); !errors.Is(err, net.ErrClosed) {
		t.Error("the listener still accepts connections after serve returned")
	}
}

func TestAPIPathsReachTheAPIHandler(t *testing.T) {
	api := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) })
	handler := newHandler(slog.New(slog.DiscardHandler), fakeDB{}, "development", api)
	for path, want := range map[string]int{
		"/api/auth/sign-in": http.StatusTeapot,
		"/api/":             http.StatusTeapot,
		"/healthz":          http.StatusNoContent,
		"/apiary":           http.StatusNotFound,
	} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != want {
			t.Errorf("GET %s: got status %d, want %d", path, rec.Code, want)
		}
	}
}

// A stream that is open when the server stops is ended first, so shutdown
// does not wait for it and its caller sees it end cleanly. The stream's
// first message reaches the caller while the stream is still open, which
// also shows that flushing passes through the request log's wrapper.
func TestServeEndsOpenStreamsBeforeShuttingDown(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listening: %v", err)
	}
	stopping := make(chan struct{})
	stream := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "first\n")
		_ = http.NewResponseController(w).Flush()
		<-stopping
		_, _ = io.WriteString(w, "last\n")
	})
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	log := slog.New(slog.DiscardHandler)
	go func() {
		done <- serve(ctx, log, ln, newHandler(log, fakeDB{}, "development", stream), func() { close(stopping) }, finishNothing)
	}()

	resp, err := http.Get("http://" + ln.Addr().String() + "/api/stream")
	if err != nil {
		t.Fatalf("opening the stream: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	first := make([]byte, len("first\n"))
	if _, err := io.ReadFull(resp.Body, first); err != nil {
		t.Fatalf("reading the stream's first message while it is open: %v", err)
	}

	cancel()
	// Checked first: if the stream were left open it would never end, and
	// reading it would wait for good.
	if err := <-done; err != nil {
		t.Fatalf("serve returned %v, want nil: shutdown must not wait out an open stream", err)
	}
	rest, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Errorf("the stream did not end cleanly: %v", err)
	}
	if string(rest) != "last\n" {
		t.Errorf("after the stop the stream sent %q, want its last message", rest)
	}
}

// Shutdown waits for the work left running, after the calls have ended, and
// reports it when that work does not finish in time.
func TestServeFinishesBackgroundWorkLast(t *testing.T) {
	for _, tt := range []struct {
		name    string
		finish  error
		wantErr bool
	}{
		{"finished", nil, false},
		{"not finished", context.DeadlineExceeded, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ln, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatalf("listening: %v", err)
			}
			var order []string
			ctx, cancel := context.WithCancel(t.Context())
			log := slog.New(slog.DiscardHandler)
			done := make(chan error, 1)
			go func() {
				done <- serve(ctx, log, ln, newHandler(log, fakeDB{}, "development", http.NotFoundHandler()),
					func() { order = append(order, "streams") },
					func(ctx context.Context) error {
						order = append(order, "finish")
						if ctx.Err() != nil {
							t.Error("finish was given a context that had already ended")
						}
						if err := ln.Close(); !errors.Is(err, net.ErrClosed) {
							t.Error("the server still accepted connections when finish was called")
						}
						return tt.finish
					})
			}()
			// A call answered shows the server is serving. Stopped before
			// that, it would close the listener only later.
			client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
			resp, err := client.Get("http://" + ln.Addr().String() + "/healthz")
			if err != nil {
				t.Fatalf("calling the running server: %v", err)
			}
			_ = resp.Body.Close()

			cancel()
			err = <-done
			if (err != nil) != tt.wantErr {
				t.Errorf("serve returned %v, want an error: %t", err, tt.wantErr)
			}
			if len(order) != 2 || order[0] != "streams" || order[1] != "finish" {
				t.Errorf("shutdown ran %v, want streams then finish", order)
			}
		})
	}
}
