package images_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/robpatriot/nommie/internal/deployer/images"
	"github.com/robpatriot/nommie/internal/deployer/registry"
)

const digest = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

// The tags that scripts/build-images gives Caddy's image: the first 12 hex
// digits of the SHA-256 of its Dockerfile, here the published test vectors.
func TestCaddyTag(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]string{"": "e3b0c44298fc", "abc": "ba7816bf8f01"} {
		if got := images.CaddyTag([]byte(text)); got != want {
			t.Errorf("CaddyTag(%q) = %q; want %q", text, got, want)
		}
	}
}

func TestTheImagesOfACommit(t *testing.T) {
	t.Parallel()
	s := images.Set{Prefix: "registry.example/owner/", Tag: "c0ffee", CaddyTag: "cadd1"}
	got := s.Published()
	slices.Sort(got)
	want := []string{
		"registry.example/owner/nommie-backend:c0ffee",
		"registry.example/owner/nommie-caddy:cadd1",
		"registry.example/owner/nommie-deployer:c0ffee",
		"registry.example/owner/nommie-frontend:c0ffee",
	}
	if !slices.Equal(got, want) {
		t.Errorf("published %q; want %q", got, want)
	}
	if got, want := (images.Set{Tag: "c0ffee"}).FakeIDP(), "nommie-fakeidp:c0ffee"; got != want {
		t.Errorf("fake provider %q; want %q", got, want)
	}
}

var errHost = errors.New("the host cannot be asked")

// fakeHost records what it is asked.
type fakeHost struct {
	has             []string
	pullErr, hasErr error
	pulled          []string
}

func (h *fakeHost) Pull(_ context.Context, image string) error {
	h.pulled = append(h.pulled, image)
	return h.pullErr
}

func (h *fakeHost) HasImage(_ context.Context, image string) (bool, error) {
	return slices.Contains(h.has, image), h.hasErr
}

// setIn serves a registry that answers 200 for every image but those of which
// statuses names the repository, and gives the set that names it. A status of 0
// drops the connection.
func setIn(t *testing.T, statuses map[string]int) images.Set {
	t.Helper()
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		status, named := http.StatusOK, false
		for name, s := range statuses {
			if strings.Contains(r.URL.Path, "/nommie-"+name+"/") {
				status, named = s, true
			}
		}
		if named && status == 0 {
			panic(http.ErrAbortHandler)
		}
		if status == http.StatusOK {
			w.Header().Set("Docker-Content-Digest", digest)
		}
		w.WriteHeader(status)
	}))
	t.Cleanup(srv.Close)
	return images.Set{Prefix: strings.TrimPrefix(srv.URL, "http://") + "/owner/", Tag: "c0ffee", CaddyTag: "cadd1"}
}

func bring(t *testing.T, s images.Set, h *fakeHost) error {
	t.Helper()
	return s.Bring(t.Context(), h, registry.Credentials{}, t.Logf)
}

// wantNamed checks that the error names each of these images and no other.
func wantNamed(t *testing.T, s images.Set, err error, named ...string) {
	t.Helper()
	if err == nil {
		t.Errorf("no error; want one naming %q", named)
		return
	}
	for _, image := range s.Published() {
		if got, want := strings.Contains(err.Error(), image), slices.Contains(named, image); got != want {
			t.Errorf("error %q: names %s: %v; want %v", err, image, got, want)
		}
	}
}

// Every answer the registry gives for one image, the others being there.
func TestBringByTheRegistrysAnswer(t *testing.T) {
	t.Parallel()
	const (
		refused = iota // nothing is pulled and nothing deployed
		pulled         // the image is pulled
		onHost         // the image on the host is used
	)
	for _, c := range []struct {
		name   string
		status int
		want   int
	}{
		{"present", 200, pulled},
		{"absent", 404, refused},
		{"denied 401", 401, refused},
		{"denied 403", 403, refused},
		{"a fault of the registry", 500, onHost},
		{"a limit on requests", 429, onHost},
		{"no answer", 0, onHost},
	} {
		for _, there := range []bool{true, false} {
			name := c.name + ", on the host"
			if !there {
				name = c.name + ", not on the host"
			}
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				s := setIn(t, map[string]int{"frontend": c.status})
				h := &fakeHost{}
				if there {
					h.has = s.Published()
				}
				err := bring(t, s, h)

				var want []string
				switch c.want {
				case pulled:
					want = s.Published()
				case onHost:
					want = []string{s.Caddy(), s.Deployer(), s.Backend()}
				}
				slices.Sort(want)
				slices.Sort(h.pulled)
				if !slices.Equal(h.pulled, want) {
					t.Errorf("pulled %q; want %q", h.pulled, want)
				}
				switch {
				case c.want == refused, c.want == onHost && !there:
					wantNamed(t, s, err, s.Frontend())
				case err != nil:
					t.Errorf("error %v; want none", err)
				}
			})
		}
	}
}

func TestBringNamesEveryImageAbsentOrDenied(t *testing.T) {
	t.Parallel()
	s := setIn(t, map[string]int{"caddy": 404, "deployer": 403, "backend": 401})
	h := &fakeHost{has: s.Published()}
	wantNamed(t, s, bring(t, s, h), s.Caddy(), s.Deployer(), s.Backend())
	if len(h.pulled) != 0 {
		t.Errorf("pulled %q; want nothing", h.pulled)
	}
}

// An image that Docker cannot pull is taken from the host, and every one that
// is not there is named.
func TestBringWhenThePullFails(t *testing.T) {
	t.Parallel()
	s := setIn(t, nil)
	h := &fakeHost{pullErr: errors.New("pull failed"), has: s.Published()}
	if err := bring(t, s, h); err != nil {
		t.Errorf("every image on the host: %v; want none", err)
	}
	h = &fakeHost{pullErr: errors.New("pull failed"), has: []string{s.Caddy(), s.Deployer()}}
	wantNamed(t, s, bring(t, s, h), s.Frontend(), s.Backend())
}

// A host that cannot be asked is not a host that lacks the image.
func TestBringWhenTheHostCannotBeAsked(t *testing.T) {
	t.Parallel()
	for name, status := range map[string]int{"after a failed pull": 200, "with a registry that cannot say": 500} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := setIn(t, map[string]int{"caddy": status, "frontend": status, "deployer": status, "backend": status})
			h := &fakeHost{pullErr: errors.New("pull failed"), hasErr: errHost}
			if err := bring(t, s, h); !errors.Is(err, errHost) {
				t.Errorf("error %v; want the host's own", err)
			}
		})
	}
}
