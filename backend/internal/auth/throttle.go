package auth

import (
	"sync"
	"time"
)

// Repeated failed sign-ins to one account slow down: after freeFailures
// within failureWindow, each further attempt waits twice as long as the
// last, from baseLockout up to maxLockout. A success clears the account's
// record. The cap keeps someone who knows a colleague's email from locking
// them out for long.
const (
	freeFailures  = 5
	failureWindow = 15 * time.Minute
	baseLockout   = 30 * time.Second
	maxLockout    = 15 * time.Minute
	maxThrottled  = 50_000
)

type failureRecord struct {
	count int
	last  time.Time
}

// LoginThrottle tracks failed sign-ins per account key (see throttleKey), in memory.
type LoginThrottle struct {
	mu       sync.Mutex
	failures map[string]failureRecord
	now      func() time.Time
}

// NewLoginThrottle creates an empty throttle.
func NewLoginThrottle() *LoginThrottle {
	return &LoginThrottle{failures: make(map[string]failureRecord), now: time.Now}
}

// Wait returns how long sign-ins to the account must wait, or zero.
func (t *LoginThrottle) Wait(key string) time.Duration {
	t.mu.Lock()
	defer t.mu.Unlock()
	rec, ok := t.failures[key]
	if !ok {
		return 0
	}
	now := t.now()
	if now.Sub(rec.last) > failureWindow {
		delete(t.failures, key)
		return 0
	}
	if rec.count < freeFailures {
		return 0
	}
	lockout := baseLockout << min(rec.count-freeFailures, 10)
	if lockout > maxLockout {
		lockout = maxLockout
	}
	if until := rec.last.Add(lockout); now.Before(until) {
		return until.Sub(now)
	}
	return 0
}

// Fail records a failed sign-in to the account.
func (t *LoginThrottle) Fail(key string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.now()
	if len(t.failures) >= maxThrottled {
		for key, rec := range t.failures {
			if now.Sub(rec.last) > failureWindow {
				delete(t.failures, key)
			}
		}
		if len(t.failures) >= maxThrottled {
			clear(t.failures)
		}
	}
	rec := t.failures[key]
	if now.Sub(rec.last) > failureWindow {
		rec.count = 0
	}
	rec.count++
	rec.last = now
	t.failures[key] = rec
}

// Succeed clears the account's failures.
func (t *LoginThrottle) Succeed(key string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.failures, key)
}
