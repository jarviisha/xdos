package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"xdos/internal/auth"
	"xdos/internal/config"
)

const (
	testSessionKey = "0123456789abcdef0123456789abcdef"
	testAPISecret  = "ffffffffffffffffffffffffffffffff"
)

func newTestAPI(t *testing.T) (*server, *auth.Signer) {
	t.Helper()
	signer, err := auth.NewSigner([]byte(testSessionKey))
	if err != nil {
		t.Fatalf("NewSigner: %v", err)
	}
	return &server{
		cfg: config.Serve{
			Tenant:        "acme",
			SessionKey:    []byte(testSessionKey),
			CubeAPISecret: []byte(testAPISecret),
		},
		signer:     signer,
		users:      &fakeCredentials{},
		loginSlots: make(chan struct{}, concurrentLogins),
	}, signer
}

func TestTokenRequiresASession(t *testing.T) {
	a, signer := newTestAPI(t)
	expired, err := signer.Issue(auth.Session{UserID: "u-1", BranchScope: "BM", Role: auth.RoleReader, ExpiresAt: time.Now().Add(-time.Minute)})
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}

	for _, tc := range []struct {
		name   string
		cookie *http.Cookie
	}{
		{"no cookie", nil},
		{"forged cookie", &http.Cookie{Name: auth.CookieName, Value: "abc.def"}},
		{"expired session", &http.Cookie{Name: auth.CookieName, Value: expired}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/token", nil)
			if tc.cookie != nil {
				req.AddCookie(tc.cookie)
			}
			rec := httptest.NewRecorder()
			routes(a).ServeHTTP(rec, req)
			if rec.Code != http.StatusUnauthorized {
				t.Errorf("status %d, want 401; body %s", rec.Code, rec.Body)
			}
			if strings.Contains(rec.Body.String(), "token") {
				t.Errorf("a rejected request received a token: %s", rec.Body)
			}
		})
	}
}

