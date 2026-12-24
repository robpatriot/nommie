package deployscripts_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"pgregory.net/rapid"
)

// lister runs deploy/scripts/list-tags as installed in a temporary folder.
type lister struct{ script, home string }

func newLister(tb testing.TB) *lister {
	tb.Helper()
	return &lister{script: installScript(tb, tb.TempDir(), "list-tags"), home: tb.TempDir()}
}

func (l *lister) list(image string, extraEnv ...string) result {
	return run(l.home, baseEnv(l.home, extraEnv...), "", l.script, image)
}

func sortedLines(s string) []string {
	out := strings.Fields(s)
	slices.Sort(out)
	return out
}

// wantWord checks the whole failure: no tags on standard output, exit 1, and
// one word first on standard error.
func wantListFailure(t *testing.T, res result, word string) {
	t.Helper()
	if res.stdout != "" {
		t.Errorf("stdout %q; want nothing", res.stdout)
	}
	if res.code != 1 {
		t.Errorf("exit %d, stderr %q; want 1", res.code, res.stderr)
	}
	first, _, _ := strings.Cut(res.stderr, "\n")
	if strings.TrimSpace(first) != word {
		t.Errorf("first line of stderr %q; want %q (stderr %q)", first, word, res.stderr)
	}
}

const backendTags = "owner/nommie-backend"

// Criterion 5: every page is read; five tags, two to a page, all five.
func TestListTagsReadsEveryPage(t *testing.T) {
	t.Parallel()
	l := newLister(t)
	reg := newFakeRegistry(t)
	tags := []string{"v2027.3.1", "v2027.3.2-rc.1", "latest", "0123456789abcdef", "v2027.4.1"}
	reg.setTags(backendTags, tags...)
	res := l.list(hostOf(reg.srv)+"/"+backendTags, "LIST_TAGS_PAGE=2")
	if res.code != 0 {
		t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
	}
	if got, want := sortedLines(res.stdout), sortedLines(strings.Join(tags, "\n")); !slices.Equal(got, want) {
		t.Errorf("printed %v; want %v", got, want)
	}
	if got := strings.Count(res.stdout, "\n"); got != 5 {
		t.Errorf("%d lines; want one a tag, 5", got)
	}
}

// Criterion 5 with no page size set: a list longer than one page.
func TestListTagsWithTheDefaultPage(t *testing.T) {
	t.Parallel()
	l := newLister(t)
	reg := newFakeRegistry(t)
	var tags []string
	for i := range 250 {
		tags = append(tags, fmt.Sprintf("t%d", i))
	}
	reg.setTags(backendTags, tags...)
	res := l.list(hostOf(reg.srv) + "/" + backendTags)
	if res.code != 0 {
		t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
	}
	if got, want := sortedLines(res.stdout), sortedLines(strings.Join(tags, "\n")); !slices.Equal(got, want) {
		t.Errorf("printed %d tags; want the %d listed", len(got), len(want))
	}
}

// Criterion 5 as a property: any list, any page size.
func TestListTagsPrintsExactlyWhatIsListed(t *testing.T) {
	t.Parallel()
	l := newLister(t)
	tagGen := rapid.StringMatching(`[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,30}`)
	rapid.Check(t, func(rt *rapid.T) {
		tags := rapid.SliceOfNDistinct(tagGen, 1, 12, func(s string) string { return s }).Draw(rt, "tags")
		page := rapid.IntRange(1, 7).Draw(rt, "page size")
		reg := newFakeRegistry(t)
		reg.setTags(backendTags, tags...)
		res := l.list(hostOf(reg.srv)+"/"+backendTags, fmt.Sprintf("LIST_TAGS_PAGE=%d", page))
		if res.code != 0 {
			rt.Fatalf("page %d, tags %q: exit %d, stderr %q", page, tags, res.code, res.stderr)
		}
		if got, want := sortedLines(res.stdout), sortedLines(strings.Join(tags, "\n")); !slices.Equal(got, want) {
			rt.Fatalf("page %d: printed %q; want %q", page, got, want)
		}
	})
}

// tokenRegistry is a fake registry behind a front that asks for a Bearer token
// and a token address that gives one.
type tokenRegistry struct {
	reg        *fakeRegistry
	front, tok *httptest.Server

	mu          sync.Mutex
	tokenStatus int
	tokenReqs   []tokenReq
}

func newTokenRegistry(t *testing.T) *tokenRegistry {
	t.Helper()
	s := &tokenRegistry{reg: newFakeRegistry(t), tokenStatus: 200}
	inner := s.reg.srv.Config.Handler
	s.tok = serveHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pw, has := r.BasicAuth()
		s.mu.Lock()
		s.tokenReqs = append(s.tokenReqs, tokenReq{r.URL.Query(), user, pw, has, r.Header.Get("Authorization")})
		status := s.tokenStatus
		s.mu.Unlock()
		if status != 200 {
			w.WriteHeader(status)
			return
		}
		_, _ = w.Write([]byte(`{"token":"` + goodToken + `","expires_in":300}`))
	}))
	s.front = serveHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+goodToken {
			w.Header().Set("Www-Authenticate",
				`Bearer realm="`+s.tok.URL+`/token",service="registry.test",scope="repository:`+backendTags+`:pull"`)
			w.WriteHeader(401)
			return
		}
		inner.ServeHTTP(w, r)
	}))
	return s
}

