package ratelimit_test

import (
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/robpatriot/nommie/internal/ratelimit"
)

func newChecker(t testing.TB, limit ratelimit.Limit, trust string) (*ratelimit.ByAddress, *sink) {
	t.Helper()
	logs := &sink{}
	return ratelimit.NewByAddress(slog.New(logs), limit, mustProxies(t, trust)), logs
}

func check(t *testing.T, b *ratelimit.ByAddress, r *http.Request) (bool, time.Duration) {
	t.Helper()
	_, ok, wait := b.Check(r)
	return ok, wait
}

func TestCheckAllowsTheBurstThenRefusesWithAWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b, _ := newChecker(t, ratelimit.Limit{Burst: 2, Every: 4 * time.Second}, "")
		for i := range 2 {
			if ok, _ := check(t, b, request("192.0.2.1:1000")); !ok {
				t.Fatalf("request %d within the burst was refused", i)
			}
		}
		ok, wait := check(t, b, request("192.0.2.1:1000"))
		if ok {
			t.Fatal("a request over the burst was allowed")
		}
		if wait <= 0 || wait > 4*time.Second {
			t.Errorf("wait = %v, want above zero and at most one interval", wait)
		}
		time.Sleep(4 * time.Second)
		if ok, _ := check(t, b, request("192.0.2.1:1000")); !ok {
			t.Error("refused after waiting one interval")
		}
	})
}

func TestCheckCountsAddressesApartAndByTheRule(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b, _ := newChecker(t, ratelimit.Limit{Burst: 1, Every: time.Hour}, "private")
		allowed := func(remote string, forwarded ...string) bool {
			ok, _ := check(t, b, request(remote, forwarded...))
			return ok
		}
		if !allowed("10.0.0.1:80", "203.0.113.1") {
			t.Fatal("first caller")
		}
		if allowed("10.0.0.1:80", "6.6.6.6, 203.0.113.1") {
			t.Error("forged entries gave a fresh count")
		}
		if !allowed("10.0.0.1:80", "203.0.113.2") {
			t.Error("another caller shares the count")
		}
		if !allowed("198.51.100.1:80") {
			t.Error("a direct caller shares the count")
		}
		if allowed("198.51.100.1:99") {
			t.Error("a direct caller's second request was allowed")
		}
		// IPv6 by its /64, IPv4 by address.
		if !allowed("[2001:db8:1:2::1]:80") || allowed("[2001:db8:1:2::2]:80") || !allowed("[2001:db8:1:3::1]:80") {
			t.Error("IPv6 callers are not counted by /64")
		}
	})
}

func TestCheckSharesTheCountWithMiddleware(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b, _ := newChecker(t, ratelimit.Limit{Burst: 1, Every: time.Hour}, "")
		if ok, _ := check(t, b, request("192.0.2.1:1000")); !ok {
			t.Fatal("first")
		}
		h := b.Middleware((&reached{}).handler())
		if w := serve(h, request("192.0.2.1:1000")); w.Code != http.StatusTooManyRequests {
			t.Errorf("status %d, want 429: the request Check counted was not remembered", w.Code)
		}
	})
}

func TestRequestsWithoutAReadableAddressShareOneCount(t *testing.T) {
	for _, trust := range []string{"", "private"} {
		t.Run("trust "+trust, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				b, logs := newChecker(t, ratelimit.Limit{Burst: 2, Every: time.Hour}, trust)
				const unreadable1, unreadable2 = "not-an-address-AAA", "other-garbage-BBB"

				if ok, _ := check(t, b, request(unreadable1)); !ok {
					t.Fatal("first request refused")
				}
				// A different unreadable text is counted together with the first.
				if ok, _ := check(t, b, request(unreadable2)); !ok {
					t.Fatal("second request refused, within the burst")
				}
				ok, wait := check(t, b, request(unreadable1))
				if ok || wait <= 0 {
					t.Fatalf("third request: ok=%v wait=%v, want refused with a wait", ok, wait)
				}
				if ok, _ := check(t, b, request("")); ok {
					t.Error("an empty remote address is not counted with the others")
				}
				// Requests with readable addresses are counted apart.
				if ok, _ := check(t, b, request("192.0.2.1:1000")); !ok {
					t.Error("a readable address shares the count of the unreadable ones")
				}

				lines := logs.all()
				if len(lines) == 0 {
					t.Fatal("no error was logged")
				}
				for _, l := range lines {
					if l.level < slog.LevelError {
						t.Errorf("logged below error level: %v", l)
					}
					for _, secret := range []string{unreadable1, unreadable2, "AAA", "BBB"} {
						if strings.Contains(l.text, secret) {
							t.Errorf("a line holds the address text %q: %s", secret, l.text)
						}
					}
				}
			})
		})
	}
}

