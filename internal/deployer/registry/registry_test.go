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

const digest = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

// manifest answers a question about an image with a status, and a 200 with a
// digest.
func manifest(status int, digest string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		if status == http.StatusOK {
			w.Header().Set("Docker-Content-Digest", digest)
		}
		w.WriteHeader(status)
	}
}

// ask gives the answer in its printed form, about the tag "tag".
func ask(t testing.TB, address string, c registry.Credentials) string {
	t.Helper()
	image, tag, ok := registry.ParseReference(address + "/" + repository + ":tag")
	if !ok {
		t.Fatalf("ParseReference refused %q", address)
	}
	return registry.Ask(context.Background(), image, tag, c).String()
}

func TestAskByStatus(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name      string
		status    int
		challenge string
		state     registry.State
		digest    string
		printed   string
	}{
		{"200", 200, "", registry.Present, digest, "present " + digest},
		{"404", 404, "", registry.Absent, "", "absent"},
		{"401 with no challenge", 401, "", registry.Denied, "", "denied"},
		{"401 with a Basic challenge", 401, `Basic realm="x"`, registry.Denied, "", "denied"},
		{"401 with a challenge naming no realm", 401, `Bearer service="x"`, registry.Denied, "", "denied"},
		{"403", 403, "", registry.Denied, "", "denied"},
		{"400", 400, "", registry.Unknown, "", "unknown"},
		{"429", 429, "", registry.Unknown, "", "unknown"},
		{"500", 500, "", registry.Unknown, "", "unknown"},
		{"502", 502, "", registry.Unknown, "", "unknown"},
		{"503", 503, "", registry.Unknown, "", "unknown"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			srv := serve(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/v2/"+repository+"/manifests/tag" {
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				if c.challenge != "" {
					w.Header().Set("WWW-Authenticate", c.challenge)
				}
				manifest(c.status, digest)(w, r)
			})
			image, tag, ok := registry.ParseReference(host(srv) + "/" + repository + ":tag")
			if !ok {
				t.Fatal("ParseReference refused the reference")
			}
			got := registry.Ask(context.Background(), image, tag, registry.Credentials{})
			if got != (registry.Held{State: c.state, Digest: c.digest}) || got.String() != c.printed {
				t.Errorf("%+v, printed %q; want %s %q, printed %q", got, got, c.state, c.digest, c.printed)
			}
		})
	}
	t.Run("no connection", func(t *testing.T) {
		t.Parallel()
		srv := httptest.NewServer(http.NotFoundHandler())
		address := host(srv)
		srv.Close()
		if got := ask(t, address, registry.Credentials{}); got != "unknown" {
			t.Errorf("%q; want unknown", got)
		}
	})
}

// Only 401, 403 and 404 say anything but unknown, beside a 200, which gives the
// digest the registry sent.
func TestAskAnyStatus(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(rt *rapid.T) {
		status := rapid.IntRange(201, 599).Filter(func(s int) bool {
			return s != 401 && s != 403 && s != 404
		}).Draw(rt, "status")
		other := httptest.NewServer(manifest(status, ""))
		defer other.Close()
		if got := ask(t, host(other), registry.Credentials{}); got != "unknown" {
			rt.Fatalf("status %d: %q; want unknown", status, got)
		}

		sent := rapid.StringMatching(`sha256:[0-9a-f]{64}`).Draw(rt, "digest")
		ok := httptest.NewServer(manifest(200, sent))
		defer ok.Close()
		if got := ask(t, host(ok), registry.Credentials{}); got != "present "+sent {
			rt.Fatalf("%q; want present %s", got, sent)
		}
	})
}

func TestParseReference(t *testing.T) {
	t.Parallel()
	for reference, tag := range map[string]string{
		"registry.example/owner/nommie-backend:v2027.3.1-rc.2": "v2027.3.1-rc.2",
		"localhost:5000/owner/nommie-backend:latest":           "latest",
		"127.0.0.1:5000/nommie-backend:_a":                     "_a",
	} {
		if _, got, ok := registry.ParseReference(reference); !ok || got != tag {
			t.Errorf("%q: tag %q, %v; want %q", reference, got, ok, tag)
		}
	}
	for _, reference := range []string{
		"", "nommie-backend", "nommie-backend:tag", "registry.example/owner/nommie-backend",
		"localhost:5000/owner/nommie-backend", "registry.example/owner/nommie-backend:",
		"registry.example/:tag", "/owner/nommie-backend:tag", "registry.example/owner/nommie-backend:a b",
		"registry.example/owner/nommie-backend:.a", "registry.example/owner/nommie-backend@sha256:0a", "registry.example/owner/nommie-backend:a:b",
	} {
		if _, tag, ok := registry.ParseReference(reference); ok {
			t.Errorf("%q was read, with tag %q; want it refused", reference, tag)
		}
	}
}

func TestAskWithAToken(t *testing.T) {
	t.Parallel()
	const challenge = `,service="registry.test",scope="repository:other:pull"`
	for _, c := range []struct {
		name, on    string
		credentials registry.Credentials
	}{
		{"anonymously", "127.0.0.1", registry.Credentials{}},
		{"with credentials", "127.0.0.1", creds},
		{"a password of quotes and semicolons", "127.0.0.1", registry.Credentials{User: "someone", Password: "it's=a;test"}},
		{"a user alone", "127.0.0.1", registry.Credentials{User: "someone"}},
		{"a password alone", "127.0.0.1", registry.Credentials{Password: "x"}},
		{"a registry on localhost", "localhost", creds},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			a := giving()
			realm := serve(t, a.ServeHTTP)
			var mu sync.Mutex
			var sent []string
			front := guarded(func() string { return realm.URL + "/token" }, challenge, manifest(200, digest))
			srv := serve(t, func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				sent = append(sent, r.Header.Get("Authorization"))
				mu.Unlock()
				front(w, r)
			})
			got := ask(t, strings.Replace(host(srv), "127.0.0.1", c.on, 1), c.credentials)
			if got != "present "+digest {
				t.Fatalf("%q; want present %s", got, digest)
			}
			wantAsked(t, a, c.credentials, "registry.test", "repository:other:pull")
			mu.Lock()
			defer mu.Unlock()
			if !slices.Equal(sent, []string{"", "Bearer " + goodToken}) {
				t.Errorf("the registry was sent %q; want nothing, then the token", sent)
			}
		})
	}
}