func TestTokenCarriesTheSessionScope(t *testing.T) {
	a, signer := newTestAPI(t)
	value, err := signer.Issue(auth.Session{UserID: "u-1", BranchScope: "BM,NL", Role: auth.RoleReader, ExpiresAt: time.Now().Add(time.Hour)})
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/token", nil)
	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: value})
	rec := httptest.NewRecorder()
	routes(a).ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status %d, body %s", rec.Code, rec.Body)
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control %q, a cached credential outlives its response", got)
	}

	var body struct {
		Token       string `json:"token"`
		ExpiresAt   string `json:"expiresAt"`
		User        string `json:"user"`
		BranchScope string `json:"branchScope"`
		Role        string `json:"role"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	// The session beside the token, for the interface to know who is signed
	// in on a reload; the token itself carries only what scoping needs.
	if body.User != "u-1" || body.BranchScope != "BM,NL" || body.Role != auth.RoleReader {
		t.Errorf("session beside the token: user %q scope %q role %q", body.User, body.BranchScope, body.Role)
	}

	claims := tokenClaims(t, body.Token)
	if claims.BranchScope != "BM,NL" {
		t.Errorf("token scope %q, want the session's own scope", claims.BranchScope)
	}
	if claims.Tenant != "acme" {
		t.Errorf("token tenant %q", claims.Tenant)
	}
	if ttl := time.Until(time.Unix(claims.Expires, 0)); ttl > auth.CubeTokenTTL+time.Minute {
		t.Errorf("token lives %s, longer than the short window it is meant to have", ttl)
	}
}

// tokenClaims reads what a query token carries, without checking its
// signature: what these tests ask is what the api put in it.
func tokenClaims(t *testing.T, token string) auth.CubeClaims {
	t.Helper()
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		t.Fatalf("token has %d segments", len(parts))
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatalf("decode claims: %v", err)
	}
	var claims auth.CubeClaims
	if err := json.Unmarshal(raw, &claims); err != nil {
		t.Fatalf("claims: %v", err)
	}
	return claims
}

// fakeCredentials stands in for the account store so that handler tests do
// not pay for a password hash or a database.
type fakeCredentials struct {
	user auth.User
	err  error
}

func (f *fakeCredentials) Authenticate(ctx context.Context, id, password string) (auth.User, error) {
	if f.err != nil {
		return auth.User{}, f.err
	}
	return f.user, nil
}

func TestLoginSetsTheSessionCookie(t *testing.T) {
	a, signer := newTestAPI(t)
	a.users = &fakeCredentials{user: auth.User{ID: "alice", BranchScope: "BM,NL", Role: auth.RoleReader}}

	rec := httptest.NewRecorder()
	body := strings.NewReader(`{"user":"alice","password":"correct horse battery staple"}`)
	routes(a).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/login", body))

	if rec.Code != http.StatusOK {
		t.Fatalf("status %d, body %s", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), "password") {
		t.Errorf("the response repeats the password: %s", rec.Body)
	}

	cookies := rec.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("set %d cookies, want 1", len(cookies))
	}
	cookie := cookies[0]
	if cookie.Name != auth.CookieName || !cookie.HttpOnly || !cookie.Secure {
		t.Fatalf("weak session cookie: %+v", cookie)
	}

	session, err := signer.Verify(cookie.Value, time.Now())
	if err != nil {
		t.Fatalf("the cookie it set does not verify: %v", err)
	}
	if session.UserID != "alice" || session.BranchScope != "BM,NL" {
		t.Errorf("session %+v does not match the account", session)
	}
}

func TestLoginRefusesBadInput(t *testing.T) {
	for _, tc := range []struct {
		name  string
		body  string
		creds *fakeCredentials
		want  int
	}{
		{"wrong password", `{"user":"alice","password":"nope"}`, &fakeCredentials{err: auth.ErrInvalidCredentials}, http.StatusUnauthorized},
		{"unknown user", `{"user":"nobody","password":"nope"}`, &fakeCredentials{err: auth.ErrInvalidCredentials}, http.StatusUnauthorized},
		{"malformed body", `not json`, &fakeCredentials{}, http.StatusBadRequest},
		{"store unavailable", `{"user":"alice","password":"x"}`, &fakeCredentials{err: errors.New("connection refused")}, http.StatusInternalServerError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, _ := newTestAPI(t)
			a.users = tc.creds
			rec := httptest.NewRecorder()
			routes(a).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(tc.body)))
			if rec.Code != tc.want {
				t.Errorf("status %d, want %d; body %s", rec.Code, tc.want, rec.Body)
			}
			if len(rec.Result().Cookies()) != 0 {
				t.Error("a refused sign-in set a cookie")
			}
		})
	}
}

func TestLoginRefusesAnOversizedBody(t *testing.T) {
	a, _ := newTestAPI(t)
	a.users = &fakeCredentials{user: auth.User{ID: "alice", BranchScope: "BM", Role: auth.RoleReader}}
	huge := `{"user":"alice","password":"` + strings.Repeat("x", maxCredentialBody) + `"}`

	rec := httptest.NewRecorder()
	routes(a).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(huge)))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status %d, want 400", rec.Code)
	}
}

func TestLogoutClearsTheCookie(t *testing.T) {
	a, _ := newTestAPI(t)
	rec := httptest.NewRecorder()
	routes(a).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/logout", nil))

	if rec.Code != http.StatusNoContent {
		t.Fatalf("status %d, want 204", rec.Code)
	}
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != auth.CookieName {
		t.Fatalf("logout set %+v", cookies)
	}
	if cookies[0].Value != "" || cookies[0].MaxAge >= 0 {
		t.Errorf("the cookie was not expired: %+v", cookies[0])
	}
}

// A request that never becomes a password check must not hold one of the
// slots that ration password checks.
func TestLoginReadsTheRequestBeforeClaimingASlot(t *testing.T) {
	a, _ := newTestAPI(t)
	for range concurrentLogins {
		a.loginSlots <- struct{}{}
	}

	rec := httptest.NewRecorder()
	routes(a).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader("not json")))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status %d, want 400: a malformed body waited for a hashing slot", rec.Code)
	}
}

func TestMetaReusesARecentReading(t *testing.T) {
	a, _ := newTestAPI(t)
	// No pool: reaching the database at all would panic, which is the point.
	read := time.Now().Add(-time.Minute).UTC().Truncate(time.Second)
	a.freshness.hasRead = true
	a.freshness.readAt = time.Now()
	a.freshness.value = &read

	rec := httptest.NewRecorder()
	routes(a).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/meta", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d, body %s", rec.Code, rec.Body)
	}

	var body struct {
		Contract      int    `json:"contract"`
		DataUpdatedAt string `json:"dataUpdatedAt"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Contract != SchemaContract {
		t.Errorf("contract %d", body.Contract)
	}
	if body.DataUpdatedAt != read.Format(time.RFC3339) {
		t.Errorf("dataUpdatedAt %q, want %q", body.DataUpdatedAt, read.Format(time.RFC3339))
	}
}