func TestMiddlewareCountsARequestWithoutAReadableAddressAndDoesNotAnswer500(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b, logs := newChecker(t, ratelimit.Limit{Burst: 1, Every: time.Hour}, "")
		h := b.Middleware((&reached{}).handler())
		if w := serve(h, request("not-an-address-AAA")); w.Code != http.StatusNoContent {
			t.Fatalf("first: status %d, want the handler's 204", w.Code)
		}
		w := serve(h, request("other-garbage-BBB"))
		if w.Code != http.StatusTooManyRequests {
			t.Fatalf("second: status %d, want 429 from the shared count", w.Code)
		}
		if w.Header().Get("Retry-After") == "" {
			t.Error("the 429 has no Retry-After")
		}
		if w := serve(h, request("192.0.2.1:1000")); w.Code != http.StatusNoContent {
			t.Errorf("a readable address: status %d, want 204", w.Code)
		}
		for _, l := range logs.all() {
			if strings.Contains(l.text, "AAA") || strings.Contains(l.text, "BBB") {
				t.Errorf("a line holds the address text: %s", l.text)
			}
		}
		if len(logs.all()) == 0 {
			t.Error("no error was logged")
		}
	})
}

func TestCheckReportsAnIgnoredHeaderOncePerMinuteWithoutAnAddress(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b, logs := newChecker(t, ratelimit.Limit{Burst: 1000, Every: time.Millisecond}, "")
		for range 4 {
			check(t, b, request("192.0.2.77:4321", "203.0.113.99"))
			time.Sleep(5 * time.Second)
		}
		got := logs.all()
		if len(got) != 1 {
			t.Fatalf("%d lines, want 1: %v", len(got), got)
		}
		if got[0].level < slog.LevelError || !strings.Contains(got[0].text, "TRUSTED_PROXIES") {
			t.Errorf("want an error naming TRUSTED_PROXIES: %v", got[0])
		}
		for _, secret := range []string{"192.0.2.77", "203.0.113.99", "4321"} {
			if strings.Contains(got[0].text, secret) {
				t.Errorf("the line holds %q", secret)
			}
		}
		time.Sleep(2 * time.Minute)
		check(t, b, request("192.0.2.77:4321", "203.0.113.99"))
		if n := len(logs.all()); n != 2 {
			t.Errorf("%d lines after two more minutes, want 2", n)
		}
	})
}

// The ignored-header line is rate-limited for each limit apart: a second
// limiter has its own once-a-minute.
func TestEachLimiterReportsAnIgnoredHeaderOnItsOwn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		logs := &sink{}
		limit := ratelimit.Limit{Burst: 1000, Every: time.Millisecond}
		a := ratelimit.NewByAddress(slog.New(logs), limit, ratelimit.Proxies{})
		b := ratelimit.NewByAddress(slog.New(logs), limit, ratelimit.Proxies{})
		check(t, a, request("192.0.2.1:1", "203.0.113.1"))
		check(t, b, request("192.0.2.1:1", "203.0.113.1"))
		if n := len(logs.all()); n != 2 {
			t.Errorf("%d lines for two limiters, want 2", n)
		}
	})
}
