package console

import (
	"errors"
	"strings"
	"testing"
)

func TestASealedValueComesBackAndDoesNotLookLikeItself(t *testing.T) {
	sealer, err := NewSealer([]byte("a key of this deployment's own"))
	if err != nil {
		t.Fatalf("NewSealer: %v", err)
	}
	if !sealer.Sealing() {
		t.Fatal("a sealer with a key is not sealing")
	}

	const value = "s3cret-token-from-the-erp"
	stored, err := sealer.Seal(value)
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}
	if strings.Contains(stored, value) {
		t.Fatalf("the stored form carries the value: %q", stored)
	}
	if !Sealed(stored) {
		t.Errorf("a sealed value does not say so: %q", stored)
	}

	opened, err := sealer.Open(stored)
	if err != nil || opened != value {
		t.Fatalf("Open: %q %v", opened, err)
	}

	// Sealing twice gives two different boxes: the nonce is not reused, so
	// two accounts with the same password do not look the same in a backup.
	again, err := sealer.Seal(value)
	if err != nil || again == stored {
		t.Errorf("the same value sealed twice is the same box")
	}
}

// Adding a key must not make a deployment's existing values unreadable: they
// were written before there was one and are still what the collector needs.
func TestAValueWrittenBeforeTheKeyIsStillReadable(t *testing.T) {
	sealer, err := NewSealer([]byte("a key"))
	if err != nil {
		t.Fatalf("NewSealer: %v", err)
	}
	opened, err := sealer.Open("plain-as-it-was-written")
	if err != nil || opened != "plain-as-it-was-written" {
		t.Fatalf("Open: %q %v", opened, err)
	}
}

// And the other direction is an error rather than a guess: a collector given
// a credential it cannot read would call the source without one and read the
// refusal as the source being down.
func TestASealedValueWithoutTheKeyIsAnError(t *testing.T) {
	sealer, _ := NewSealer([]byte("the right key"))
	stored, _ := sealer.Seal("s3cret")

	none, _ := NewSealer(nil)
	if none.Sealing() {
		t.Fatal("a sealer with no key claims to seal")
	}
	if _, err := none.Open(stored); !errors.Is(err, ErrNoKey) {
		t.Fatalf("opened without a key: %v", err)
	}
	// A value stored with no key is stored as it is, which is what every
	// deployment did before there was a key.
	if stored, err := none.Seal("s3cret"); err != nil || stored != "s3cret" {
		t.Errorf("Seal with no key: %q %v", stored, err)
	}

	wrong, _ := NewSealer([]byte("another key"))
	if _, err := wrong.Open(stored); err == nil {
		t.Error("the wrong key opened the box")
	}
}

// Changing a key is naming the old one beside the new one, running the
// reseal, and taking the old one out again. Without that, changing it makes
// every stored credential unreadable and somebody types them all in again.
func TestAKeyIsChangedByNamingTheOldOneWhileItIsRewritten(t *testing.T) {
	old, err := NewSealer([]byte("the key this deployment started with"))
	if err != nil {
		t.Fatalf("NewSealer: %v", err)
	}
	stored, err := old.Seal("s3cret-token")
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}

	// The new key alone cannot read it, which is the whole problem.
	alone, _ := NewSealer([]byte("the new key"))
	if _, err := alone.Open(stored); err == nil {
		t.Fatal("the new key opened a value it never sealed")
	}

	during, err := NewSealer([]byte("the new key"), []byte("the key this deployment started with"))
	if err != nil {
		t.Fatalf("NewSealer: %v", err)
	}
	value, current, err := during.OpenWith(stored)
	if err != nil || value != "s3cret-token" {
		t.Fatalf("OpenWith: %q %v", value, err)
	}
	if current {
		t.Error("a value sealed with the old key reads as sealed with the current one")
	}

	// Rewritten, it is the new key's, and the old one can go.
	rewritten, err := during.Seal(value)
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}
	value, current, err = during.OpenWith(rewritten)
	if err != nil || value != "s3cret-token" || !current {
		t.Fatalf("after rewriting: %q current=%v %v", value, current, err)
	}
	if _, err := alone.Open(rewritten); err != nil {
		t.Errorf("the new key alone cannot read what it sealed: %v", err)
	}
}

// A value written before there was any key reads as readable and not
// current, which is what puts it in the reseal's way.
func TestAPlainValueIsReadableAndNotCurrent(t *testing.T) {
	sealer, _ := NewSealer([]byte("a key"))
	value, current, err := sealer.OpenWith("plain")
	if err != nil || value != "plain" || current {
		t.Fatalf("OpenWith: %q current=%v %v", value, current, err)
	}
}
