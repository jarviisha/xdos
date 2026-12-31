package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

var testKey = []byte("0123456789abcdef0123456789abcdef")

func newTestSigner(t *testing.T) *Signer {
	t.Helper()
	s, err := NewSigner(testKey)
	if err != nil {
		t.Fatalf("NewSigner: %v", err)
	}
	return s
}

func TestNewSignerRejectsShortKey(t *testing.T) {
	if _, err := NewSigner([]byte("short")); err == nil {
		t.Fatal("accepted a 5-byte signing key")
	}
}

func TestSessionRoundTrip(t *testing.T) {
	s := newTestSigner(t)
	now := time.Now()
	want := Session{UserID: "u-1", BranchScope: "BM,NL", Role: RoleAdmin, ExpiresAt: now.Add(time.Hour).Truncate(time.Second), IssuedAt: now.Truncate(time.Second)}

	value, err := s.Issue(want)
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	got, err := s.Verify(value, now)
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if got.UserID != want.UserID || got.BranchScope != want.BranchScope || got.Role != want.Role || !got.ExpiresAt.Equal(want.ExpiresAt) || !got.IssuedAt.Equal(want.IssuedAt) {
		t.Errorf("round trip changed the session: %+v -> %+v", want, got)
	}
}

// A session issued without saying when is issued now, not never: what the
// issue time is compared against is a password change, and a cookie that
// claimed to predate everything would be refused after the first one.
func TestIssueDefaultsIssuedAtToNow(t *testing.T) {
	s := newTestSigner(t)
	before := time.Now().Truncate(time.Second)
	value, err := s.Issue(Session{UserID: "u-1", BranchScope: "BM", Role: RoleReader, ExpiresAt: before.Add(time.Hour)})
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	got, err := s.Verify(value, before)
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if got.IssuedAt.Before(before) {
		t.Errorf("issued at %s, before the call at %s", got.IssuedAt, before)
	}
}

func TestVerifyRejects(t *testing.T) {
	s := newTestSigner(t)
	now := time.Now()
	valid, err := s.Issue(Session{UserID: "u-1", BranchScope: "BM", Role: RoleReader, ExpiresAt: now.Add(time.Hour)})
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	encoded, signature, _ := strings.Cut(valid, ".")

	payload, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatalf("decode payload: %v", err)
	}
	widened := strings.Replace(string(payload), "|BM|", "|*|", 1)

	other, err := NewSigner([]byte("ffffffffffffffffffffffffffffffff"))
	if err != nil {
		t.Fatalf("NewSigner: %v", err)
	}
	otherKeyValue, err := other.Issue(Session{UserID: "u-1", BranchScope: "*", Role: RoleReader, ExpiresAt: now.Add(time.Hour)})
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}

	for _, tc := range []struct {
		name  string
		value string
	}{
		{"empty", ""},
		{"no signature", encoded},
		{"scope widened, signature kept", base64.RawURLEncoding.EncodeToString([]byte(widened)) + "." + signature},
		{"signed with another deployment's key", otherKeyValue},
		{"signature truncated", valid[:len(valid)-2]},
		{"payload not base64", "!!!." + signature},
		{"signature not hex", encoded + ".zzzz"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := s.Verify(tc.value, now); err == nil {
				t.Error("accepted")
			}
		})
	}
}

func TestVerifyRejectsExpired(t *testing.T) {
	s := newTestSigner(t)
	issuedAt := time.Now()
	value, err := s.Issue(Session{UserID: "u-1", BranchScope: "BM", Role: RoleReader, ExpiresAt: issuedAt.Add(time.Minute)})
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	if _, err := s.Verify(value, issuedAt.Add(2*time.Minute)); err == nil {
		t.Error("accepted an expired session")
	}
}

func TestIssueRefusesUnscopedOrAmbiguous(t *testing.T) {
	s := newTestSigner(t)
	future := time.Now().Add(time.Hour)
	for _, tc := range []struct {
		name string
		sess Session
	}{
		{"no user", Session{BranchScope: "BM", Role: RoleReader, ExpiresAt: future}},
		{"no scope", Session{UserID: "u-1", Role: RoleReader, ExpiresAt: future}},
		{"no expiry", Session{UserID: "u-1", BranchScope: "BM", Role: RoleReader}},
		{"no role", Session{UserID: "u-1", BranchScope: "BM", ExpiresAt: future}},
		{"a role nobody defined", Session{UserID: "u-1", BranchScope: "BM", Role: "owner", ExpiresAt: future}},
		{"separator in user id", Session{UserID: "u|1", BranchScope: "BM", Role: RoleReader, ExpiresAt: future}},
		{"separator in scope", Session{UserID: "u-1", BranchScope: "BM|999", Role: RoleReader, ExpiresAt: future}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := s.Issue(tc.sess); err == nil {
				t.Error("issued")
			}
		})
	}
}

func TestCookieAttributes(t *testing.T) {
	c := newTestSigner(t).Cookie("v", time.Now().Add(time.Hour))
	if !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode || c.Path != "/" {
		t.Errorf("weak cookie attributes: %+v", c)
	}
}

func TestSignCubeToken(t *testing.T) {
	exp := time.Now().Add(CubeTokenTTL).Unix()
	token, err := SignCubeToken(testKey, CubeClaims{Tenant: "acme", BranchScope: "BM,NL", Expires: exp})
	if err != nil {
		t.Fatalf("SignCubeToken: %v", err)
	}

	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		t.Fatalf("token has %d segments, want 3", len(parts))
	}

	m := hmac.New(sha256.New, testKey)
	m.Write([]byte(parts[0] + "." + parts[1]))
	if want := base64.RawURLEncoding.EncodeToString(m.Sum(nil)); parts[2] != want {
		t.Error("signature does not verify against the api secret")
	}

	var header struct{ Alg, Typ string }
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		t.Fatalf("decode header: %v", err)
	}
	if err := json.Unmarshal(raw, &header); err != nil {
		t.Fatalf("header: %v", err)
	}
	if header.Alg != "HS256" || header.Typ != "JWT" {
		t.Errorf("header %+v", header)
	}

	var claims CubeClaims
	raw, err = base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatalf("decode claims: %v", err)
	}
	if err := json.Unmarshal(raw, &claims); err != nil {
		t.Fatalf("claims: %v", err)
	}
	if claims.Tenant != "acme" || claims.BranchScope != "BM,NL" || claims.Expires != exp {
		t.Errorf("claims %+v", claims)
	}

	var extra map[string]any
	if err := json.Unmarshal(raw, &extra); err != nil {
		t.Fatalf("claims: %v", err)
	}
	if len(extra) != 3 {
		t.Errorf("token carries %d claims, want exactly tenant, branchScope and exp: %v", len(extra), extra)
	}
}

func TestSignCubeTokenRefusesUnscoped(t *testing.T) {
	exp := time.Now().Add(CubeTokenTTL).Unix()
	for _, tc := range []struct {
		name   string
		secret []byte
		claims CubeClaims
	}{
		{"short secret", []byte("short"), CubeClaims{Tenant: "acme", BranchScope: "BM", Expires: exp}},
		{"no tenant", testKey, CubeClaims{BranchScope: "BM", Expires: exp}},
		{"no scope", testKey, CubeClaims{Tenant: "acme", Expires: exp}},
		{"no expiry", testKey, CubeClaims{Tenant: "acme", BranchScope: "BM"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := SignCubeToken(tc.secret, tc.claims); err == nil {
				t.Error("signed")
			}
		})
	}
}
