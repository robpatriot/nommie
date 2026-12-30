package registry_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/deployer/registry"
)

const (
	repository = "owner/nommie-backend"
	listPath   = "/v2/" + repository + "/tags/list"
	goodToken  = "a-token"
)

var creds = registry.Credentials{User: "someone", Password: `p"a\ss $x #y`}

func serve(t testing.TB, h http.HandlerFunc) *httptest.Server {
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv
}

func host(srv *httptest.Server) string { return strings.TrimPrefix(srv.URL, "http://") }

// lister serves tags a page at a time, as many as asked for, with the link to
// the next page written after prefix.
func lister(tags []string, prefix string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != listPath {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		n, err := strconv.Atoi(r.URL.Query().Get("n"))
		if err != nil || n < 1 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		from, _ := strconv.Atoi(r.URL.Query().Get("last"))
		to := min(from+n, len(tags))
		if to < len(tags) {
			w.Header().Set("Link", fmt.Sprintf(`<%s%s?n=%d&last=%d>; rel="next"`, prefix, listPath, n, to))
		}
		body, _ := json.Marshal(map[string]any{"name": repository, "tags": tags[from:to]})
		_, _ = w.Write(body)
	}
}

func list(t testing.TB, address string, page int, c registry.Credentials) ([]string, error) {
	image, ok := registry.ParseImage(address + "/" + repository)
	if !ok {
		t.Fatalf("ParseImage refused %q", address)
	}
	return registry.Tags(context.Background(), image, page, c)
}

// wantFailure checks that there is no part of a list, and which of the two
// words the error says.
func wantFailure(t testing.TB, tags []string, err error, denied bool) {
	t.Helper()
	word := "unknown"
	if denied {
		word = "denied"
	}
	var failed *registry.Error
	if len(tags) != 0 || !errors.As(err, &failed) || failed.Denied != denied || failed.Word() != word {
		t.Errorf("tags %q, error %v; want no list and %s", tags, err, word)
	}
}

func TestEveryPageIsRead(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(rt *rapid.T) {
		tags := rapid.SliceOfNDistinct(rapid.StringMatching(`[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,30}`), 0, 12, rapid.ID[string]).Draw(rt, "tags")
		page := rapid.IntRange(1, 7).Draw(rt, "page size")
		absolute := rapid.Bool().Draw(rt, "absolute links")
		var srv *httptest.Server
		srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			prefix := ""
			if absolute {
				prefix = srv.URL
			}
			lister(tags, prefix)(w, r)
		}))
		defer srv.Close()
		got, err := list(t, host(srv), page, registry.Credentials{})
		if err != nil || !slices.Equal(got, tags) {
			rt.Fatalf("page %d: %q, %v; want %q", page, got, err, tags)
		}
	})
}

// An image with no tags has an empty list, which is not a failure.
func TestNoTags(t *testing.T) {
	t.Parallel()
	for _, body := range []string{`{"name":"x","tags":null}`, `{"name":"x","tags":[]}`} {
		srv := serve(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, body) })
		if got, err := list(t, host(srv), 100, registry.Credentials{}); err != nil || len(got) != 0 {
			t.Errorf("%s: %q, %v; want an empty list", body, got, err)
		}
	}
}

