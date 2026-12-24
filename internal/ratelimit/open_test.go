package ratelimit_test

import (
	"fmt"
	"sync"
	"sync/atomic"
	"testing"

	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/ratelimit"
)

func acquireOpen(t *testing.T, l *ratelimit.OpenLimit, key string) func() {
	t.Helper()
	release, ok := l.Acquire(key)
	if !ok || release == nil {
		t.Fatalf("Acquire(%q) = release nil %v, ok %v, want a place", key, release == nil, ok)
	}
	return release
}

func refusedOpen(t *testing.T, l *ratelimit.OpenLimit, key string) {
	t.Helper()
	release, ok := l.Acquire(key)
	if ok || release != nil {
		t.Fatalf("Acquire(%q) = release nil %v, ok %v, want a refusal", key, release == nil, ok)
	}
}

func TestOpenLimitGivesEachKeyItsOwnPlaces(t *testing.T) {
	for _, most := range []int{1, 3} {
		l := ratelimit.NewOpenLimit(most)
		for _, key := range []string{"a", "b", ""} {
			for range most {
				acquireOpen(t, l, key)
			}
			refusedOpen(t, l, key)
		}
		if got := l.Len(); got != 3 {
			t.Errorf("most %d: Len = %d, want 3", most, got)
		}
	}
}

func TestOpenLimitReleasedPlacesAreReusedAndARefusalTakesNothing(t *testing.T) {
	l := ratelimit.NewOpenLimit(2)
	first := acquireOpen(t, l, "a")
	second := acquireOpen(t, l, "a")
	for range 5 {
		refusedOpen(t, l, "a")
	}
	// One release frees one place, however many were refused.
	first()
	third := acquireOpen(t, l, "a")
	refusedOpen(t, l, "a")
	second()
	third()
	if got := l.Len(); got != 0 {
		t.Errorf("Len = %d after every place was released, want 0", got)
	}
	acquireOpen(t, l, "a")
	acquireOpen(t, l, "a")
	refusedOpen(t, l, "a")
}

func TestOpenLimitForgetsAKeyThatHoldsNothing(t *testing.T) {
	l := ratelimit.NewOpenLimit(2)
	if got := l.Len(); got != 0 {
		t.Fatalf("Len = %d of a new limit, want 0", got)
	}
	a1 := acquireOpen(t, l, "a")
	a2 := acquireOpen(t, l, "a")
	b := acquireOpen(t, l, "b")
	for i, step := range []struct {
		release func()
		keys    int
	}{{a1, 2}, {b, 1}, {a2, 0}} {
		step.release()
		if got := l.Len(); got != step.keys {
			t.Errorf("after release %d: Len = %d, want %d", i+1, got, step.keys)
		}
	}
}

func TestNewOpenLimitPanicsBelowOne(t *testing.T) {
	for _, most := range []int{0, -1, -100} {
		t.Run(fmt.Sprint(most), func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Errorf("NewOpenLimit(%d) did not panic", most)
				}
			}()
			ratelimit.NewOpenLimit(most)
		})
	}
}

func TestOpenLimitUnderConcurrentUse(t *testing.T) {
	const most, callers = 7, 100
	l := ratelimit.NewOpenLimit(most)

	// All at once and none released: exactly the limit succeed.
	var wg sync.WaitGroup
	releases := make(chan func(), callers)
	start := make(chan struct{})
	for range callers {
		wg.Go(func() {
			<-start
			if release, ok := l.Acquire("a"); ok {
				releases <- release
			}
		})
	}
	close(start)
	wg.Wait()
	if got := len(releases); got != most {
		t.Fatalf("%d of %d concurrent callers got a place, want %d", got, callers, most)
	}
	close(releases)
	for release := range releases {
		wg.Go(release)
	}
	wg.Wait()
	if got := l.Len(); got != 0 {
		t.Fatalf("Len = %d after concurrent releases, want 0", got)
	}

	// Taking and releasing at once: never more than the limit are held.
	var held atomic.Int64
	for range callers {
		wg.Go(func() {
			for range 100 {
				release, ok := l.Acquire("b")
				if !ok {
					continue
				}
				if n := held.Add(1); n > most {
					t.Errorf("%d places held, the limit is %d", n, most)
				}
				_ = l.Len()
				held.Add(-1)
				release()
			}
		})
	}
	wg.Wait()
	if got := l.Len(); got != 0 {
		t.Errorf("Len = %d at the end, want 0", got)
	}
}

func TestOpenLimitMatchesACountOfWhatEachKeyHolds(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		most := rapid.IntRange(1, 4).Draw(t, "most")
		l := ratelimit.NewOpenLimit(most)
		held := map[string][]func(){}
		key := rapid.SampledFrom([]string{"", "a", "b", "c"})
		t.Repeat(map[string]func(*rapid.T){
			"acquire": func(t *rapid.T) {
				k := key.Draw(t, "key")
				release, ok := l.Acquire(k)
				if want := len(held[k]) < most; ok != want {
					t.Fatalf("Acquire(%q) ok = %v with %d of %d held", k, ok, len(held[k]), most)
				}
				if ok != (release != nil) {
					t.Fatalf("Acquire(%q): ok %v, release nil %v", k, ok, release == nil)
				}
				if ok {
					held[k] = append(held[k], release)
				}
			},
			"release": func(t *rapid.T) {
				k := key.Draw(t, "key")
				if len(held[k]) == 0 {
					t.Skip("the key holds nothing")
				}
				i := rapid.IntRange(0, len(held[k])-1).Draw(t, "which")
				held[k][i]()
				held[k] = append(held[k][:i], held[k][i+1:]...)
				if len(held[k]) == 0 {
					delete(held, k)
				}
			},
			"": func(t *rapid.T) {
				if got := l.Len(); got != len(held) {
					t.Fatalf("Len = %d, want %d keys holding something", got, len(held))
				}
			},
		})
	})
}
