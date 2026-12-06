package ratelimit_test

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/robpatriot/nommie/internal/ratelimit"
)

// sink records what is logged, with every attribute flattened to text.
type sink struct {
	mu      sync.Mutex
	records []logged
}

type logged struct {
	level slog.Level
	text  string
}

func (s *sink) Enabled(context.Context, slog.Level) bool { return true }
func (s *sink) WithAttrs([]slog.Attr) slog.Handler       { return s }
func (s *sink) WithGroup(string) slog.Handler            { return s }
func (s *sink) Handle(_ context.Context, r slog.Record) error {
	var b strings.Builder
	b.WriteString(r.Message)
	r.Attrs(func(a slog.Attr) bool {
		fmt.Fprintf(&b, " %s=%v", a.Key, a.Value.Resolve())
		return true
	})
	s.mu.Lock()
	defer s.mu.Unlock()
	s.records = append(s.records, logged{level: r.Level, text: b.String()})
	return nil
}

func (s *sink) all() []logged {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]logged(nil), s.records...)
}

type reached struct{ n int }

func (r *reached) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		r.n++
		w.WriteHeader(http.StatusNoContent)
	})
}

func request(remote string, forwarded ...string) *http.Request {
	r := httptest.NewRequest(http.MethodGet, "/api/auth/sign-in", nil)
	r.RemoteAddr = remote
	for _, v := range forwarded {
		r.Header.Add(ratelimit.ForwardedHeader, v)
	}
	return r
}

func serve(h http.Handler, r *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func newByAddress(t testing.TB, limit ratelimit.Limit, trust string) (http.Handler, *reached, *sink) {
	t.Helper()
	logs := &sink{}
	next := &reached{}
	b := ratelimit.NewByAddress(slog.New(logs), limit, mustProxies(t, trust))
	return b.Middleware(next.handler()), next, logs
}

func TestOverTheLimitAnswers429WithRetryAfter(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, next, _ := newByAddress(t, ratelimit.Limit{Burst: 2, Every: 2500 * time.Millisecond}, "")
		for i := range 2 {
			if w := serve(h, request("192.0.2.1:1000")); w.Code != http.StatusNoContent {
				t.Fatalf("request %d: status %d, want the handler's 204", i, w.Code)
			}
		}
		w := serve(h, request("192.0.2.1:1000"))
		if w.Code != http.StatusTooManyRequests {
			t.Fatalf("status %d, want 429", w.Code)
		}
		// 2.5 s rounded up.
		if got := w.Header().Get("Retry-After"); got != "3" {
			t.Errorf("Retry-After = %q, want 3", got)
		}
		if next.n != 2 {
			t.Errorf("the handler ran %d times, want 2", next.n)
		}

		// After the time it said, the caller is let through again.
		time.Sleep(2500 * time.Millisecond)
		if w := serve(h, request("192.0.2.1:1000")); w.Code != http.StatusNoContent {
			t.Fatalf("status %d after waiting, want 204", w.Code)
		}
	})
}

func TestRetryAfterIsAtLeastOneSecond(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, _, _ := newByAddress(t, ratelimit.Limit{Burst: 1, Every: 100 * time.Millisecond}, "")
		serve(h, request("192.0.2.1:1000"))
		w := serve(h, request("192.0.2.1:1000"))
		if w.Code != http.StatusTooManyRequests {
			t.Fatalf("status %d, want 429", w.Code)
		}
		if got := w.Header().Get("Retry-After"); got != "1" {
			t.Errorf("Retry-After = %q, want 1", got)
		}
	})
}

func TestRetryAfterIsInWholeSeconds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, _, _ := newByAddress(t, ratelimit.Limit{Burst: 1, Every: 6 * time.Second}, "")
		serve(h, request("192.0.2.1:1000"))
		time.Sleep(1500 * time.Millisecond)
		w := serve(h, request("192.0.2.1:1000"))
		// 4.5 s left.
		got, err := strconv.Atoi(w.Header().Get("Retry-After"))
		if err != nil || got != 5 {
			t.Errorf("Retry-After = %q, want 5", w.Header().Get("Retry-After"))
		}
	})
}

func TestAddressesAreCountedApart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, _, _ := newByAddress(t, ratelimit.Limit{Burst: 1, Every: time.Hour}, "")
		if w := serve(h, request("192.0.2.1:1000")); w.Code != http.StatusNoContent {
			t.Fatalf("first caller: %d", w.Code)
		}
		if w := serve(h, request("192.0.2.2:1000")); w.Code != http.StatusNoContent {
			t.Fatalf("a second address was refused: %d", w.Code)
		}
		if w := serve(h, request("192.0.2.1:1000")); w.Code != http.StatusTooManyRequests {
			t.Fatalf("the first address again: %d, want 429", w.Code)
		}
	})
}

func TestThePortDoesNotChangeTheCaller(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, _, _ := newByAddress(t, ratelimit.Limit{Burst: 1, Every: time.Hour}, "")
		serve(h, request("192.0.2.1:1000"))
		if w := serve(h, request("192.0.2.1:2000")); w.Code != http.StatusTooManyRequests {
			t.Fatalf("a new port gave a new counter: %d", w.Code)
		}
	})
}