// Whatever goes wrong, on the first page or a later one, there is no list.
func TestAFailingPageGivesNoList(t *testing.T) {
	t.Parallel()
	answers := map[string]struct {
		status int
		body   string
		denied bool
	}{
		"401": {401, "", true}, "403": {403, "", true},
		"404": {404, "", false}, "429": {429, "", false}, "500": {500, "", false},
		"not JSON": {200, "not json", false}, "empty": {200, "", false}, "no tags": {200, `{"name":"x"}`, false},
		"tags not a list": {200, `{"tags":"x"}`, false}, "a tag with a comma": {200, `{"tags":["a,b"]}`, false},
		"cut off": {200, `{"tags":["a"`, false},
	}
	for name, a := range answers {
		for _, failing := range []int{1, 2} {
			t.Run(fmt.Sprintf("%s on page %d", name, failing), func(t *testing.T) {
				t.Parallel()
				good := lister([]string{"a", "b", "c"}, "")
				srv := serve(t, func(w http.ResponseWriter, r *http.Request) {
					if (r.URL.Query().Get("last") == "") == (failing == 1) {
						w.WriteHeader(a.status)
						_, _ = io.WriteString(w, a.body)
						return
					}
					good(w, r)
				})
				got, err := list(t, host(srv), 2, registry.Credentials{})
				wantFailure(t, got, err, a.denied)
			})
		}
	}
	for _, failing := range []int{1, 2} {
		t.Run(fmt.Sprintf("no answer on page %d", failing), func(t *testing.T) {
			t.Parallel()
			good := lister([]string{"a", "b", "c"}, "")
			// Dropped every time, since the client retries a dropped request.
			srv := serve(t, func(w http.ResponseWriter, r *http.Request) {
				if (r.URL.Query().Get("last") == "") == (failing == 1) {
					panic(http.ErrAbortHandler)
				}
				good(w, r)
			})
			got, err := list(t, host(srv), 2, registry.Credentials{})
			wantFailure(t, got, err, false)
		})
	}
	t.Run("no connection", func(t *testing.T) {
		t.Parallel()
		srv := httptest.NewServer(http.NotFoundHandler())
		address := host(srv)
		srv.Close()
		got, err := list(t, address, 2, registry.Credentials{})
		wantFailure(t, got, err, false)
	})
}

// elsewhere is another server, which records what reaches it and would answer
// with a good list and a good token.
type elsewhere struct {
	*httptest.Server
	mu   sync.Mutex
	seen []string
}

func newElsewhere(t *testing.T) *elsewhere {
	e := &elsewhere{}
	e.Server = serve(t, func(w http.ResponseWriter, r *http.Request) {
		e.mu.Lock()
		e.seen = append(e.seen, r.Method+" "+r.URL.String()+" "+r.Header.Get("Authorization"))
		e.mu.Unlock()
		_, _ = io.WriteString(w, `{"tags":["z"],"token":"`+goodToken+`"}`)
	})
	return e
}

func (e *elsewhere) wantUnasked(t *testing.T) {
	t.Helper()
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.seen) != 0 {
		t.Errorf("the other address received %q; want nothing", e.seen)
	}
}

func TestANextPageAtAnotherAddressIsRefused(t *testing.T) {
	t.Parallel()
	for name, next := range map[string]func(own, other string) string{
		"another server":                  func(_, other string) string { return other },
		"an address that begins the same": func(own, _ string) string { return own + ".example.test" },
		"another scheme":                  func(own, _ string) string { return strings.Replace(own, "http:", "https:", 1) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			other := newElsewhere(t)
			var srv *httptest.Server
			srv = serve(t, func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Link", "<"+next(srv.URL, other.URL)+listPath+`?n=1&last=a>; rel="next"`)
				_, _ = io.WriteString(w, `{"tags":["a"]}`)
			})
			got, err := list(t, host(srv), 1, registry.Credentials{})
			wantFailure(t, got, err, false)
			other.wantUnasked(t)
		})
	}
}

