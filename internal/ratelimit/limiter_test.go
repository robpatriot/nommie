package ratelimit_test

import (
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/ratelimit"
)

var t0 = time.Date(2030, 1, 1, 12, 0, 0, 0, time.UTC)

func genLimit(t *rapid.T) ratelimit.Limit {
	return ratelimit.Limit{
		Burst: rapid.IntRange(1, 30).Draw(t, "burst"),
		Every: time.Duration(rapid.IntRange(1, 10_000).Draw(t, "everyMs")) * time.Millisecond,
	}
}

// drain makes requests at one instant until the key is refused, and returns
// how many were allowed. It stops after a bound so a broken limiter fails
// instead of looping.
func drain(l *ratelimit.Limiter, key string, now time.Time, bound int) int {
	n := 0
	for n < bound {
		if ok, _ := l.Allow(key, now); !ok {
			break
		}
		n++
	}
	return n
}

func TestAllowsTheBurstThenRefuses(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		limit := genLimit(t)
		l := ratelimit.New(limit)
		if got := drain(l, "k", t0, limit.Burst+5); got != limit.Burst {
			t.Fatalf("allowed %d at one instant, want the burst %d", got, limit.Burst)
		}
	})
}

func TestRefusalReportsTheWaitUntilTheNextRequest(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		limit := genLimit(t)
		l := ratelimit.New(limit)
		drain(l, "k", t0, limit.Burst)
		elapsed := time.Duration(rapid.Int64Range(0, int64(limit.Every)-1).Draw(t, "elapsedNs"))
		ok, wait := l.Allow("k", t0.Add(elapsed))
		if ok {
			t.Fatalf("allowed %v after the burst, less than one interval of %v", elapsed, limit.Every)
		}
		// The wait is computed in floating point, so it may be off by the
		// last nanosecond or two; a microsecond is far below anything that
		// matters to a caller.
		const slack = time.Microsecond
		want := limit.Every - elapsed
		if wait < want-slack || wait > want+slack {
			t.Fatalf("wait = %v, want %v", wait, want)
		}
		// Waiting as told is enough.
		if ok, _ := l.Allow("k", t0.Add(elapsed+wait+slack)); !ok {
			t.Fatal("refused after waiting as long as the limiter said")
		}
	})
}

func TestARefusalIsNotCounted(t *testing.T) {
	limit := ratelimit.Limit{Burst: 1, Every: 10 * time.Second}
	l := ratelimit.New(limit)
	l.Allow("k", t0)
	for range 50 {
		l.Allow("k", t0)
	}
	if ok, _ := l.Allow("k", t0.Add(limit.Every)); !ok {
		t.Fatal("refused one interval after the burst, though the refusals in between should cost nothing")
	}
}

func TestSteadyRateIsAllowed(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		limit := genLimit(t)
		l := ratelimit.New(limit)
		now := t0
		drain(l, "k", now, limit.Burst)
		for i := range 40 {
			now = now.Add(limit.Every)
			if ok, wait := l.Allow("k", now); !ok {
				t.Fatalf("request %d, one interval after the last, refused with wait %v", i, wait)
			}
		}
	})
}

func TestNeverMoreThanTheBurstPlusTheRefill(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		limit := genLimit(t)
		l := ratelimit.New(limit)
		n := rapid.IntRange(1, 120).Draw(t, "requests")
		now := t0
		allowed := 0
		for i := range n {
			if i > 0 {
				gap := time.Duration(rapid.Int64Range(0, int64(2*limit.Every)).Draw(t, "gapNs"))
				now = now.Add(gap)
			}
			ok, _ := l.Allow("k", now)
			if i < limit.Burst && !ok {
				t.Fatalf("request %d of the first %d was refused", i, limit.Burst)
			}
			if ok {
				allowed++
			}
		}
		span := now.Sub(t0)
		most := limit.Burst + int(span/limit.Every)
		if allowed > most {
			t.Fatalf("allowed %d in %v, at most %d (burst %d, one per %v)", allowed, span, most, limit.Burst, limit.Every)
		}
	})
}