func (s *tokenRegistry) image() string { return hostOf(s.front) + "/" + backendTags }

func (s *tokenRegistry) tokens() []tokenReq {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]tokenReq(nil), s.tokenReqs...)
}

func (s *tokenRegistry) setTokenStatus(status int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tokenStatus = status
}

// Criterion 6: a token is asked for, anonymously or with credentials, and the
// whole list is then printed, every page with the token.
func TestListTagsAsksForAToken(t *testing.T) {
	t.Parallel()
	l := newLister(t)
	tags := []string{"a1", "b2", "c3", "d4", "e5"}
	t.Run("anonymously", func(t *testing.T) {
		s := newTokenRegistry(t)
		s.reg.setTags(backendTags, tags...)
		res := l.list(s.image(), "LIST_TAGS_PAGE=2")
		if res.code != 0 {
			t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
		}
		if got := sortedLines(res.stdout); !slices.Equal(got, tags) {
			t.Errorf("printed %v; want %v", got, tags)
		}
		reqs := s.tokens()
		if len(reqs) == 0 {
			t.Fatal("no token was asked for")
		}
		for _, q := range reqs {
			if q.hasAuth || q.auth != "" {
				t.Errorf("anonymous token request carries authorization %q", q.auth)
			}
			if q.query.Get("service") != "registry.test" || q.query.Get("scope") != "repository:"+backendTags+":pull" {
				t.Errorf("token request query %v; want the service and scope of the challenge", q.query)
			}
		}
	})
	t.Run("with credentials", func(t *testing.T) {
		for _, pw := range []string{"secret", `p"a\ss $x #y`} {
			s := newTokenRegistry(t)
			s.reg.setTags(backendTags, tags...)
			res := l.list(s.image(), "LIST_TAGS_PAGE=2", "REGISTRY_USER=someone", "REGISTRY_PASSWORD="+pw)
			if res.code != 0 {
				t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
			}
			if got := sortedLines(res.stdout); !slices.Equal(got, tags) {
				t.Errorf("printed %v; want %v", got, tags)
			}
			reqs := s.tokens()
			if len(reqs) == 0 {
				t.Fatal("no token was asked for")
			}
			if q := reqs[0]; !q.hasAuth || q.user != "someone" || q.password != pw {
				t.Errorf("token request basic authentication %q, %q (present %v); want someone and %q", q.user, q.password, q.hasAuth, pw)
			}
		}
	})
}

// Criterion 7: the words, by the rule of deploy/scripts/ask-registry.
func TestListTagsFailures(t *testing.T) {
	t.Parallel()
	l := newLister(t)
	tags := []string{"a1", "b2", "c3", "d4", "e5"}
	statuses := map[int]string{
		401: "denied", 403: "denied",
		400: "unknown", 404: "unknown", 429: "unknown", 500: "unknown", 502: "unknown", 503: "unknown",
	}
	t.Run("a request fails with no token asked for", func(t *testing.T) {
		for status, word := range statuses {
			for _, page := range []int{1, 2, 3} {
				t.Run(fmt.Sprintf("status %d on page %d", status, page), func(t *testing.T) {
					reg := newFakeRegistry(t)
					reg.setTags(backendTags, tags...)
					reg.failPage(page, status)
					wantListFailure(t, l.list(hostOf(reg.srv)+"/"+backendTags, "LIST_TAGS_PAGE=2"), word)
				})
			}
		}
	})
	t.Run("the registry knows no such image", func(t *testing.T) {
		reg := newFakeRegistry(t)
		wantListFailure(t, l.list(hostOf(reg.srv)+"/"+backendTags), "unknown")
	})
	t.Run("no connection", func(t *testing.T) {
		wantListFailure(t, l.list(closedAddress(t)+"/"+backendTags), "unknown")
	})
	t.Run("an answer that is not a list of tags", func(t *testing.T) {
		for name, body := range map[string]string{
			"no tags": `{"name":"x"}`, "not json": "not json", "empty": "", "html": "<html>hello</html>",
			"tags is not a list": `{"tags":"x"}`,
		} {
			t.Run(name, func(t *testing.T) {
				srv := serveHandler(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					_, _ = w.Write([]byte(body))
				}))
				wantListFailure(t, l.list(hostOf(srv)+"/"+backendTags), "unknown")
			})
		}
		t.Run("on a later page", func(t *testing.T) {
			srv := serveHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Query().Get("last") != "" {
					_, _ = w.Write([]byte("not json"))
					return
				}
				w.Header().Set("Link", `</v2/`+backendTags+`/tags/list?n=2&last=b2>; rel="next"`)
				_, _ = w.Write([]byte(`{"name":"x","tags":["a1","b2"]}`))
			}))
			wantListFailure(t, l.list(hostOf(srv)+"/"+backendTags, "LIST_TAGS_PAGE=2"), "unknown")
		})
	})
	t.Run("the address that gives tokens", func(t *testing.T) {
		for status, word := range map[int]string{
			401: "denied", 403: "denied", 404: "unknown", 429: "unknown", 500: "unknown", 503: "unknown",
		} {
			t.Run(fmt.Sprint(status), func(t *testing.T) {
				s := newTokenRegistry(t)
				s.reg.setTags(backendTags, tags...)
				s.setTokenStatus(status)
				wantListFailure(t, l.list(s.image()), word)
			})
		}
		t.Run("cannot be reached", func(t *testing.T) {
			s := newTokenRegistry(t)
			s.reg.setTags(backendTags, tags...)
			s.tok.Close()
			wantListFailure(t, l.list(s.image()), "unknown")
		})
	})
	t.Run("the registry after the token", func(t *testing.T) {
		for status, word := range statuses {
			for _, page := range []int{1, 2} {
				t.Run(fmt.Sprintf("status %d on page %d", status, page), func(t *testing.T) {
					s := newTokenRegistry(t)
					s.reg.setTags(backendTags, tags...)
					s.reg.failPage(page, status)
					wantListFailure(t, l.list(s.image(), "LIST_TAGS_PAGE=2"), word)
				})
			}
		}
	})
}

