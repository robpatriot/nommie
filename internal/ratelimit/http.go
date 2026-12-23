package ratelimit

import (
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// ignoredLogInterval is the least time between two reports of a forwarding
// header that was ignored, so that a caller who forges one cannot fill the
// logs.
const ignoredLogInterval = time.Minute

// ByAddress limits requests by the caller's network address. Nothing has to
// be looked up to count a request, so a refused one costs nothing more.
type ByAddress struct {
	log     *slog.Logger
	limiter *Limiter
	proxies Proxies

	mu sync.Mutex
	// reported is when an ignored forwarding header was last logged.
	reported time.Time
}

// NewByAddress returns a limiter of requests by address.
func NewByAddress(log *slog.Logger, limit Limit, proxies Proxies) *ByAddress {
	return &ByAddress{log: log, limiter: New(limit), proxies: proxies}
}

// unreadableKey is what a request is counted under when the address of its
// connection cannot be read.
const unreadableKey = "unreadable"

// Check counts the request against its caller's address and reports whether
// it is within the limit. When it is not, wait is how long until the next
// request would be. key is what the address is counted under. It is personal
// data: never log it.
func (b *ByAddress) Check(r *http.Request) (key string, ok bool, wait time.Duration) {
	now := time.Now()
	key = unreadableKey
	addr, ignored, err := b.proxies.ClientAddr(r.RemoteAddr, r.Header.Values(ForwardedHeader))
	switch {
	case err != nil:
		// The HTTP server always supplies an address that can be read, so
		// this is a fault. Such requests share one count. The error is not
		// logged: it quotes the address.
		b.log.ErrorContext(r.Context(), "the address of a connection could not be read; counting the request with all such")
	default:
		key = AddressKey(addr)
		if ignored {
			b.reportIgnored(r, now)
		}
	}
	ok, wait = b.limiter.Allow(key, now)
	return key, ok, wait
}

// Middleware answers 429 with a Retry-After header, in whole seconds, to a
// caller over the limit, and passes every other request to next.
func (b *ByAddress) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok, wait := b.Check(r); !ok {
			w.Header().Set("Retry-After", strconv.Itoa(RetryAfterSeconds(wait)))
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// reportIgnored logs that a request named whom it was forwarded for and was
// not believed. The line never holds an address: the caller's is personal
// data.
func (b *ByAddress) reportIgnored(r *http.Request, now time.Time) {
	b.mu.Lock()
	due := now.Sub(b.reported) >= ignoredLogInterval
	if due {
		b.reported = now
	}
	b.mu.Unlock()
	if !due {
		return
	}
	b.log.ErrorContext(r.Context(),
		"a request came through a proxy that is not trusted, so the limit counts the proxy and not the caller; "+
			"if a proxy stands in front of this server, name its address in TRUSTED_PROXIES",
	)
}

// RetryAfterSeconds returns a wait as the whole seconds a caller is told:
// rounded up, and at least one.
func RetryAfterSeconds(wait time.Duration) int {
	return max(1, int(math.Ceil(wait.Seconds())))
}
