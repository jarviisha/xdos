// Package auth issues the two credentials this system uses: a long-lived
// session cookie signed with hmac, and a short-lived token for the semantic
// layer. They are deliberately different formats — the token format is
// dictated by what the semantic layer accepts, and nothing else needs it.
package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// CookieName is the session cookie. It is the long-lived credential: it never
// leaves the browser's cookie jar, and script cannot read it.
const CookieName = "xdos_session"

// MinKeySize is the shortest signing key accepted. A short key is the kind of
// misconfiguration that works perfectly until someone tries to forge a cookie.
const MinKeySize = 32

// fieldSeparator joins the signed fields. Values containing it are refused at
// issue time rather than producing a payload that parses back into something
// else.
const fieldSeparator = "|"

// ErrInvalidSession covers every rejection reason. Callers get one answer —
// no session — because telling a client which part failed only helps someone
// probing the format.
var ErrInvalidSession = errors.New("invalid session")

// Session is what the signed cookie carries.
type Session struct {
	UserID      string
	BranchScope string
	// Role is what the account may do: RoleAdmin or RoleReader. Signed like
	// the scope, and like the scope followed from the stored account on
	// every request.
	Role      string
	ExpiresAt time.Time
	// IssuedAt is when the cookie was signed. A password change ends every
	// session issued before it, and this is how a request tells which side
	// of the change its cookie is on. Zero at issue means now.
	IssuedAt time.Time
}

// Signer signs and verifies session cookies.
type Signer struct {
	key []byte
}

// NewSigner refuses a key too short to be worth signing with. The key differs
// per deployment: sharing one would let a cookie minted for one deployment
// open another's data.
func NewSigner(key []byte) (*Signer, error) {
	if len(key) < MinKeySize {
		return nil, fmt.Errorf("session key is %d bytes, need at least %d", len(key), MinKeySize)
	}
	return &Signer{key: append([]byte(nil), key...)}, nil
}

// Issue returns the signed cookie value.
//
// The expiry is inside the signature rather than left to the cookie's Max-Age:
// a client can edit Max-Age, and cannot edit what has been signed.
func (s *Signer) Issue(sess Session) (string, error) {
	if sess.UserID == "" {
		return "", errors.New("session has no user")
	}
	if sess.BranchScope == "" {
		return "", errors.New("session has no scope: an unscoped session would widen access rather than narrow it")
	}
	if sess.ExpiresAt.IsZero() {
		return "", errors.New("session has no expiry")
	}
	if sess.Role != RoleAdmin && sess.Role != RoleReader {
		return "", fmt.Errorf("session role %q is not %s or %s", sess.Role, RoleAdmin, RoleReader)
	}
	for _, field := range []string{sess.UserID, sess.BranchScope} {
		if strings.Contains(field, fieldSeparator) {
			return "", fmt.Errorf("session field %q contains %q", field, fieldSeparator)
		}
	}
	issuedAt := sess.IssuedAt
	if issuedAt.IsZero() {
		issuedAt = time.Now()
	}

	payload := strings.Join([]string{
		sess.UserID,
		sess.BranchScope,
		strconv.FormatInt(sess.ExpiresAt.Unix(), 10),
		strconv.FormatInt(issuedAt.Unix(), 10),
		sess.Role,
	}, fieldSeparator)

	return base64.RawURLEncoding.EncodeToString([]byte(payload)) + "." + hex.EncodeToString(s.mac([]byte(payload))), nil
}

// Verify checks the signature before it reads anything, then checks the
// expiry that the signature covers.
func (s *Signer) Verify(value string, now time.Time) (Session, error) {
	encoded, signature, ok := strings.Cut(value, ".")
	if !ok {
		return Session{}, ErrInvalidSession
	}
	payload, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return Session{}, ErrInvalidSession
	}
	given, err := hex.DecodeString(signature)
	if err != nil {
		return Session{}, ErrInvalidSession
	}
	// hmac.Equal, not ==: comparing strings stops at the first difference and
	// leaks how much of a forged signature was right.
	if !hmac.Equal(given, s.mac(payload)) {
		return Session{}, ErrInvalidSession
	}

	parts := strings.Split(string(payload), fieldSeparator)
	if len(parts) != 5 {
		return Session{}, ErrInvalidSession
	}
	exp, err := strconv.ParseInt(parts[2], 10, 64)
	if err != nil {
		return Session{}, ErrInvalidSession
	}
	expiresAt := time.Unix(exp, 0)
	if !now.Before(expiresAt) {
		return Session{}, ErrInvalidSession
	}
	iss, err := strconv.ParseInt(parts[3], 10, 64)
	if err != nil {
		return Session{}, ErrInvalidSession
	}
	if parts[0] == "" || parts[1] == "" {
		return Session{}, ErrInvalidSession
	}
	if parts[4] != RoleAdmin && parts[4] != RoleReader {
		return Session{}, ErrInvalidSession
	}
	return Session{UserID: parts[0], BranchScope: parts[1], Role: parts[4], ExpiresAt: expiresAt, IssuedAt: time.Unix(iss, 0)}, nil
}

// Cookie builds the response cookie. Secure and HttpOnly are not optional:
// the value is a bearer credential, and script has no reason to read it.
// SameSite=Lax is enough because the whole system is served from one origin.
func (s *Signer) Cookie(value string, expiresAt time.Time) *http.Cookie {
	return &http.Cookie{
		Name:     CookieName,
		Value:    value,
		Path:     "/",
		Expires:  expiresAt,
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
	}
}

// ClearCookie expires the session cookie.
func (s *Signer) ClearCookie() *http.Cookie {
	c := s.Cookie("", time.Unix(0, 0))
	c.MaxAge = -1
	return c
}

func (s *Signer) mac(payload []byte) []byte {
	m := hmac.New(sha256.New, s.key)
	m.Write(payload)
	return m.Sum(nil)
}
