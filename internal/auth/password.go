package auth

import (
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
)

// Password hashing parameters. The iteration count is the cost of one login
// and the cost of one guess, so it is deliberately high: it is the only thing
// standing between a stolen table and the passwords in it.
const (
	hashScheme     = "pbkdf2_sha256"
	hashIterations = 600_000
	hashKeyLength  = 32
	hashSaltLength = 16
)

// MinPasswordLength applies to passwords chosen by a person. Generated ones
// are far longer.
const MinPasswordLength = 12

// GeneratePassword returns a password with enough entropy that the iteration
// count above is not what protects it.
func GeneratePassword() string { return rand.Text() }

// HashPassword derives a verifier for storage. The result carries its own
// parameters, so raising the iteration count later does not invalidate hashes
// written before the change.
func HashPassword(password string) (string, error) {
	if len(password) < MinPasswordLength {
		return "", fmt.Errorf("password is %d characters, need at least %d", len(password), MinPasswordLength)
	}
	salt := make([]byte, hashSaltLength)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key, err := pbkdf2.Key(sha256.New, password, salt, hashIterations, hashKeyLength)
	if err != nil {
		return "", err
	}
	return strings.Join([]string{
		hashScheme,
		strconv.Itoa(hashIterations),
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key),
	}, "$"), nil
}

// VerifyPassword reports whether password produces the stored verifier. A
// stored value it cannot parse is a failure, never a pass.
func VerifyPassword(encoded, password string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 4 || parts[0] != hashScheme {
		return false
	}
	iterations, err := strconv.Atoi(parts[1])
	if err != nil || iterations < 1 {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[2])
	if err != nil {
		return false
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[3])
	if err != nil {
		return false
	}
	got, err := pbkdf2.Key(sha256.New, password, salt, iterations, len(want))
	if err != nil {
		return false
	}
	return hmac.Equal(got, want)
}

// decoyHash is verified against when no such user exists, so that a wrong
// name and a wrong password take the same time to refuse. Without it, the
// response time answers "does this account exist" for anyone who asks.
var decoyHash = sync.OnceValue(func() string {
	encoded, err := HashPassword(GeneratePassword())
	if err != nil {
		// Only reachable if the platform's randomness fails, in which case
		// nothing else here is trustworthy either.
		panic(errors.New("cannot derive a password hash"))
	}
	return encoded
})