func TestARedirectIsNotFollowed(t *testing.T) {
	t.Parallel()
	for _, redirected := range []string{"first page", "later page", "token address"} {
		for _, status := range []int{http.StatusFound, http.StatusTemporaryRedirect} {
			t.Run(fmt.Sprintf("%s %d", redirected, status), func(t *testing.T) {
				t.Parallel()
				other := newElsewhere(t)
				good := lister([]string{"a", "b"}, "")
				var srv *httptest.Server
				srv = serve(t, func(w http.ResponseWriter, r *http.Request) {
					later := r.URL.Query().Get("last") != ""
					switch {
					case r.URL.Path == "/token",
						redirected == "first page" && !later, redirected == "later page" && later:
						http.Redirect(w, r, other.URL+r.URL.String(), status)
					case redirected == "token address" && r.Header.Get("Authorization") != "Bearer "+goodToken:
						w.Header().Set("WWW-Authenticate", `Bearer realm="`+srv.URL+`/token"`)
						w.WriteHeader(http.StatusUnauthorized)
					default:
						good(w, r)
					}
				})
				got, err := list(t, host(srv), 1, creds)
				wantFailure(t, got, err, false)
				other.wantUnasked(t)
			})
		}
	}
}

// guarded asks for a token of realm before it serves next.
func guarded(realm func() string, parameters string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+goodToken {
			w.Header().Set("WWW-Authenticate", `Bearer realm="`+realm()+`"`+parameters)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		next(w, r)
	}
}

// tokens is an address that gives tokens, and records what it was asked.
type tokens struct {
	status int
	body   string
	mu     sync.Mutex
	asked  []*http.Request
}

func (a *tokens) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	a.asked = append(a.asked, r)
	a.mu.Unlock()
	w.WriteHeader(a.status)
	_, _ = io.WriteString(w, a.body)
}

func (a *tokens) requests() []*http.Request {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.asked)
}

func giving() *tokens {
	return &tokens{status: 200, body: `{"token":"` + goodToken + `","expires_in":300}`}
}

// wantAsked checks the token's request: the credentials when both are set,
// otherwise none.
func wantAsked(t *testing.T, a *tokens, c registry.Credentials, service, scope string) {
	t.Helper()
	asked := a.requests()
	if len(asked) == 0 {
		t.Fatal("no token was asked for")
	}
	for _, r := range asked {
		user, password, has := r.BasicAuth()
		if c.User != "" && c.Password != "" {
			if user != c.User || password != c.Password {
				t.Errorf("token asked as %q, %q; want the credentials", user, password)
			}
		} else if has || r.Header.Get("Authorization") != "" {
			t.Errorf("token asked with authorization %q; want none", r.Header.Get("Authorization"))
		}
		if q := r.URL.Query(); q.Get("service") != service || q.Get("scope") != scope {
			t.Errorf("token asked with %v; want service %q and scope %q", q, service, scope)
		}
	}
}

func TestAToken(t *testing.T) {
	t.Parallel()
	tags := []string{"a1", "b2", "c3", "d4", "e5"}
	const challenge = `,service="registry.test",scope="repository:other:pull"`
	for _, c := range []struct {
		name, on, parameters, service, scope, body string
		credentials                                registry.Credentials
	}{
		{"anonymously", "127.0.0.1", challenge, "registry.test", "repository:other:pull", "", registry.Credentials{}},
		{"with credentials", "127.0.0.1", challenge, "registry.test", "repository:other:pull", "", creds},
		{"a user alone", "127.0.0.1", challenge, "registry.test", "repository:other:pull", "", registry.Credentials{User: "someone"}},
		{"a password alone", "127.0.0.1", challenge, "registry.test", "repository:other:pull", "", registry.Credentials{Password: "x"}},
		{"no scope named, the token under access_token", "127.0.0.1", "", "", "repository:" + repository + ":pull",
			`{"access_token":"` + goodToken + `"}`, creds},
		{"a registry on localhost", "localhost", challenge, "registry.test", "repository:other:pull", "", creds},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			a := giving()
			if c.body != "" {
				a.body = c.body
			}
			realm := serve(t, a.ServeHTTP)
			srv := serve(t, guarded(func() string { return realm.URL + "/token" }, c.parameters, lister(tags, "")))
			address := strings.Replace(host(srv), "127.0.0.1", c.on, 1)
			got, err := list(t, address, 2, c.credentials)
			if err != nil || !slices.Equal(got, tags) {
				t.Fatalf("%q, %v; want %q", got, err, tags)
			}
			wantAsked(t, a, c.credentials, c.service, c.scope)
		})
	}
}

