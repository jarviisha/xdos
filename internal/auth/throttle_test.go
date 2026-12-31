package auth

import (
	"testing"
	"time"
)

func TestANameIsMadeToWaitAfterEnoughWrongPasswords(t *testing.T) {
	attempts := NewAttempts()
	now := time.Now()
	attempts.now = func() time.Time { return now }

	for i := 0; i < attemptsBeforeLock-1; i++ {
		attempts.Failed("root", "10.0.0.1")
		if ok, _ := attempts.Allow("root", "10.0.0.1"); !ok {
			t.Fatalf("locked after %d attempts, before the threshold", i+1)
		}
	}

	attempts.Failed("root", "10.0.0.1")
	ok, wait := attempts.Allow("root", "10.0.0.1")
	if ok || wait <= 0 {
		t.Fatalf("not locked at the threshold: ok=%v wait=%s", ok, wait)
	}

	// Another name from the same address is not locked: the address is held
	// to a much looser count, so one person guessing does not shut out the
	// office they are sitting in.
	if ok, _ := attempts.Allow("someone-else", "10.0.0.1"); !ok {
		t.Errorf("another name at the same address is locked")
	}

	// And the same name from somewhere else is not locked either, which is
	// the point: guessing at an account must not be a way to keep its owner
	// out of their own console.
	if ok, _ := attempts.Allow("root", "10.0.0.2"); !ok {
		t.Errorf("the account is locked out of its own console by somebody else's guessing")
	}

	// The wait ends.
	now = now.Add(wait + time.Second)
	if ok, _ := attempts.Allow("root", "10.0.0.1"); !ok {
		t.Errorf("still locked after the wait")
	}

	// And the right password forgets the run entirely.
	attempts.Failed("root", "10.0.0.1")
	attempts.Succeeded("root", "10.0.0.1")
	for i := 0; i < attemptsBeforeLock-1; i++ {
		attempts.Failed("root", "10.0.0.1")
	}
	if ok, _ := attempts.Allow("root", "10.0.0.1"); !ok {
		t.Errorf("the count was not cleared by a successful sign-in")
	}
}

func TestAnAddressIsLockedOnlyAfterManyMoreAttempts(t *testing.T) {
	attempts := NewAttempts()
	now := time.Now()
	attempts.now = func() time.Time { return now }

	// Every attempt under a different name, so nothing but the address
	// accumulates.
	for i := 0; i < attemptsBeforeAddressLock; i++ {
		attempts.Failed(string(rune('a'+i))+"-name", "10.0.0.9")
	}
	if ok, _ := attempts.Allow("fresh-name", "10.0.0.9"); ok {
		t.Errorf("the address was never locked")
	}
	if ok, _ := attempts.Allow("fresh-name", "10.0.0.8"); !ok {
		t.Errorf("another address was locked with it")
	}
}

func TestAnAttemptWithNoAddressIsStillCounted(t *testing.T) {
	attempts := NewAttempts()
	for i := 0; i < attemptsBeforeLock; i++ {
		attempts.Failed("root", "")
	}
	if ok, _ := attempts.Allow("root", ""); ok {
		t.Errorf("a name is not counted when the edge reports no address")
	}
}
