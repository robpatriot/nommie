package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

const (
	defaultID       = "nommie-dev"
	defaultSecret   = "nommie-dev-secret"
	defaultRedirect = "http://localhost:8080/api/auth/callback/google"
)

// accepted reports whether the server's authorization endpoint accepts a
// client with this id and return address. An accepted request with nothing
// scripted shows the sign-in form; a refused one is answered 400.
func accepted(t *testing.T, srv *http.Server, id, redirect string) bool {
	t.Helper()
	q := url.Values{
		"client_id":             {id},
		"redirect_uri":          {redirect},
		"response_type":         {"code"},
		"scope":                 {"openid"},
		"state":                 {"s"},
		"code_challenge":        {"c"},
		"code_challenge_method": {"S256"},
	}
	rec := httptest.NewRecorder()
	srv.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/authorize?"+q.Encode(), nil))
	switch rec.Code {
	case http.StatusOK:
		return true
	case http.StatusBadRequest:
		return false
	}
	t.Fatalf("client %s: unexpected status %d", id, rec.Code)
	return false
}

// authenticated reports whether the token endpoint takes this id and secret.
// The code sent is one it never issued, so a client it takes is answered 400
// and one it does not is answered 401.
func authenticated(t *testing.T, srv *http.Server, id, secret string) bool {
	t.Helper()
	form := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {"never-issued"},
		"client_id":     {id},
		"client_secret": {secret},
	}
	req := httptest.NewRequest(http.MethodPost, "/token", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	srv.Handler.ServeHTTP(rec, req)
	switch rec.Code {
	case http.StatusBadRequest:
		return true
	case http.StatusUnauthorized:
		return false
	}
	t.Fatalf("client %s: unexpected status %d", id, rec.Code)
	return false
}

func TestTheDefaultClientIsServedAlone(t *testing.T) {
	srv, _, err := newServer(nil, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if !accepted(t, srv, defaultID, defaultRedirect) {
		t.Error("the default client is refused")
	}
	if !authenticated(t, srv, defaultID, defaultSecret) {
		t.Error("the default secret is refused")
	}
	if accepted(t, srv, "unknown", defaultRedirect) {
		t.Error("an unknown client is accepted")
	}
}

func TestClientFlagsReplaceTheDefaultClient(t *testing.T) {
	const redirect = "https://main.test/cb"
	srv, _, err := newServer([]string{"-client-id", "main", "-client-secret", "ms", "-redirect-url", redirect}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if !accepted(t, srv, "main", redirect) {
		t.Error("the client of the flags is refused")
	}
	if accepted(t, srv, defaultID, redirect) {
		t.Error("the default id is still accepted")
	}
	if accepted(t, srv, "main", defaultRedirect) {
		t.Error("the default return address is still accepted")
	}
	if !authenticated(t, srv, "main", "ms") {
		t.Error("the secret of the flags is refused")
	}
	if authenticated(t, srv, "main", defaultSecret) {
		t.Error("the default secret is still accepted")
	}
}
