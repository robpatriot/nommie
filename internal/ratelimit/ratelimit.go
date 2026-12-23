// Package ratelimit refuses callers that make requests too fast or hold too
// many things open at once. Its
// counters are in memory, so each server process counts for itself: the
// limit stops abuse and runaway clients and does not meter exactly.
package ratelimit

import (
	"math"
	"sync"
	"time"
)

// A Limit allows Burst requests at once and one more every Every after
// that. A caller that stays idle regains its burst, and never more.
type Limit struct {
	Burst int
	Every time.Duration
}

// A Limiter applies one limit to each key separately. It is safe for use by
// several goroutines.
type Limiter struct {
	limit Limit

	mu sync.Mutex
	// buckets holds only the keys that have used part of their burst. A key
	// with no bucket has all of it.
	buckets map[string]bucket
	// swept is when buckets was last cleared of the keys that have their
	// whole burst back.
	swept time.Time
}

// A bucket is what a key had left at an instant.
type bucket struct {
	tokens float64
	at     time.Time
}

// New returns a limiter. It panics on a limit that would allow nothing or
// everything: a burst below one, or no time between requests.
func New(limit Limit) *Limiter {
	if limit.Burst < 1 || limit.Every <= 0 {
		panic("ratelimit: a limit needs a burst of at least one and a positive interval")
	}
	return &Limiter{limit: limit, buckets: make(map[string]bucket)}
}

// Allow reports whether the key may make a request at now, and counts it if
// so. When it may not, wait is how long until it may.
func (l *Limiter) Allow(key string, now time.Time) (ok bool, wait time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.sweep(now)

	tokens := float64(l.limit.Burst)
	if b, found := l.buckets[key]; found {
		tokens = l.refilled(b, now)
		// A clock that steps back must not lose what the key had.
		if now.Before(b.at) {
			now = b.at
		}
	}
	if tokens < 1 {
		l.buckets[key] = bucket{tokens: tokens, at: now}
		// Rounded up, so that a refusal never reports no wait at all.
		return false, time.Duration(math.Ceil((1 - tokens) * float64(l.limit.Every)))
	}
	l.buckets[key] = bucket{tokens: tokens - 1, at: now}
	return true, 0
}

// refilled returns what a bucket holds at now.
func (l *Limiter) refilled(b bucket, now time.Time) float64 {
	elapsed := now.Sub(b.at)
	if elapsed <= 0 {
		return b.tokens
	}
	return min(float64(l.limit.Burst), b.tokens+float64(elapsed)/float64(l.limit.Every))
}

// sweep forgets the keys that have their whole burst back, so that memory
// does not grow with every caller ever seen. It runs once in the time an
// empty bucket takes to fill.
func (l *Limiter) sweep(now time.Time) {
	if now.Sub(l.swept) < time.Duration(l.limit.Burst)*l.limit.Every {
		return
	}
	l.swept = now
	for key, b := range l.buckets {
		if l.refilled(b, now) >= float64(l.limit.Burst) {
			delete(l.buckets, key)
		}
	}
}

// Len returns how many keys the limiter holds a count for. A key that has
// its whole burst back is forgotten in time.
func (l *Limiter) Len() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.buckets)
}
