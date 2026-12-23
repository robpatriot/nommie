package ratelimit

import "sync"

// An OpenLimit limits how many things each key may hold open at once. It is
// safe for use by several goroutines.
type OpenLimit struct {
	most int

	mu sync.Mutex
	// held is how many each key holds. A key that holds none is absent, so
	// memory does not grow with every caller ever seen.
	held map[string]int
}

// NewOpenLimit returns a limit of most for each key. It panics on one that
// would allow nothing.
func NewOpenLimit(most int) *OpenLimit {
	if most < 1 {
		panic("ratelimit: a limit on what is open must allow at least one")
	}
	return &OpenLimit{most: most, held: make(map[string]int)}
}

// Acquire takes a place for the key and reports whether there was one. When
// there was, the caller must call release exactly once, when what it opened
// has ended. When there was not, release is nil and nothing was taken.
func (l *OpenLimit) Acquire(key string) (release func(), ok bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.held[key] >= l.most {
		return nil, false
	}
	l.held[key]++
	return func() { l.release(key) }, true
}

func (l *OpenLimit) release(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.held[key]--
	if l.held[key] == 0 {
		delete(l.held, key)
	}
}

// Len returns how many keys hold something open.
func (l *OpenLimit) Len() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.held)
}
