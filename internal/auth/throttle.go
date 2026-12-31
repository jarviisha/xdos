package auth

import (
	"sync"
	"time"
)

// How many wrong passwords in a row are given before the caller is made to
// wait, and how long each further failure costs. Checking a password is
// deliberately expensive, which already bounds guessing to a few a second;
// what this stops is the patient version of the same attack, run overnight
// against one account.
//
// What is counted is a name at an address, never a name on its own. Locking
// the name alone would hand anybody who knows it a way to keep the
// administrator out of their own console for as long as they cared to keep
// guessing, which is a worse door than the one it closes.
const (
	attemptsBeforeLock = 5
	// An address is held to a looser count, because one address is a whole
	// office and several people mistype on a Monday.
	attemptsBeforeAddressLock = 20

	firstLock   = time.Minute
	longestLock = 15 * time.Minute

	// How long a run of failures is remembered. Somebody who got it wrong
	// twice this morning starts fresh this afternoon.
	attemptMemory = time.Hour
)

// Attempts counts failed sign-ins and says who has to wait. It is held in
// memory: a restart forgets it, and a restart is not something whoever is
// guessing can cause.
type Attempts struct {
	mu     sync.Mutex
	failed map[string]*run
	// now is the clock, replaced in tests.
	now func() time.Time
}

type run struct {
	count int
	seen  time.Time
	until time.Time
}

// NewAttempts returns a counter with nothing remembered.
func NewAttempts() *Attempts {
	return &Attempts{failed: map[string]*run{}, now: time.Now}
}

// Allow says whether this name at this address may try again, and how long
// is left if not.
func (a *Attempts) Allow(name, address string) (bool, time.Duration) {
	if a == nil {
		return true, 0
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.now()
	for _, key := range keys(name, address) {
		state := a.failed[key]
		if state == nil {
			continue
		}
		if now.Sub(state.seen) > attemptMemory {
			delete(a.failed, key)
			continue
		}
		if now.Before(state.until) {
			return false, state.until.Sub(now)
		}
	}
	return true, 0
}

// Failed records a wrong password, and locks the name once there have been
// enough of them in a row. It reports the wait it has just imposed, and zero
// when this attempt did not impose one: the caller records the lock where it
// happens rather than on every attempt that is turned away afterwards.
func (a *Attempts) Failed(name, address string) time.Duration {
	if a == nil {
		return 0
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.now()
	a.sweep(now)

	var locked time.Duration
	for i, key := range keys(name, address) {
		if key == "" {
			continue
		}
		state := a.failed[key]
		if state == nil || now.Sub(state.seen) > attemptMemory {
			state = &run{}
			a.failed[key] = state
		}
		state.count++
		state.seen = now

		allowed := attemptsBeforeLock
		if i == 1 {
			allowed = attemptsBeforeAddressLock
		}
		if state.count >= allowed {
			was := state.until
			state.until = now.Add(lockFor(state.count - allowed))
			if now.After(was) && state.until.Sub(now) > locked {
				locked = state.until.Sub(now)
			}
		}
	}
	return locked
}

// Succeeded forgets the failures against a name and the address it came
// from: whoever it is has the password.
func (a *Attempts) Succeeded(name, address string) {
	if a == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, key := range keys(name, address) {
		delete(a.failed, key)
	}
}

// lockFor doubles the wait with every failure past the threshold, up to a
// quarter of an hour. Long enough to make guessing pointless, short enough
// that somebody who mistyped their own password is not locked out of their
// own deployment for the afternoon.
func lockFor(over int) time.Duration {
	wait := firstLock
	for i := 0; i < over && wait < longestLock; i++ {
		wait *= 2
	}
	if wait > longestLock {
		wait = longestLock
	}
	return wait
}

// keys is the name at the address, and the address by itself. The first is
// what an ordinary run of wrong passwords looks like; the second is one
// machine working through names. A name with no address recorded is counted
// on its own — an edge that reports no address leaves nothing else to tell
// two callers apart.
func keys(name, address string) [2]string {
	var out [2]string
	switch {
	case name != "" && address != "":
		out[0] = "at:" + address + "\x00" + name
	case name != "":
		out[0] = "name:" + name
	}
	if address != "" {
		out[1] = "addr:" + address
	}
	return out
}

// sweep drops what is old enough to be forgotten, so that a run of attempts
// against invented names cannot grow this map without bound.
func (a *Attempts) sweep(now time.Time) {
	if len(a.failed) < 1024 {
		return
	}
	for key, state := range a.failed {
		if now.Sub(state.seen) > attemptMemory && now.After(state.until) {
			delete(a.failed, key)
		}
	}
}