func TestForwardedAddressesAreCountedPerTheRule(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, _, _ := newByAddress(t, ratelimit.Limit{Burst: 1, Every: time.Hour}, "private")
		proxy := "10.0.0.1:5000"
		if w := serve(h, request(proxy, "203.0.113.1")); w.Code != http.StatusNoContent {
			t.Fatalf("first caller: %d", w.Code)
		}
		if w := serve(h, request(proxy, "203.0.113.2")); w.Code != http.StatusNoContent {
			t.Fatalf("a caller behind the same proxy shares its limit: %d", w.Code)
		}
		// The same caller, with forged entries before it and a trusted proxy
		// after it, is the same caller.
		if w := serve(h, request(proxy, "6.6.6.6, 203.0.113.1, 10.0.0.9")); w.Code != http.StatusTooManyRequests {
			t.Fatalf("the first caller again, with a forged prefix: %d, want 429", w.Code)
		}
		if w := serve(h, request("10.0.0.7:5000", "1.1.1.1", "203.0.113.2")); w.Code != http.StatusTooManyRequests {
			t.Fatalf("the second caller through another proxy, over two header lines: %d, want 429", w.Code)
		}
		// With no usable entry the proxy's own address is counted.
		if w := serve(h, request(proxy, "garbage")); w.Code != http.StatusNoContent {
			t.Fatalf("the proxy itself: %d", w.Code)
		}
		if w := serve(h, request(proxy)); w.Code != http.StatusTooManyRequests {
			t.Fatalf("the proxy itself again: %d, want 429", w.Code)
		}
	})
}

func TestAnUntrustedConnectionCannotChooseItsAddress(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, _, _ := newByAddress(t, ratelimit.Limit{Burst: 1, Every: time.Hour}, "")
		serve(h, request("192.0.2.1:1000", "203.0.113.1"))
		if w := serve(h, request("192.0.2.1:1000", "203.0.113.2")); w.Code != http.StatusTooManyRequests {
			t.Fatalf("a changed header escaped the limit: %d", w.Code)
		}
		if w := serve(h, request("192.0.2.1:1000")); w.Code != http.StatusTooManyRequests {
			t.Fatalf("dropping the header escaped the limit: %d", w.Code)
		}
	})
}

func TestAnIgnoredHeaderIsReportedAtMostOnceAMinute(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, _, logs := newByAddress(t, ratelimit.Limit{Burst: 1000, Every: time.Millisecond}, "")
		const remote, forwarded = "192.0.2.77:4321", "203.0.113.99"

		for range 5 {
			serve(h, request(remote, forwarded))
			time.Sleep(5 * time.Second)
		}
		got := logs.all()
		if len(got) != 1 {
			t.Fatalf("%d lines logged for five ignored headers within a minute, want 1: %v", len(got), got)
		}
		if got[0].level < slog.LevelError {
			t.Errorf("logged at %v, want an error", got[0].level)
		}
		if !strings.Contains(got[0].text, "TRUSTED_PROXIES") {
			t.Errorf("the line does not name TRUSTED_PROXIES: %s", got[0].text)
		}

		// Later, it is reported again: the line is rate-limited, not a
		// one-off.
		time.Sleep(2 * time.Minute)
		serve(h, request(remote, forwarded))
		if n := len(logs.all()); n != 2 {
			t.Fatalf("%d lines after a further two minutes, want 2", n)
		}
	})
}

func TestTheIgnoredHeaderLineNeverHoldsAnAddress(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, _, logs := newByAddress(t, ratelimit.Limit{Burst: 1, Every: time.Hour}, "")
		// The second request is refused too, so every path is exercised.
		serve(h, request("192.0.2.77:4321", "203.0.113.99, 198.51.100.3"))
		serve(h, request("192.0.2.77:4321", "203.0.113.99"))
		if len(logs.all()) == 0 {
			t.Fatal("nothing was logged")
		}
		for _, l := range logs.all() {
			for _, secret := range []string{"192.0.2.77", "203.0.113.99", "198.51.100.3", "4321"} {
				if strings.Contains(l.text, secret) {
					t.Errorf("a logged line holds %q: %s", secret, l.text)
				}
			}
		}
	})
}

func TestNoLineWithoutAnIgnoredHeader(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		trusted, _, trustedLogs := newByAddress(t, ratelimit.Limit{Burst: 5, Every: time.Second}, "private")
		serve(trusted, request("10.0.0.1:80", "203.0.113.1"))
		serve(trusted, request("10.0.0.1:80"))
		untrusted, _, untrustedLogs := newByAddress(t, ratelimit.Limit{Burst: 5, Every: time.Second}, "")
		serve(untrusted, request("192.0.2.1:80"))
		if n := len(trustedLogs.all()); n != 0 {
			t.Errorf("%d lines for requests from a trusted proxy", n)
		}
		if n := len(untrustedLogs.all()); n != 0 {
			t.Errorf("%d lines for a request without the header", n)
		}
	})
}
