package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const nonLoopbackMessage = "-addr must be on localhost: the fake identity provider signs in anyone"

func TestNonLoopbackRefused(t *testing.T) {
	for _, addr := range []string{":8091", "0.0.0.0:8091", "192.168.1.5:8091", "[::]:8091", "example.com:8091"} {
		srv, _, err := newServer([]string{"-addr", addr}, io.Discard)
		if err == nil {
			t.Errorf("%s: accepted, server %v", addr, srv)
			continue
		}
		if err.Error() != nonLoopbackMessage {
			t.Errorf("%s: error %q, want %q", addr, err, nonLoopbackMessage)
		}
	}
}

func discovery(t *testing.T, args ...string) (*http.Server, string, map[string]any) {
	t.Helper()
	srv, issuer, err := newServer(args, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	srv.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/.well-known/openid-configuration", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("discovery status %d", rec.Code)
	}
	var doc map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if doc["issuer"] != issuer {
		t.Errorf("returned issuer %q differs from discovery issuer %v", issuer, doc["issuer"])
	}
	return srv, issuer, doc
}

func checkBase(t *testing.T, doc map[string]any, issuer string) {
	t.Helper()
	if doc["issuer"] != issuer {
		t.Errorf("issuer = %v, want %q", doc["issuer"], issuer)
	}
	for _, k := range []string{"authorization_endpoint", "token_endpoint", "jwks_uri"} {
		s, _ := doc[k].(string)
		if !strings.HasPrefix(s, issuer+"/") {
			t.Errorf("%s = %q, want prefix %q", k, s, issuer+"/")
		}
	}
	for k, v := range doc {
		if s, ok := v.(string); ok && strings.HasPrefix(s, "http") && !strings.HasPrefix(s, issuer) {
			t.Errorf("%s = %q does not start with %q", k, s, issuer)
		}
	}
}

func TestBeyondLoopbackWithIssuer(t *testing.T) {
	const issuer = "http://fakeidp.localhost:8091"
	srv, got, doc := discovery(t, "-beyond-loopback", "-addr", ":8091", "-issuer", issuer)
	if srv.Addr != ":8091" {
		t.Errorf("Addr = %q, want :8091", srv.Addr)
	}
	if got != issuer {
		t.Errorf("returned issuer = %q, want %q", got, issuer)
	}
	checkBase(t, doc, issuer)
}
