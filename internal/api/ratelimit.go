package api

import (
	"sync"
	"time"

	"golang.org/x/time/rate"
)

// ipLimiters is the token bucket behind Config.RateLimitRPS: ONE bucket per
// client address, refilled at RPS with a burst of Burst. A single global
// bucket (the previous shape) lets one noisy client spend the whole server's
// budget and lock everyone else out — the config already documents the limit
// as per-IP, so the implementation matches it.
//
// The map is bounded: buckets idle for longer than bucketTTL are dropped on
// the next allow (at most once a minute), so an address scan cannot grow it
// without bound.
type ipLimiters struct {
	mu      sync.Mutex
	buckets map[string]*bucket
	rps     rate.Limit
	burst   int
	lastGC  time.Time
}

// bucket is one client's limiter plus the time it was last used (for GC).
type bucket struct {
	limiter *rate.Limiter
	seen    time.Time
}

// bucketTTL is how long an unused per-IP bucket is kept in memory.
const bucketTTL = 10 * time.Minute

// gcInterval is the minimum spacing between two sweeps of expired buckets.
const gcInterval = time.Minute

func newIPLimiters(rps float64, burst int) *ipLimiters {
	return &ipLimiters{
		buckets: make(map[string]*bucket),
		rps:     rate.Limit(rps),
		burst:   burst,
	}
}

// allow reports whether the client at ip may proceed. It is called from the
// rateLimit middleware, which is single-threaded per request; the mutex only
// guards the bucket map itself.
func (l *ipLimiters) allow(ip string) bool {
	now := time.Now()

	l.mu.Lock()
	defer l.mu.Unlock()

	if now.Sub(l.lastGC) >= gcInterval {
		for key, b := range l.buckets {
			if now.Sub(b.seen) >= bucketTTL {
				delete(l.buckets, key)
			}
		}
		l.lastGC = now
	}

	b, ok := l.buckets[ip]
	if !ok {
		b = &bucket{limiter: rate.NewLimiter(l.rps, l.burst)}
		l.buckets[ip] = b
	}
	b.seen = now
	return b.limiter.Allow()
}