func TestAskByTheTokensOutcome(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name          string
		token, final  int
		body          string
		want          string
		unreachable   bool
		anotherIssued bool
	}{
		{name: "token 401", token: 401, final: 200, want: "denied"},
		{name: "token 403", token: 403, final: 200, want: "denied"},
		{name: "token 404", token: 404, final: 200, want: "unknown"},
		{name: "token 429", token: 429, final: 200, want: "unknown"},
		{name: "token 500", token: 500, final: 200, want: "unknown"},
		{name: "token 503", token: 503, final: 200, want: "unknown"},
		{name: "no token in the answer", token: 200, final: 200, body: `{}`, want: "unknown"},
		{name: "the token address cannot be reached", token: 200, final: 200, unreachable: true, want: "unknown"},
		{name: "the registry refuses the token", token: 200, final: 200, anotherIssued: true, want: "denied"},
		{name: "then 200", token: 200, final: 200, want: "present " + digest},
		{name: "then 401", token: 200, final: 401, want: "denied"},
		{name: "then 403", token: 200, final: 403, want: "denied"},
		{name: "then 404", token: 200, final: 404, want: "absent"},
		{name: "then 429", token: 200, final: 429, want: "unknown"},
		{name: "then 500", token: 200, final: 500, want: "unknown"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			a := giving()
			a.status = c.token
			if c.body != "" {
				a.body = c.body
			}
			if c.anotherIssued {
				a.body = `{"token":"another"}`
			}
			realm := serve(t, a.ServeHTTP)
			if c.unreachable {
				realm.Close()
			}
			srv := serve(t, guarded(func() string { return realm.URL }, "", manifest(c.final, digest)))
			if got := ask(t, host(srv), creds); got != c.want {
				t.Errorf("%q; want %q", got, c.want)
			}
		})
	}
}

func TestAskFollowsNoRedirect(t *testing.T) {
	t.Parallel()
	for _, redirected := range []string{"the registry", "the token address"} {
		t.Run(redirected, func(t *testing.T) {
			t.Parallel()
			other := newElsewhere(t)
			to := http.RedirectHandler(other.URL, http.StatusTemporaryRedirect)
			realm := serve(t, to.ServeHTTP)
			h := to.ServeHTTP
			if redirected == "the token address" {
				h = guarded(func() string { return realm.URL }, "", manifest(200, digest))
			}
			if got := ask(t, host(serve(t, h)), creds); got != "unknown" {
				t.Errorf("%q; want unknown", got)
			}
			other.wantUnasked(t)
		})
	}
}

// A registry that is not on this machine is asked over https alone. 127.0.0.2
// is this machine, and neither name that is asked over http.
func TestAskDoesNotUseHTTPForAnotherAddress(t *testing.T) {
	t.Parallel()
	listener, err := net.Listen("tcp", "127.0.0.2:0")
	if err != nil {
		t.Skipf("cannot listen on 127.0.0.2: %v", err)
	}
	var mu sync.Mutex
	handled := false
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		handled = true
		mu.Unlock()
		manifest(200, digest)(w, r)
	}))
	_ = srv.Listener.Close()
	srv.Listener = listener
	srv.Start()
	t.Cleanup(srv.Close)
	got := ask(t, host(srv), creds)
	mu.Lock()
	defer mu.Unlock()
	if handled || got != "unknown" {
		t.Errorf("%q, asked over http: %v; want unknown and no request", got, handled)
	}
}

// Ask sends the token's request, and the credentials, only where Tags would.
// Not parallel: see overTLS.
func TestWhereAskSendsCredentials(t *testing.T) {
	for name, realm := range map[string]func(other string) string{
		"http":             func(other string) string { return other + "/token" },
		"http in capitals": func(other string) string { return "HTTP" + strings.TrimPrefix(other, "http") + "/token" },
		"no scheme":        func(other string) string { return strings.TrimPrefix(other, "http://") + "/token" },
	} {
		t.Run("a registry over https, a realm of "+name, func(t *testing.T) {
			for _, c := range []registry.Credentials{{}, creds} {
				other := newElsewhere(t)
				overTLS(t, guarded(func() string { return realm(other.URL) }, "", manifest(200, digest)))
				if got := ask(t, "example.com", c); got != "unknown" {
					t.Errorf("%q; want unknown", got)
				}
				other.wantUnasked(t)
			}
		})
	}
	for _, on := range []string{"example.com", "127.0.0.1"} {
		t.Run("a realm over https, a registry at "+on, func(t *testing.T) {
			a := giving()
			front := guarded(func() string { return "https://example.com/token" }, "", manifest(200, digest))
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
			if got := ask(t, address, creds); got != "present "+digest {
				t.Fatalf("%q; want present %s", got, digest)
			}
			wantAsked(t, a, creds, "", "repository:"+repository+":pull")
		})
	}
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
