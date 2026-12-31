package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// CubeTokenTTL keeps the semantic-layer token short-lived. Unlike the session
// cookie it is handed to page script, so its blast radius is bounded by how
// long it lives; the browser refreshes it from the session cookie.
const CubeTokenTTL = 15 * time.Minute

// CubeClaims is the whole token: what the query-scoping hook needs to decide
// what this user may see, and nothing else. Anything extra here would be
// readable by anyone who can read the browser's memory.
type CubeClaims struct {
	Tenant      string `json:"tenant"`
	BranchScope string `json:"branchScope"`
	Expires     int64  `json:"exp"`
}

// SignCubeToken mints an HS256 token for the semantic layer.
//
// A token without a scope is refused here rather than minted and rejected on
// arrival: the scoping hook fails closed on a missing scope, and a service
// that mints tokens it knows will be refused just moves the failure further
// from its cause.
func SignCubeToken(secret []byte, claims CubeClaims) (string, error) {
	if len(secret) < MinKeySize {
		return "", fmt.Errorf("api secret is %d bytes, need at least %d", len(secret), MinKeySize)
	}
	if claims.Tenant == "" {
		return "", errors.New("token has no tenant")
	}
	if claims.BranchScope == "" {
		return "", errors.New("token has no scope")
	}
	if claims.Expires == 0 {
		return "", errors.New("token has no expiry")
	}

	header, err := json.Marshal(struct {
		Alg string `json:"alg"`
		Typ string `json:"typ"`
	}{Alg: "HS256", Typ: "JWT"})
	if err != nil {
		return "", err
	}
	body, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}

	signing := base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(body)
	m := hmac.New(sha256.New, secret)
	m.Write([]byte(signing))
	return signing + "." + base64.RawURLEncoding.EncodeToString(m.Sum(nil)), nil
}
