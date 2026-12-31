package console

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
)

// sealed marks a value this deployment has encrypted, and says with what.
// A stored value without it is one written before there was a key, and is
// read as it stands.
const sealed = "enc:1:"

// ErrNoKey is returned when a stored value is encrypted and this process has
// no key to open it. It is not a value that can be guessed at or skipped: a
// collector that ran without the credential would call the source without
// one and read the refusal as the source being down.
var ErrNoKey = errors.New("this value is encrypted and no secret key is set")

// Sealer encrypts the values a configuration names, so that a copy of the
// database is not a copy of the customer's credentials. Its key is the
// deployment's own, kept where the database connection string is kept and
// not in the database.
//
// A deployment with no key stores values as they are given, which is what
// every deployment did before there was one. That is a deliberate default:
// turning this on must not stop a running system whose operator has not been
// told to add a key yet.
type Sealer struct {
	aead cipher.AEAD
	// previous are keys this deployment used before the current one. They
	// open what they sealed and never seal anything: a key is changed by
	// naming the old one here and running the reseal, and the old one is
	// taken out of the settings once that has run.
	previous []cipher.AEAD
}

// NewSealer returns a sealer for the key given, or one that stores values as
// they are when the key is empty. Keys this deployment used before are given
// after it, and are only ever used to open.
func NewSealer(key []byte, previous ...[]byte) (*Sealer, error) {
	if len(key) == 0 && len(previous) == 0 {
		return &Sealer{}, nil
	}
	sealer := &Sealer{}
	if len(key) > 0 {
		aead, err := aeadFor(key)
		if err != nil {
			return nil, err
		}
		sealer.aead = aead
	}
	for _, old := range previous {
		if len(old) == 0 {
			continue
		}
		aead, err := aeadFor(old)
		if err != nil {
			return nil, fmt.Errorf("previous %w", err)
		}
		sealer.previous = append(sealer.previous, aead)
	}
	return sealer, nil
}

func aeadFor(key []byte) (cipher.AEAD, error) {
	// Hashed to the length the cipher wants, so that a key is a passphrase
	// somebody can choose the length of rather than exactly thirty-two bytes.
	sum := sha256.Sum256(key)
	block, err := aes.NewCipher(sum[:])
	if err != nil {
		return nil, fmt.Errorf("secret key: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("secret key: %w", err)
	}
	return aead, nil
}

// Sealing reports whether values written through this sealer are encrypted.
func (s *Sealer) Sealing() bool { return s != nil && s.aead != nil }

// Seal returns what to store for a value.
func (s *Sealer) Seal(value string) (string, error) {
	if !s.Sealing() {
		return value, nil
	}
	nonce := make([]byte, s.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", fmt.Errorf("seal: %w", err)
	}
	box := s.aead.Seal(nonce, nonce, []byte(value), nil)
	return sealed + base64.StdEncoding.EncodeToString(box), nil
}

// Open returns the value a stored one stands for. A value written before
// there was a key is returned as it stands, so that adding a key does not
// make a deployment's existing secrets unreadable; one written with a key
// this process does not have is an error rather than a guess.
func (s *Sealer) Open(stored string) (string, error) {
	value, _, err := s.OpenWith(stored)
	return value, err
}

// OpenWith is Open, and says whether what opened it was the key this
// deployment seals with now. False means the value is readable but stored
// under a key that is on its way out — what the reseal rewrites, and what
// the console says needs rewriting while the old key is still configured.
func (s *Sealer) OpenWith(stored string) (value string, current bool, err error) {
	if !strings.HasPrefix(stored, sealed) {
		// Plain, from before this deployment had a key. Readable, and not
		// what it should stay as.
		return stored, false, nil
	}
	if s.aead == nil && len(s.previous) == 0 {
		return "", false, ErrNoKey
	}
	box, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(stored, sealed))
	if err != nil {
		return "", false, fmt.Errorf("open: %w", err)
	}

	keys := make([]cipher.AEAD, 0, len(s.previous)+1)
	if s.aead != nil {
		keys = append(keys, s.aead)
	}
	keys = append(keys, s.previous...)
	for i, key := range keys {
		if len(box) < key.NonceSize() {
			return "", false, errors.New("open: the stored value is too short to have been sealed")
		}
		nonce, body := box[:key.NonceSize()], box[key.NonceSize():]
		opened, err := key.Open(nil, nonce, body, nil)
		if err != nil {
			continue
		}
		return string(opened), i == 0 && s.aead != nil, nil
	}
	// None of the keys this process has opened it: either the value was
	// sealed with a key nobody named here, or the row has been edited.
	// Neither is something to recover from.
	return "", false, errors.New("open: no configured key opens this value")
}

// Sealed reports whether a stored value is encrypted, which is what the
// console says about it without reading it.
func Sealed(stored string) bool { return strings.HasPrefix(stored, sealed) }
