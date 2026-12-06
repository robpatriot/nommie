package ratelimit_test

import (
	"testing"
	"time"

	"github.com/robpatriot/nommie/internal/ratelimit"
)

// A key is forgotten once it has its whole burst back, which by itself caps
// it. This is the case where that does not happen: the limiter last cleared
// its keys just before this one was full, so it is still remembered when it
// returns after a long idle. It must have its burst and no more.
func TestAKeyStillRememberedAfterIdlingHasNoMoreThanItsBurst(t *testing.T) {
	const burst = 3
	l := ratelimit.New(ratelimit.Limit{Burst: burst, Every: time.Second})
	start := time.Date(2030, 1, 1, 12, 0, 0, 0, time.UTC)
	at := func(d time.Duration) time.Time { return start.Add(d) }

	l.Allow("other", at(0))
	l.Allow("idle", at(2500*time.Millisecond))
	// A full refill takes three seconds, so this request clears the keys.
	// The idle key is 0.3 of a request short of its burst, and is kept.
	l.Allow("other", at(3200*time.Millisecond))
	if l.Len() != 2 {
		t.Fatalf("Len = %d, want both keys still remembered", l.Len())
	}

	back := at(6 * time.Second)
	for n := 1; n <= burst; n++ {
		if ok, _ := l.Allow("idle", back); !ok {
			t.Fatalf("request %d of the burst was refused", n)
		}
	}
	if ok, _ := l.Allow("idle", back); ok {
		t.Errorf("a request beyond the burst of %d was allowed", burst)
	}
}
