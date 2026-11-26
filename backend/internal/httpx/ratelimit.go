package httpx

import (
	"net/http"
	"sync"
	"time"
)

// RateLimiter is a token bucket per key (a client address, say): each key may
// make burst requests at once and earns them back at limit per window. It is
// in-memory, so with several API instances each enforces its own share.
type RateLimiter struct {
	mu      sync.Mutex
	rate    float64 // tokens earned per second
	burst   float64
	buckets map[string]*bucket
	maxKeys int
	now     func() time.Time
}

type bucket struct {
	tokens float64
	last   time.Time
}

// maxTrackedKeys bounds memory under a flood of distinct keys; past it, keys
// whose buckets have refilled are forgotten first.
const maxTrackedKeys = 50_000

// NewRateLimiter allows limit requests per window for each key, all of which
// may come at once.
func NewRateLimiter(limit int, window time.Duration) *RateLimiter {
	return &RateLimiter{
		rate:    float64(limit) / window.Seconds(),
		burst:   float64(limit),
		buckets: make(map[string]*bucket),
		maxKeys: maxTrackedKeys,
		now:     time.Now,
	}
}

// Allow spends one of key's requests, or reports how long until one is earned.
func (l *RateLimiter) Allow(key string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	b, ok := l.buckets[key]
	if !ok {
		if len(l.buckets) >= l.maxKeys {
			l.evict(now)
		}
		b = &bucket{tokens: l.burst, last: now}
		l.buckets[key] = b
	} else {
		b.tokens = min(l.burst, b.tokens+now.Sub(b.last).Seconds()*l.rate)
		b.last = now
	}

	if b.tokens >= 1 {
		b.tokens--
		return true, 0
	}
	wait := time.Duration((1 - b.tokens) / l.rate * float64(time.Second))
	return false, wait
}

// evict forgets keys whose buckets are full again, which are no different
// from new ones; if every key is still active, it forgets them all rather
// than grow without bound.
func (l *RateLimiter) evict(now time.Time) {
	for key, b := range l.buckets {
		if b.tokens+now.Sub(b.last).Seconds()*l.rate >= l.burst {
			delete(l.buckets, key)
		}
	}
	if len(l.buckets) >= l.maxKeys {
		clear(l.buckets)
	}
}

// Middleware answers 429, with Retry-After, once a key has used its requests.
func (l *RateLimiter) Middleware(key func(*http.Request) string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if ok, wait := l.Allow(key(r)); !ok {
				RetryAfter(w, wait)
				WriteError(w, http.StatusTooManyRequests, "too many requests; please try again later")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
