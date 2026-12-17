package node

import (
	"sync"
	"time"
)

// limiter is a small per-key token bucket.
type limiter struct {
	mu    sync.Mutex
	rate  float64 // tokens per second
	burst float64
	m     map[string]*bucket
}

type bucket struct {
	tokens float64
	last   time.Time
}

func newLimiter(perMinute, burst int) *limiter {
	return &limiter{rate: float64(perMinute) / 60, burst: float64(burst), m: map[string]*bucket{}}
}

func (l *limiter) allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := time.Now()

	b := l.m[key]

	if b == nil {
		if len(l.m) > 1024 { // bound memory
			l.m = map[string]*bucket{}
		}

		b = &bucket{tokens: l.burst, last: now}
		l.m[key] = b
	}

	b.tokens += now.Sub(b.last).Seconds() * l.rate

	if b.tokens > l.burst {
		b.tokens = l.burst
	}

	b.last = now

	if b.tokens < 1 {
		return false
	}

	b.tokens--

	return true
}
