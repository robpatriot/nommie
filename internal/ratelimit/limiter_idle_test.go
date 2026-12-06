package ratelimit_test

import (
	"slices"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/ratelimit"
)

// requireExactlyBurstThenRefused checks that the key is allowed exactly its
// burst at one instant and refused the next request.
func requireExactlyBurstThenRefused(t interface {
	Fatalf(string, ...any)
}, l *ratelimit.Limiter, key string, now time.Time, burst int) {
	if got := drain(l, key, now, burst+5); got != burst {
		t.Fatalf("key %s was allowed %d at one instant, want exactly its burst %d", key, got, burst)
	}
	if ok, _ := l.Allow(key, now); ok {
		t.Fatalf("key %s was allowed a request beyond its burst", key)
	}
}

func TestAnIdleKeyNeverExceedsItsBurstWhileOtherKeysAreActive(t *testing.T) {
	limit := ratelimit.Limit{Burst: 3, Every: time.Second}
	l := ratelimit.New(limit)
	l.Allow("a", t0)
	// a is idle for 100 s, thirty-three times a full refill. b is used
	// throughout, the last time just before a returns.
	for _, offset := range []time.Duration{time.Second, 5 * time.Second, 20 * time.Second, 60 * time.Second, 99*time.Second + 900*time.Millisecond} {
		l.Allow("b", t0.Add(offset))
	}
	requireExactlyBurstThenRefused(t, l, "a", t0.Add(100*time.Second), limit.Burst)
}

func TestAnIdleKeyNeverExceedsItsBurstWhileOtherKeysAreActiveProperty(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		limit := genLimit(t)
		l := ratelimit.New(limit)
		used := rapid.IntRange(1, limit.Burst).Draw(t, "used")
		for range used {
			l.Allow("a", t0)
		}
		fill := time.Duration(limit.Burst) * limit.Every
		idle := fill * time.Duration(rapid.IntRange(2, 50).Draw(t, "refills"))
		n := rapid.IntRange(1, 30).Draw(t, "requestsOfB")
		offsets := make([]time.Duration, n)
		for i := range offsets {
			offsets[i] = time.Duration(rapid.Int64Range(0, int64(idle)).Draw(t, "offsetNs"))
		}
		// Always one just before a returns.
		offsets = append(offsets, idle-time.Duration(rapid.Int64Range(1, int64(limit.Every)).Draw(t, "beforeNs")))
		slices.Sort(offsets)
		for _, o := range offsets {
			l.Allow("b", t0.Add(o))
		}
		requireExactlyBurstThenRefused(t, l, "a", t0.Add(idle), limit.Burst)
	})
}

func TestARefusalNeverReportsAZeroWait(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		limit := genLimit(t)
		l := ratelimit.New(limit)
		drain(l, "k", t0, limit.Burst)
		// Anywhere short of one interval, including the last nanosecond.
		elapsed := time.Duration(rapid.Int64Range(0, int64(limit.Every)-1).Draw(t, "elapsedNs"))
		ok, wait := l.Allow("k", t0.Add(elapsed))
		if ok {
			t.Fatalf("allowed %v after the burst, less than one interval of %v", elapsed, limit.Every)
		}
		if wait <= 0 {
			t.Fatalf("a refusal %v into an interval of %v reported a wait of %v", elapsed, limit.Every, wait)
		}
	})
}

func TestARefusalOneNanosecondShortOfAnIntervalWaitsAboveZero(t *testing.T) {
	l := ratelimit.New(ratelimit.Limit{Burst: 1, Every: 2 * time.Millisecond})
	l.Allow("k", t0)
	ok, wait := l.Allow("k", t0.Add(2*time.Millisecond-time.Nanosecond))
	if ok {
		t.Fatal("allowed before the interval passed")
	}
	if wait <= 0 {
		t.Fatalf("wait = %v, want above zero", wait)
	}
}