// A registry asked over https cannot have the token, or the credentials, sent
// to an address that is not https.
func TestListTagsRefusesARealmThatIsNotHTTPS(t *testing.T) {
	t.Parallel()
	l := newLister(t)
	for _, r := range refusedRealms {
		for _, c := range credentialSettings {
			t.Run(r.name+" "+c.name, func(t *testing.T) {
				secure := newTrustedTLS(t, "127.0.0.2")
				tok := &tokenAddress{}
				tokSrv := serveHandler(t, tok)
				fake := newFakeRegistry(t)
				fake.setTags(backendTags, "a1", "b2")
				var asked atomic.Int32
				reg := secure.serve(t, bearerFront(r.realm(hostOf(tokSrv)), &asked, fake.srv.Config.Handler))

				res := l.list(hostOf(reg)+"/"+backendTags, append(secure.env, c.env...)...)

				if asked.Load() == 0 {
					t.Fatalf("the registry was not asked; stderr %q", res.stderr)
				}
				if reqs := tok.requests(); len(reqs) != 0 {
					t.Errorf("the token address received %+v; want no request", reqs)
				}
				wantListFailure(t, res, "unknown")
			})
		}
	}
}

// An https realm is asked and its token used for every page, for a registry
// asked over https and for one at 127.0.0.1, asked over http.
func TestListTagsUsesAnHTTPSRealm(t *testing.T) {
	t.Parallel()
	l := newLister(t)
	tags := []string{"a1", "b2", "c3", "d4", "e5"}
	for _, overHTTPS := range []bool{true, false} {
		for _, c := range credentialSettings {
			t.Run(fmt.Sprintf("registry over https %v %s", overHTTPS, c.name), func(t *testing.T) {
				ip := "127.0.0.1"
				if overHTTPS {
					ip = "127.0.0.2"
				}
				secure := newTrustedTLS(t, ip)
				tok := &tokenAddress{}
				tokSrv := secure.serve(t, tok)
				fake := newFakeRegistry(t)
				fake.setTags(backendTags, tags...)
				var asked atomic.Int32
				front := bearerFront(tokSrv.URL+"/token", &asked, fake.srv.Config.Handler)
				var reg *httptest.Server
				if overHTTPS {
					reg = secure.serve(t, front)
				} else {
					reg = serveHandler(t, front)
				}

				env := append([]string{"LIST_TAGS_PAGE=2"}, secure.env...)
				res := l.list(hostOf(reg)+"/"+backendTags, append(env, c.env...)...)

				if res.code != 0 {
					t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
				}
				if got := sortedLines(res.stdout); !slices.Equal(got, tags) {
					t.Errorf("printed %v; want %v", got, tags)
				}
				reqs := tok.requests()
				if len(reqs) == 0 {
					t.Fatal("no token was asked for")
				}
				if q := reqs[0]; c.env == nil && q.auth != "" {
					t.Errorf("anonymous token request carries authorization %q", q.auth)
				} else if c.env != nil && (q.user != "someone" || q.password != "secret") {
					t.Errorf("token request basic authentication %q, %q; want the credentials", q.user, q.password)
				}
			})
		}
	}
}

func TestListTagsUsage(t *testing.T) {
	t.Parallel()
	l := newLister(t)
	for _, args := range [][]string{nil, {"a", "b"}} {
		res := run(l.home, baseEnv(l.home), "", l.script, args...)
		if res.code != 2 || res.stdout != "" {
			t.Errorf("args %q: exit %d, stdout %q; want 2 and nothing", args, res.code, res.stdout)
		}
	}
}
