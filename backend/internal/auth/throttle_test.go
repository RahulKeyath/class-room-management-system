package auth

import (
	"testing"
	"time"
)

func TestLoginThrottle(t *testing.T) {
	now := time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)
	th := NewLoginThrottle()
	th.now = func() time.Time { return now }
	const email = "e.vance@northgate.edu"

	for i := 0; i < freeFailures-1; i++ {
		th.Fail(email)
	}
	if w := th.Wait(email); w != 0 {
		t.Fatalf("below the free failures: wait %v", w)
	}
	th.Fail(email)
	if w := th.Wait(email); w != baseLockout {
		t.Fatalf("at the free failures: wait %v, want %v", w, baseLockout)
	}
	// Each further failure doubles the wait, up to the cap
	th.Fail(email)
	if w := th.Wait(email); w != 2*baseLockout {
		t.Fatalf("one more: wait %v, want %v", w, 2*baseLockout)
	}
	for i := 0; i < 20; i++ {
		th.Fail(email)
	}
	if w := th.Wait(email); w != maxLockout {
		t.Fatalf("many failures: wait %v, want cap %v", w, maxLockout)
	}
	// Other accounts are unaffected
	if w := th.Wait("someone@else.edu"); w != 0 {
		t.Fatalf("other account waits %v", w)
	}
	// The lockout passes, and old failures are forgotten
	now = now.Add(failureWindow + time.Second)
	if w := th.Wait(email); w != 0 {
		t.Fatalf("after the window: wait %v", w)
	}
	th.Fail(email)
	if w := th.Wait(email); w != 0 {
		t.Fatalf("a fresh failure after the window: wait %v", w)
	}
	// A success clears the record
	for i := 0; i < freeFailures; i++ {
		th.Fail(email)
	}
	th.Succeed(email)
	if w := th.Wait(email); w != 0 {
		t.Fatalf("after success: wait %v", w)
	}
}

func TestThrottleKeysAreScopedToTheInstitution(t *testing.T) {
	th := NewLoginThrottle()
	const email = "student@gmail.com"
	if a, b := throttleKey(1, email), throttleKey(2, email); a == b {
		t.Fatalf("one key %q for two institutions", a)
	}
	// Locking the email out at one institution leaves its account at another alone
	for i := 0; i < freeFailures+3; i++ {
		th.Fail(throttleKey(2, email))
	}
	if w := th.Wait(throttleKey(2, email)); w == 0 {
		t.Fatal("institution 2 is not throttled")
	}
	if w := th.Wait(throttleKey(1, email)); w != 0 {
		t.Fatalf("institution 1 waits %v for failures at institution 2", w)
	}
}