func TestMetaRejectsWrongMethod(t *testing.T) {
	a, _ := newTestAPI(t)
	rec := httptest.NewRecorder()
	routes(a).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/meta", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("status %d, want 405", rec.Code)
	}
}

// fakePreferences stands in for the preference store: a map per account,
// so that handler tests need no database.
type fakePreferences struct {
	byUser map[string]map[string]json.RawMessage
	err    error
}

func (f *fakePreferences) All(ctx context.Context, userID string) (map[string]json.RawMessage, error) {
	if f.err != nil {
		return nil, f.err
	}
	out := map[string]json.RawMessage{}
	for k, v := range f.byUser[userID] {
		out[k] = v
	}
	return out, nil
}

func (f *fakePreferences) Put(ctx context.Context, userID, key string, value json.RawMessage) error {
	if f.err != nil {
		return f.err
	}
	if f.byUser == nil {
		f.byUser = map[string]map[string]json.RawMessage{}
	}
	if f.byUser[userID] == nil {
		f.byUser[userID] = map[string]json.RawMessage{}
	}
	f.byUser[userID][key] = value
	return nil
}

func (f *fakePreferences) Delete(ctx context.Context, userID, key string) error {
	if f.err != nil {
		return f.err
	}
	delete(f.byUser[userID], key)
	return nil
}

func sessionCookie(t *testing.T, signer *auth.Signer, user string) *http.Cookie {
	t.Helper()
	value, err := signer.Issue(auth.Session{UserID: user, BranchScope: "*", Role: auth.RoleAdmin, ExpiresAt: time.Now().Add(time.Hour)})
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	return &http.Cookie{Name: auth.CookieName, Value: value}
}

func TestPrefsRequireASession(t *testing.T) {
	a, signer := newTestAPI(t)
	a.prefs = &fakePreferences{}
	expired, err := signer.Issue(auth.Session{UserID: "u-1", BranchScope: "BM", Role: auth.RoleReader, ExpiresAt: time.Now().Add(-time.Minute)})
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}

	for _, method := range []string{http.MethodGet, http.MethodPut, http.MethodDelete} {
		for _, tc := range []struct {
			name   string
			cookie *http.Cookie
		}{
			{"no cookie", nil},
			{"forged cookie", &http.Cookie{Name: auth.CookieName, Value: "abc.def"}},
			{"expired session", &http.Cookie{Name: auth.CookieName, Value: expired}},
		} {
			t.Run(method+" "+tc.name, func(t *testing.T) {
				path := "/api/prefs"
				if method != http.MethodGet {
					path += "/layout.cockpit"
				}
				req := httptest.NewRequest(method, path, strings.NewReader(`{}`))
				if tc.cookie != nil {
					req.AddCookie(tc.cookie)
				}
				rec := httptest.NewRecorder()
				routes(a).ServeHTTP(rec, req)
				if rec.Code != http.StatusUnauthorized {
					t.Errorf("status %d, want 401; body %s", rec.Code, rec.Body)
				}
			})
		}
	}
}