func TestAnIdleKeyRegainsItsBurstAndNoMore(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		limit := genLimit(t)
		l := ratelimit.New(limit)
		used := rapid.IntRange(1, limit.Burst).Draw(t, "used")
		for range used {
			l.Allow("k", t0)
		}
		idle := time.Duration(limit.Burst)*limit.Every +
			time.Duration(rapid.Int64Range(0, int64(1000*limit.Every)).Draw(t, "extraIdleNs"))
		if got := drain(l, "k", t0.Add(idle), limit.Burst+5); got != limit.Burst {
			t.Fatalf("after idling %v allowed %d, want exactly the burst %d", idle, got, limit.Burst)
		}
	})
}

func TestKeysAreIndependent(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		limit := genLimit(t)
		l := ratelimit.New(limit)
		drain(l, "a", t0, limit.Burst)
		if ok, _ := l.Allow("a", t0); ok {
			t.Fatal("a was allowed past its burst")
		}
		if got := drain(l, "b", t0, limit.Burst+5); got != limit.Burst {
			t.Fatalf("b was allowed %d after a was exhausted, want %d", got, limit.Burst)
		}
	})
}

func TestLenCountsKeysInUse(t *testing.T) {
	l := ratelimit.New(ratelimit.Limit{Burst: 3, Every: time.Second})
	if got := l.Len(); got != 0 {
		t.Fatalf("Len of a new limiter = %d", got)
	}
	l.Allow("a", t0)
	l.Allow("b", t0)
	l.Allow("b", t0)
	if got := l.Len(); got != 2 {
		t.Fatalf("Len = %d after two keys were used, want 2", got)
	}
}

func TestAKeyWithItsWholeBurstBackIsForgotten(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		limit := genLimit(t)
		l := ratelimit.New(limit)
		keys := rapid.IntRange(1, 50).Draw(t, "keys")
		for i := range keys {
			l.Allow(string(rune('a'+i)), t0)
		}
		if got := l.Len(); got != keys {
			t.Fatalf("Len = %d, want %d", got, keys)
		}
		// Long after, one other key is used; the first ones have their whole
		// burst back and must not be held.
		later := t0.Add(3 * time.Duration(limit.Burst) * limit.Every)
		l.Allow("other", later)
		if got := l.Len(); got != 1 {
			t.Fatalf("Len = %d after %d idle keys regained their burst, want only the active one", got, keys)
		}
	})
}

func TestAKeyThatIsStillRefillingIsKept(t *testing.T) {
	limit := ratelimit.Limit{Burst: 4, Every: time.Second}
	l := ratelimit.New(limit)
	drain(l, "a", t0, limit.Burst)
	// One interval after the burst was used up, a has one token, not four.
	now := t0.Add(limit.Every)
	l.Allow("b", now)
	if ok, _ := l.Allow("a", now); !ok {
		t.Fatal("a was refused with a token back")
	}
	if ok, _ := l.Allow("a", now); ok {
		t.Fatal("a was allowed a second request with only one token back")
	}
}

func TestNewRefusesALimitThatAllowsNothingOrEverything(t *testing.T) {
	for name, limit := range map[string]ratelimit.Limit{
		"no burst":       {Burst: 0, Every: time.Second},
		"negative burst": {Burst: -1, Every: time.Second},
		"no interval":    {Burst: 1, Every: 0},
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Error("New did not panic")
				}
			}()
			ratelimit.New(limit)
		})
	}
}

func TestRetryAfterSecondsRoundsUpToAtLeastOne(t *testing.T) {
	cases := []struct {
		wait time.Duration
		want int
	}{
		{0, 1},
		{time.Nanosecond, 1},
		{500 * time.Millisecond, 1},
		{time.Second, 1},
		{time.Second + time.Nanosecond, 2},
		{2500 * time.Millisecond, 3},
		{6 * time.Second, 6},
		{59*time.Second + 100*time.Millisecond, 60},
	}
	for _, c := range cases {
		if got := ratelimit.RetryAfterSeconds(c.wait); got != c.want {
			t.Errorf("RetryAfterSeconds(%v) = %d, want %d", c.wait, got, c.want)
		}
	}
}

func TestRetryAfterSecondsIsTheCeilingOfTheWait(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		ms := rapid.Int64Range(1, 10_000_000).Draw(t, "ms")
		wait := time.Duration(ms) * time.Millisecond
		got := ratelimit.RetryAfterSeconds(wait)
		if time.Duration(got)*time.Second < wait {
			t.Fatalf("%d s is less than the wait %v", got, wait)
		}
		if got > 1 && time.Duration(got-1)*time.Second >= wait {
			t.Fatalf("%d s is more than one second beyond the wait %v", got, wait)
		}
	})
}
