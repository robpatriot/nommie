package site_test

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/robpatriot/nommie/internal/deployer/site"
)

const (
	page = `<!doctype html><html><body><div id="root"></div></body></html>`
	// The error of a Connect call as the backend writes it.
	apiError = `{"code":"failed_precondition","message":"x","details":[{"type":"nommie.v1.ErrorDetail","value":""}]}`
	getMe    = "/api/nommie.v1.UserService/GetMe"
)

// limit is long enough for a request that times out and another after it. A
// refused certificate is asked for again each second until it has passed, and
// each time costs a real handshake.
const limit = 7 * time.Second

type deployed struct {
	pageStatus, apiStatus int
	apiBody               string

	mu    sync.Mutex
	calls []*http.Request
}

func healthy() *deployed {
	return &deployed{pageStatus: http.StatusOK, apiStatus: http.StatusUnauthorized, apiBody: apiError}
}

func (d *deployed) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	d.mu.Lock()
	d.calls = append(d.calls, r.Clone(context.Background()))
	d.mu.Unlock()
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/":
		w.WriteHeader(d.pageStatus)
		_, _ = io.WriteString(w, page)
	case r.Method == http.MethodPost && r.URL.Path == getMe:
		w.WriteHeader(d.apiStatus)
		_, _ = io.WriteString(w, d.apiBody)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (d *deployed) requests() []*http.Request {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]*http.Request(nil), d.calls...)
}

// served is a site in memory, on this host's port 8443 alone.
type served struct {
	net.Listener
	calls chan net.Conn
	done  chan struct{}
	once  sync.Once
}

func (s *served) Accept() (net.Conn, error) {
	select {
	case c := <-s.calls:
		return c, nil
	case <-s.done:
		return nil, net.ErrClosed
	}
}

func (s *served) Close() error {
	s.once.Do(func() { close(s.done) })
	return nil
}

func (s *served) Addr() net.Addr { return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 8443} }

func (s *served) connect(ctx context.Context, _, address string) (net.Conn, error) {
	if address != "127.0.0.1:8443" {
		return nil, errors.New("nothing listens at " + address)
	}
	ours, theirs := net.Pipe()
	select {
	case s.calls <- theirs:
		return ours, nil
	case <-s.done:
		return nil, errors.New("nothing listens at " + address)
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// ask asks the site that h serves, in a bubble, where time passes at once. An
// address of https has a certificate signed by nothing this host trusts.
func ask(ctx context.Context, t *testing.T, h http.Handler, address string) error {
	t.Helper()
	l := &served{calls: make(chan net.Conn), done: make(chan struct{})}
	srv := &httptest.Server{Listener: l, Config: &http.Server{Handler: h}}
	if strings.HasPrefix(address, "https:") {
		srv.StartTLS()
	} else {
		srv.Start()
	}
	defer srv.Close()
	return site.AskThrough(ctx, address, limit, l.connect)
}

// The name need not resolve: the request goes to this host, under that name.
// The call carries no compatibility number.
func TestASiteThatAnswersIsAskedOnThisHost(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := healthy()
		if err := ask(t.Context(), t, d, "http://nommie.invalid:8443"); err != nil {
			t.Fatal(err)
		}
		calls := 0
		for _, r := range d.requests() {
			if r.Host != "nommie.invalid:8443" {
				t.Errorf("%s asked of host %q; want nommie.invalid:8443", r.URL.Path, r.Host)
			}
			if r.URL.Path == getMe {
				calls++
				if v := r.Header.Values("X-Nommie-Compatibility"); len(v) != 0 {
					t.Errorf("GetMe carried X-Nommie-Compatibility %q; want none", v)
				}
			}
		}
		if calls != 1 {
			t.Errorf("GetMe asked %d times; want once", calls)
		}
	})
}

func TestAnyErrorOfTheBackendCounts(t *testing.T) {
	for _, status := range []int{401, 500} {
		synctest.Test(t, func(t *testing.T) {
			d := healthy()
			d.apiStatus = status
			if err := ask(t.Context(), t, d, "http://localhost:8443"); err != nil {
				t.Errorf("the API's error with status %d: %v; want the site to answer", status, err)
			}
		})
	}
}

func TestASiteWithoutBothDoesNotAnswer(t *testing.T) {
	for name, spoil := range map[string]func(d *deployed){
		"no backend, 404":        func(d *deployed) { d.apiStatus, d.apiBody = 404, "404 page not found\n" },
		"no backend, 502":        func(d *deployed) { d.apiStatus, d.apiBody = 502, "Bad Gateway" },
		"no backend, the page":   func(d *deployed) { d.apiStatus, d.apiBody = 200, page },
		"a backend with no page": func(d *deployed) { d.pageStatus = 502 },
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d := healthy()
				spoil(d)
				err := ask(t.Context(), t, d, "http://localhost:8443")
				if err == nil || len(d.requests()) == 0 {
					t.Errorf("error %v after %d requests; want a site that was asked and did not answer", err, len(d.requests()))
				}
			})
		})
	}
}

func TestASiteIsAskedUntilItAnswers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := healthy()
		var calls atomic.Int32
		err := ask(t.Context(), t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == getMe && calls.Add(1) == 1 {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			d.ServeHTTP(w, r)
		}), "http://localhost:8443")
		if err != nil {
			t.Fatal(err)
		}
		if n := calls.Load(); n != 2 {
			t.Errorf("GetMe asked %d times; want 2", n)
		}
	})
}

func TestTheCertificateIsCheckedButForLocalhost(t *testing.T) {
	for name, accepted := range map[string]bool{
		"localhost": true, "nommie.localhost": true,
		"example.net": false, "notlocalhost": false, "localhost.example.net": false,
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d := healthy()
				err := ask(t.Context(), t, d, "https://"+name+":8443")
				switch {
				case accepted && err != nil:
					t.Errorf("%v; want the certificate accepted", err)
				case !accepted && (err == nil || len(d.requests()) != 0):
					t.Errorf("error %v, %d requests sent; want the certificate refused", err, len(d.requests()))
				}
			})
		})
	}
}

// silent takes a request and never answers it. It reads the body, without which
// the server does not notice that the caller has gone.
func silent(asked func()) http.Handler {
	return http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		asked()
		<-r.Context().Done()
	})
}

func TestTheLimitEndsTheAsking(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		begin := time.Now()
		if err := ask(t.Context(), t, silent(func() {}), "http://localhost:8443"); err == nil {
			t.Error("no error from a site that never answers")
		}
		if took := time.Since(begin); took != limit {
			t.Errorf("took %s with a limit of %s", took, limit)
		}
	})
}

func TestACancelledContextEndsTheAsking(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		begin := time.Now()
		if err := ask(ctx, t, silent(cancel), "http://localhost:8443"); !errors.Is(err, context.Canceled) {
			t.Errorf("error %v; want the context's", err)
		}
		if took := time.Since(begin); took != 0 {
			t.Errorf("took %s after the context was cancelled", took)
		}
	})
}