func TestPrefsRoundTripPerAccount(t *testing.T) {
	a, signer := newTestAPI(t)
	a.prefs = &fakePreferences{}
	alice := sessionCookie(t, signer, "alice")
	bob := sessionCookie(t, signer, "bob")

	do := func(method, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.AddCookie(cookie)
		rec := httptest.NewRecorder()
		routes(a).ServeHTTP(rec, req)
		return rec
	}

	rec := do(http.MethodGet, "/api/prefs", "", alice)
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != "{}" {
		t.Fatalf("a fresh account answered %d %s, want 200 {}", rec.Code, rec.Body)
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control %q on personal data", got)
	}

	value := `{"v":1,"blocks":[{"id":"result","hidden":true}],"widgets":[]}`
	if rec := do(http.MethodPut, "/api/prefs/layout.cockpit", value, alice); rec.Code != http.StatusNoContent {
		t.Fatalf("PUT answered %d %s", rec.Code, rec.Body)
	}
	if rec := do(http.MethodPut, "/api/prefs/thresholds", `{"warn":0.1}`, alice); rec.Code != http.StatusNoContent {
		t.Fatalf("PUT answered %d %s", rec.Code, rec.Body)
	}

	rec = do(http.MethodGet, "/api/prefs", "", alice)
	var all map[string]json.RawMessage
	if err := json.NewDecoder(rec.Body).Decode(&all); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(all) != 2 {
		t.Fatalf("stored %d keys, want 2: %v", len(all), all)
	}
	if got := string(all["layout.cockpit"]); got != value {
		t.Errorf("value came back changed:\n got %s\nwant %s", got, value)
	}

	// Another account sees nothing of it.
	if rec := do(http.MethodGet, "/api/prefs", "", bob); strings.TrimSpace(rec.Body.String()) != "{}" {
		t.Errorf("bob sees alice's preferences: %s", rec.Body)
	}

	if rec := do(http.MethodDelete, "/api/prefs/thresholds", "", alice); rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE answered %d %s", rec.Code, rec.Body)
	}
	if rec := do(http.MethodDelete, "/api/prefs/thresholds", "", alice); rec.Code != http.StatusNoContent {
		t.Errorf("deleting an absent key answered %d", rec.Code)
	}
	rec = do(http.MethodGet, "/api/prefs", "", alice)
	all = nil
	if err := json.NewDecoder(rec.Body).Decode(&all); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if _, ok := all["thresholds"]; ok || len(all) != 1 {
		t.Errorf("after delete: %v", all)
	}
}

func TestPrefsRefuseBadInput(t *testing.T) {
	a, signer := newTestAPI(t)
	a.prefs = &fakePreferences{}
	cookie := sessionCookie(t, signer, "alice")
	oversized := `{"pad":"` + strings.Repeat("x", auth.MaxPreferenceSize) + `"}`

	for _, tc := range []struct {
		name string
		path string
		body string
		want int
	}{
		{"not json", "/api/prefs/layout.cockpit", `not json`, http.StatusBadRequest},
		{"empty body", "/api/prefs/layout.cockpit", ``, http.StatusBadRequest},
		{"oversized", "/api/prefs/layout.cockpit", oversized, http.StatusRequestEntityTooLarge},
		{"upper-case key", "/api/prefs/Layout", `{}`, http.StatusBadRequest},
		{"key starting with a dot", "/api/prefs/.hidden", `{}`, http.StatusBadRequest},
		{"long key", "/api/prefs/" + strings.Repeat("k", 65), `{}`, http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPut, tc.path, strings.NewReader(tc.body))
			req.AddCookie(cookie)
			rec := httptest.NewRecorder()
			routes(a).ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Errorf("status %d, want %d; body %s", rec.Code, tc.want, rec.Body)
			}
		})
	}

	// A path with a segment the mux cleans, like `..`, never reaches the
	// handler as a key; whatever it becomes, nothing is stored.
	req := httptest.NewRequest(http.MethodPut, "/api/prefs/../x", strings.NewReader(`{}`))
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	routes(a).ServeHTTP(rec, req)
	if rec.Code == http.StatusNoContent {
		t.Errorf("a traversal key was stored")
	}
	if n := len(a.prefs.(*fakePreferences).byUser["alice"]); n != 0 {
		t.Errorf("%d preferences stored from refused requests", n)
	}
}

func TestPrefsReportAStoreFailure(t *testing.T) {
	a, signer := newTestAPI(t)
	a.prefs = &fakePreferences{err: errors.New("connection refused")}
	cookie := sessionCookie(t, signer, "alice")
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/api/prefs"},
		{http.MethodPut, "/api/prefs/layout.cockpit"},
		{http.MethodDelete, "/api/prefs/layout.cockpit"},
	} {
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(`{}`))
		req.AddCookie(cookie)
		rec := httptest.NewRecorder()
		routes(a).ServeHTTP(rec, req)
		if rec.Code != http.StatusInternalServerError {
			t.Errorf("%s %s: status %d, want 500", tc.method, tc.path, rec.Code)
		}
	}
}
