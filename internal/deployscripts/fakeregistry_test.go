package deployscripts_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

const repoName = "owner/nommie-backend"

// hostOf is the address of a test server without its scheme.
func hostOf(srv *httptest.Server) string {
	return strings.TrimPrefix(strings.TrimPrefix(srv.URL, "https://"), "http://")
}

func serveHandler(t *testing.T, h http.Handler) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv
}

// closedAddress is an address on which nothing listens.
func closedAddress(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.NotFoundHandler())
	addr := hostOf(srv)
	srv.Close()
	return addr
}

// fakeRegistry answers HEAD requests for manifests from a table of
// "<name>:<tag>" to a status. A tag not in the table is a 404, unless the
// stand-in for docker recorded tagging it (the file tagged). A 200 carries a
// digest made from the key.
//
// It also lists an image's tags (setTags), in pages of the size asked for
// with n, in the order set, with a Link header to the next page, as GHCR
// does.
type fakeRegistry struct {
	srv *httptest.Server

	mu       sync.Mutex
	status   map[string]int
	tagged   string
	requests int
	tags     map[string][]string
}

func newFakeRegistry(t *testing.T) *fakeRegistry {
	t.Helper()
	f := &fakeRegistry{status: map[string]int{}, tags: map[string][]string{}}
	f.srv = serveHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.requests++
		f.mu.Unlock()
		if name, ok := strings.CutSuffix(strings.TrimPrefix(r.URL.Path, "/v2/"), "/tags/list"); ok {
			f.listTags(w, r, name)
			return
		}
		rest, ok := strings.CutPrefix(r.URL.Path, "/v2/")
		name, tag, found := strings.Cut(rest, "/manifests/")
		if !ok || !found {
			http.NotFound(w, r)
			return
		}
		key := name + ":" + tag
		f.mu.Lock()
		status, set := f.status[key]
		tagged := f.tagged
		f.mu.Unlock()
		digest := digestOf(key)
		if !set {
			status = 404
			if d, ok := taggedDigest(tagged, key); ok {
				status, digest = 200, d
			}
		}
		if status == 200 {
			w.Header().Set("Docker-Content-Digest", digest)
		}
		w.WriteHeader(status)
	}))
	return f
}

// taggedDigest reads the file in which the stand-in for docker records each
// `buildx imagetools create`: "<target> <source>@<digest>" on a line.
func taggedDigest(file, key string) (string, bool) {
	if file == "" {
		return "", false
	}
	body, err := os.ReadFile(file)
	if err != nil {
		return "", false
	}
	for _, line := range strings.Split(string(body), "\n") {
		target, source, ok := strings.Cut(line, " ")
		if !ok {
			continue
		}
		if _, targetKey, _ := strings.Cut(target, "/"); targetKey != key {
			continue
		}
		if _, digest, found := strings.Cut(source, "@"); found {
			return digest, true
		}
	}
	return "", false
}

func digestOf(key string) string {
	sum := sha256.Sum256([]byte(key))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// listTags serves one page of an image's tags: those after the tag named by
// last, n of them, or all when n is not given.
func (f *fakeRegistry) listTags(w http.ResponseWriter, r *http.Request, name string) {
	f.mu.Lock()
	all, known := f.tags[name]
	all = append([]string(nil), all...)
	f.mu.Unlock()
	if !known {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"errors":[{"code":"NAME_UNKNOWN"}]}`))
		return
	}
	start := 0
	if last := r.URL.Query().Get("last"); last != "" {
		start = slices.Index(all, last) + 1
	}
	n := len(all)
	if q := r.URL.Query().Get("n"); q != "" {
		if v, err := strconv.Atoi(q); err == nil && v > 0 {
			n = v
		}
	}
	end := min(start+n, len(all))
	if end < len(all) {
		w.Header().Set("Link", fmt.Sprintf(`</v2/%s/tags/list?n=%d&last=%s>; rel="next"`, name, n, url.QueryEscape(all[end-1])))
	}
	body, err := json.Marshal(map[string]any{"name": name, "tags": all[start:end]})
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(body)
}

// setTags sets the tags the registry lists for an image, by its name
// without the registry, such as owner/nommie-backend.
func (f *fakeRegistry) setTags(name string, tags ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tags[name] = append([]string(nil), tags...)
}

func (f *fakeRegistry) set(key string, status int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.status[key] = status
}

func (f *fakeRegistry) setTagged(file string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tagged = file
}

// asked is how many requests the registry has had.
func (f *fakeRegistry) asked() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.requests
}

// ask-registry gives the credentials of its environment for a token, and prints
// the registry's answer.
func TestProgramAskRegistryWithCredentials(t *testing.T) {
	t.Parallel()
	const digest = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	var srv *httptest.Server
	srv = serveHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			if user, password, _ := r.BasicAuth(); user != "someone" || password != "secret" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			_, _ = w.Write([]byte(`{"token":"given"}`))
			return
		}
		if r.Header.Get("Authorization") != "Bearer given" {
			w.Header().Set("Www-Authenticate", `Bearer realm="`+srv.URL+`/token",service="registry.test"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Docker-Content-Digest", digest)
	}))
	st := newStage(t)
	for password, want := range map[string]string{"secret": "present " + digest + "\n", "wrong": "denied\n"} {
		res := st.runWith([]string{"REGISTRY_USER=someone", "REGISTRY_PASSWORD=" + password}, "",
			"deployer", "ask-registry", hostOf(srv)+"/"+repoName+":tag")
		if res.code != 0 || res.stdout != want {
			t.Errorf("password %s: exit %d, stdout %q, stderr %q; want 0 and %q", password, res.code, res.stdout, res.stderr, want)
		}
	}
}