func TestNoToken(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name   string
		status int
		body   string
		denied bool
	}{
		{"401", 401, "", true}, {"403", 403, "", true},
		{"404", 404, "", false}, {"429", 429, "", false}, {"500", 500, "", false},
		{"no token in the answer", 200, `{}`, false},
		{"not JSON", 200, "not json", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			realm := serve(t, (&tokens{status: c.status, body: c.body}).ServeHTTP)
			srv := serve(t, guarded(func() string { return realm.URL }, "", lister([]string{"a"}, "")))
			got, err := list(t, host(srv), 1, creds)
			wantFailure(t, got, err, c.denied)
		})
	}
	t.Run("no address named", func(t *testing.T) {
		t.Parallel()
		srv := serve(t, guarded(func() string { return "" }, "", lister([]string{"a"}, "")))
		got, err := list(t, host(srv), 1, creds)
		wantFailure(t, got, err, true)
	})
	t.Run("the address cannot be reached", func(t *testing.T) {
		t.Parallel()
		realm := httptest.NewServer(giving())
		realm.Close()
		srv := serve(t, guarded(func() string { return realm.URL }, "", lister([]string{"a"}, "")))
		got, err := list(t, host(srv), 1, creds)
		wantFailure(t, got, err, false)
	})
	t.Run("the registry refuses the token", func(t *testing.T) {
		t.Parallel()
		realm := serve(t, (&tokens{status: 200, body: `{"token":"another"}`}).ServeHTTP)
		srv := serve(t, guarded(func() string { return realm.URL }, "", lister([]string{"a"}, "")))
		got, err := list(t, host(srv), 1, creds)
		wantFailure(t, got, err, true)
	})
}

// overTLS serves h over https as example.com, a registry that is not on this
// machine. The server's certificate is trusted only through the default
// transport, so a test that uses this must not run in parallel.
func overTLS(t *testing.T, h http.HandlerFunc) {
	t.Helper()
	srv := httptest.NewTLSServer(h)
	t.Cleanup(srv.Close)
	transport := srv.Client().Transport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		if address == "example.com:443" {
			address = srv.Listener.Addr().String()
		}
		return (&net.Dialer{}).DialContext(ctx, network, address)
	}
	before := http.DefaultTransport
	http.DefaultTransport = transport
	t.Cleanup(func() {
		transport.CloseIdleConnections()
		http.DefaultTransport = before
	})
}

// The registry names the address the credentials go to: it is asked over https,
// or over http for a registry that is itself on this machine.
func TestWhereCredentialsGo(t *testing.T) {
	tags := []string{"a1", "b2", "c3"}
	t.Run("a registry over https, a realm over http", func(t *testing.T) {
		for _, c := range []registry.Credentials{{}, creds} {
			other := newElsewhere(t)
			overTLS(t, guarded(func() string { return other.URL + "/token" }, "", lister(tags, "")))
			got, err := list(t, "example.com", 2, c)
			wantFailure(t, got, err, false)
			other.wantUnasked(t)
		}
	})
	for _, on := range []string{"example.com", "127.0.0.1"} {
		t.Run("a realm over https, a registry at "+on, func(t *testing.T) {
			a := giving()
			front := guarded(func() string { return "https://example.com/token" }, "", lister(tags, ""))
			overTLS(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/token" {
					a.ServeHTTP(w, r)
					return
				}
				front(w, r)
			})
			address := on
			if on == "127.0.0.1" {
				address = host(serve(t, front))
			}
			got, err := list(t, address, 2, creds)
			if err != nil || !slices.Equal(got, tags) {
				t.Fatalf("%q, %v; want %q", got, err, tags)
			}
			wantAsked(t, a, creds, "", "repository:"+repository+":pull")
		})
	}
}
