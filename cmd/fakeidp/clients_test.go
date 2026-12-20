package main

import (
	"errors"
	"flag"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

const (
	defaultID       = "nommie-dev"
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

func TestNoClientFlagServesTheOneClientAlone(t *testing.T) {
	srv, _, err := newServer(nil, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if !accepted(t, srv, defaultID, defaultRedirect) {
		t.Error("the default client is refused")
	}
	if accepted(t, srv, "grafana-local", "https://grafana.test/cb") {
		t.Error("an unknown client is accepted")
	}
}

func TestClientFlagsServeEachClientBesideTheFirst(t *testing.T) {
	srv, _, err := newServer([]string{
		"-client-id", "main", "-client-secret", "ms", "-redirect-url", "https://main.test/cb",
		"-client", "one,s1,https://one.test/cb",
		"-client", "two,s2,https://two.test/cb",
	}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range [][2]string{
		{"main", "https://main.test/cb"},
		{"one", "https://one.test/cb"},
		{"two", "https://two.test/cb"},
	} {
		if !accepted(t, srv, c[0], c[1]) {
			t.Errorf("client %s is refused", c[0])
		}
	}
	if accepted(t, srv, "one", "https://two.test/cb") {
		t.Error("client one accepted with client two's address")
	}
	if accepted(t, srv, defaultID, defaultRedirect) {
		t.Error("the default client is served although -client-id replaced it")
	}
}

func TestClientFlagWithTheDefaultFirstClient(t *testing.T) {
	srv, _, err := newServer([]string{"-client", "grafana-local,secret,https://grafana.test/login/generic_oauth"}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if !accepted(t, srv, defaultID, defaultRedirect) {
		t.Error("the -client-id client is refused")
	}
	if !accepted(t, srv, "grafana-local", "https://grafana.test/login/generic_oauth") {
		t.Error("the -client client is refused")
	}
}

func TestClientReturnAddressMayHoldCommas(t *testing.T) {
	const redirect = "https://one.test/cb?a=1,2"
	srv, _, err := newServer([]string{"-client", "one,s1," + redirect}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if !accepted(t, srv, "one", redirect) {
		t.Error("the return address was cut at a comma")
	}
}

func TestBadClientFlagIsRefused(t *testing.T) {
	for name, args := range map[string][]string{
		"one part":               {"-client", "one"},
		"two parts":              {"-client", "one,secret"},
		"empty id":               {"-client", ",secret,https://x.test/cb"},
		"empty secret":           {"-client", "one,,https://x.test/cb"},
		"empty return address":   {"-client", "one,secret,"},
		"empty value":            {"-client", ""},
		"id of another -client":  {"-client", "one,s,https://x.test/a", "-client", "one,t,https://x.test/b"},
		"id of the default":      {"-client", defaultID + ",s,https://x.test/a"},
		"id of -client-id":       {"-client-id", "main", "-client", "main,s,https://x.test/a"},
		"id of -client-id first": {"-client", "main,s,https://x.test/a", "-client-id", "main"},
	} {
		t.Run(name, func(t *testing.T) {
			srv, _, err := newServer(args, io.Discard)
			if err == nil {
				t.Fatalf("accepted, server %v", srv)
			}
			if errors.Is(err, flag.ErrHelp) {
				t.Errorf("err = %v, must not be flag.ErrHelp", err)
			}
			if srv != nil {
				t.Errorf("a server was returned with the error")
			}
		})
	}
}

func TestBadClientFlagIsRefusedLikeAnyBadFlag(t *testing.T) {
	_, _, bad := newServer([]string{"-no-such-flag"}, io.Discard)
	_, _, err := newServer([]string{"-client", "one,secret"}, io.Discard)
	if err == nil || bad == nil {
		t.Fatal("expected two errors")
	}
	// main exits 2 on errFlags; both must take that path.
	if errors.Is(bad, errFlags) != errors.Is(err, errFlags) {
		t.Errorf("-client error is errFlags: %v, unknown flag is: %v", errors.Is(err, errFlags), errors.Is(bad, errFlags))
	}
}
