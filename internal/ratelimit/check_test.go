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

func TestRequestsWithoutAReadableAddressShareOneCount(t *testing.T) {
	for _, trust := range []string{"", "private"} {
		t.Run("trust "+trust, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				b, logs := newChecker(t, ratelimit.Limit{Burst: 2, Every: time.Hour}, trust)
				const unreadable1, unreadable2 = "not-an-address-AAA:1", "other-garbage-BBB"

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
