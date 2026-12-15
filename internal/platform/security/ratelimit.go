// Package security provides rate limiting for login and other
// sensitive endpoints.
//
// v1.1 decision: the limiter state lives in process memory. This is
// valid for the single-replica Personal Edition deployment and is a
// documented known limitation (plan §12.4) — multi-replica deployments
// need a shared store.
package security

import (
	"net/http"
	"strings"
	"sync"
	"time"
)

// RateLimiter is a fixed-window counter keyed by arbitrary strings
// (e.g. "login:<username>:<ip>"). Zero value is not usable; use New.
type RateLimiter struct {
	window time.Duration
	max    int

	mu       sync.Mutex
	counters map[string]*counter
}

type counter struct {
	count    int
	windowAt time.Time
}

// NewRateLimiter allows max events per window per key.
func NewRateLimiter(maxEvents int, window time.Duration) *RateLimiter {
	return &RateLimiter{
		window:   window,
		max:      maxEvents,
		counters: make(map[string]*counter),
	}
}

// Allow reports whether the event for key is allowed. Each call counts.
func (rl *RateLimiter) Allow(key string) bool {
	now := time.Now()

	rl.mu.Lock()
	defer rl.mu.Unlock()

	c, ok := rl.counters[key]
	if !ok || now.Sub(c.windowAt) >= rl.window {
		// New window. Opportunistically evict stale entries so the map
		// cannot grow without bound under key churn.
		if len(rl.counters) > 10_000 {
			rl.evictLocked(now)
		}
		rl.counters[key] = &counter{count: 1, windowAt: now}
		return true
	}
	c.count++
	return c.count <= rl.max
}

// evictLocked drops counters whose window has fully elapsed. Callers
// must hold the mutex.
func (rl *RateLimiter) evictLocked(now time.Time) {
	for k, c := range rl.counters {
		if now.Sub(c.windowAt) >= 2*rl.window {
			delete(rl.counters, k)
		}
	}
}

// ClientIP extracts the client IP for rate limit keys. It deliberately
// reads only RemoteAddr — X-Forwarded-For is client-controlled and must
// not influence rate-limit keys (see httpserver.Router).
func ClientIP(r *http.Request) string {
	if host := r.RemoteAddr; host != "" {
		if idx := strings.LastIndex(host, ":"); idx > 0 {
			return host[:idx]
		}
		return host
	}
	return "unknown"
}
