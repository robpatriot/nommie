package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestTimeoutIsThreeSeconds(t *testing.T) {
	if timeout != 3*time.Second {
		t.Fatalf("timeout = %v, want 3s", timeout)
	}
}

func TestAddressDefault(t *testing.T) {
	if got := address(nil); got != "localhost:8080" {
		t.Errorf("address(nil) = %q, want localhost:8080", got)
	}
	if got := address([]string{}); got != "localhost:8080" {
		t.Errorf("address(empty) = %q, want localhost:8080", got)
	}
}

func TestAddressFromArgument(t *testing.T) {
	if got := address([]string{"backend:9000"}); got != "backend:9000" {
		t.Errorf("address = %q, want backend:9000", got)
	}
}

func serverAddr(s *httptest.Server) string {
	return strings.TrimPrefix(s.URL, "http://")
}

func TestRunStatuses(t *testing.T) {
	for _, tc := range []struct {
		status int
		want   int
	}{
		{200, 0}, {201, 0}, {204, 0}, {299, 0},
		{400, 1}, {404, 1}, {500, 1}, {503, 1},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet || r.URL.Path != "/readyz" {
				w.WriteHeader(http.StatusTeapot)
				return
			}
			w.WriteHeader(tc.status)
		}))
		var stderr bytes.Buffer
		got := run([]string{serverAddr(srv)}, &stderr, time.Second)
		srv.Close()
		if got != tc.want {
			t.Errorf("status %d: exit %d, want %d", tc.status, got, tc.want)
		}
		if tc.want == 1 && strings.TrimSpace(stderr.String()) == "" {
			t.Errorf("status %d: nothing written to stderr", tc.status)
		}
	}
}

func TestRunNothingListening(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	addr := serverAddr(srv)
	srv.Close()
	var stderr bytes.Buffer
	if got := run([]string{addr}, &stderr, time.Second); got != 1 {
		t.Fatalf("exit %d, want 1", got)
	}
	if strings.TrimSpace(stderr.String()) == "" {
		t.Error("nothing written to stderr")
	}
}

func TestRunNoAnswerInTime(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release)
	var stderr bytes.Buffer
	if got := run([]string{serverAddr(srv)}, &stderr, 50*time.Millisecond); got != 1 {
		t.Fatalf("exit %d, want 1", got)
	}
	if strings.TrimSpace(stderr.String()) == "" {
		t.Error("nothing written to stderr")
	}
}
