// Package ratelimit counts attempts per key in fixed windows, in memory.
package ratelimit

import (
	"sync"
	"time"
)

// shortcut: in-memory and per process, so a restart forgets the counts and several backends would not share them;
// move to Postgres or Redis once the backend runs as more than one process.
type Limiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	now    func() time.Time
	hits   map[string]*bucket
	swept  time.Time
}

type bucket struct {
	start time.Time
	n     int
}

// New allows max attempts per key in each window.
func New(max int, window time.Duration, now func() time.Time) *Limiter {
	return &Limiter{max: max, window: window, now: now, hits: map[string]*bucket{}, swept: now()}
}

// Allow records one attempt for key. It reports whether the attempt is within the limit and, when it is not,
// how long until the key's window resets.
func (l *Limiter) Allow(key string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if now.Sub(l.swept) >= l.window { // drop finished windows so the map stays as small as the live keys
		for k, b := range l.hits {
			if now.Sub(b.start) >= l.window {
				delete(l.hits, k)
			}
		}
		l.swept = now
	}
	b := l.hits[key]
	if b == nil || now.Sub(b.start) >= l.window {
		b = &bucket{start: now}
		l.hits[key] = b
	}
	if b.n >= l.max {
		return false, b.start.Add(l.window).Sub(now)
	}
	b.n++
	return true, 0
}
