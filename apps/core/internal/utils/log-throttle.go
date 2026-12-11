package utils

import (
	"sync"
	"time"
)

const maxThrottleKeys = 256

// LogThrottle de-duplicates repeated log events. The first event for a key is
// always allowed; later ones inside the interval are counted and dropped; the
// first one after the interval is allowed together with the dropped count, so one
// summary line per interval replaces a flood (for example a full disk failing
// every report write).
type LogThrottle struct {
	interval time.Duration
	now      func() time.Time
	mu       sync.Mutex
	entries  map[string]*throttleEntry
}

type throttleEntry struct {
	last       time.Time
	suppressed int
}

// NewLogThrottle allows one event per key per interval.
func NewLogThrottle(interval time.Duration) *LogThrottle {
	return &LogThrottle{interval: interval, now: time.Now, entries: map[string]*throttleEntry{}}
}

// Allow reports whether to log the event for key, and how many were dropped since the last logged one.
func (t *LogThrottle) Allow(key string) (bool, int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.now()
	e, ok := t.entries[key]
	if !ok {
		if len(t.entries) >= maxThrottleKeys {
			t.entries = map[string]*throttleEntry{} // bound memory on unbounded key spaces
		}
		t.entries[key] = &throttleEntry{last: now}
		return true, 0
	}
	if now.Sub(e.last) < t.interval {
		e.suppressed++
		return false, 0
	}
	n := e.suppressed
	e.last, e.suppressed = now, 0
	return true, n
}

var errorThrottle = NewLogThrottle(time.Minute)

// ErrorEvery logs an error like Error, but repeated events with the same key are
// limited to one line per minute carrying a "suppressed" count. The first
// occurrence is always logged.
func (l *Logger) ErrorEvery(key, msg string, args ...any) {
	ok, n := errorThrottle.Allow(key)
	if !ok {
		return
	}
	if n > 0 {
		args = append(args, "suppressed", n)
	}
	l.Logger.Error(msg, args...)
}
