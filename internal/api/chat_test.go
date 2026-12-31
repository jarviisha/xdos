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
	"xdos/internal/chat"
)

// fakeAssistant stands in for the assistant: it keeps the request it was
// given and answers from a canned reply.
type fakeAssistant struct {
	got   chat.Request
	reply *chat.Reply
	err   error
}

func (f *fakeAssistant) Answer(ctx context.Context, req chat.Request) (*chat.Reply, error) {
	f.got = req
	return f.reply, f.err
}

// Stream plays the answer out as events: two pieces of text, a query, a
// second of silence, then the reply.
func (f *fakeAssistant) Stream(ctx context.Context, req chat.Request, l chat.Listener) (*chat.Reply, error) {
	f.got = req
	if f.err != nil {
		return nil, f.err
	}
	l.Text("Doanh thu ")
	l.Text("1,2 tỷ.")
	for _, q := range f.reply.Queries {
		l.Query(q)
	}
	l.Answered(f.reply)
	if req.Voice != "" {
		l.Audio(chat.Audio{PCM: make([]byte, 48000), SampleRate: 24000})
	}
	return f.reply, nil
}

// fakeSettings stands in for the settings store: one map.
type fakeSettings struct {
	values map[string]json.RawMessage
	by     string
}

func (f *fakeSettings) Get(ctx context.Context, key string) (json.RawMessage, bool, error) {
	v, ok := f.values[key]
	return v, ok, nil
}

func (f *fakeSettings) Put(ctx context.Context, key string, value json.RawMessage, by string) error {
	if f.values == nil {
		f.values = map[string]json.RawMessage{}
	}
	f.values[key] = value
	f.by = by
	return nil
}

// withAssistant gives the test api an assistant and a key in the
// environment, so that the configuration says it is available.
func withAssistant(a *server, fake assistant) {
	a.assistant = fake
	a.cfg.GeminiAPIKey = "k-env"
	a.cfg.GeminiModel = "m-env"
}

func chatRequest(t *testing.T, signer *auth.Signer, body string) *http.Request {
	t.Helper()
	value, err := signer.Issue(auth.Session{UserID: "alice", BranchScope: "BM,NL", Role: auth.RoleReader, ExpiresAt: time.Now().Add(time.Hour)})
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/chat", strings.NewReader(body))
	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: value})
	return req
}

func TestChatRequiresASession(t *testing.T) {
	a, _ := newTestAPI(t)
	withAssistant(a, &fakeAssistant{})
	rec := httptest.NewRecorder()
	routes(a).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/chat", strings.NewReader(`{"message":"hi"}`)))
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status %d, want 401", rec.Code)
	}
}

func TestChatIsAbsentWhenNotConfigured(t *testing.T) {
	a, signer := newTestAPI(t)
	rec := httptest.NewRecorder()
	routes(a).ServeHTTP(rec, chatRequest(t, signer, `{"message":"hi"}`))
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("status %d, want 503", rec.Code)
	}

	read := time.Now().UTC()
	a.freshness.hasRead, a.freshness.readAt, a.freshness.value = true, time.Now(), &read
	rec = httptest.NewRecorder()
	routes(a).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/meta", nil))
	var meta struct {
		Chat bool `json:"chat"`
	}
	_ = json.NewDecoder(rec.Body).Decode(&meta)
	if meta.Chat {
		t.Errorf("meta says the assistant exists when it is not configured")
	}
}

func TestChatAnswersWithTheSessionsScope(t *testing.T) {
	a, signer := newTestAPI(t)
	fake := &fakeAssistant{reply: &chat.Reply{Answer: "1,2 tỷ", Queries: []chat.RanQuery{}, History: []chat.Step{chat.UserStep("q")}}}
	withAssistant(a, fake)
	read := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
	a.freshness.hasRead, a.freshness.readAt, a.freshness.value = true, time.Now(), &read

	rec := httptest.NewRecorder()
	routes(a).ServeHTTP(rec, chatRequest(t, signer, `{"message":"  doanh thu?  ","history":[{"type":"user_input","content":"x"},{"type":"thought","signature":"s","other":1}]}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d, body %s", rec.Code, rec.Body)
	}

	if fake.got.Message != "doanh thu?" {
		t.Errorf("message %q", fake.got.Message)
	}
	if len(fake.got.History) != 2 || fake.got.History[1].Signature != "s" || string(fake.got.History[1].Extra["other"]) != "1" {
		t.Errorf("history %+v", fake.got.History)
	}
	if fake.got.DataUpdatedAt == nil || !fake.got.DataUpdatedAt.Equal(read) {
		t.Errorf("dataUpdatedAt %v, want %v", fake.got.DataUpdatedAt, read)
	}

	// The token the assistant queries with is the session's own scope,
	// exactly what /api/token would have issued.
	parts := strings.Split(fake.got.Token, ".")
	if len(parts) != 3 {
		t.Fatalf("token has %d segments", len(parts))
	}
	raw, _ := base64.RawURLEncoding.DecodeString(parts[1])
	var claims auth.CubeClaims
	_ = json.Unmarshal(raw, &claims)
	if claims.BranchScope != "BM,NL" || claims.Tenant != "acme" {
		t.Errorf("claims %+v", claims)
	}

	var body chat.Reply
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Answer != "1,2 tỷ" || len(body.History) != 1 {
		t.Errorf("reply %+v", body)
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control %q", got)
	}

	// The meta says the assistant is there.
	rec = httptest.NewRecorder()
	routes(a).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/meta", nil))
	var meta struct {
		Chat bool `json:"chat"`
	}
	_ = json.NewDecoder(rec.Body).Decode(&meta)
	if !meta.Chat {
		t.Errorf("meta does not say the assistant exists")
	}
}

func TestChatRejectsBadRequests(t *testing.T) {
	a, signer := newTestAPI(t)
	withAssistant(a, &fakeAssistant{reply: &chat.Reply{Answer: "x"}})
	for _, body := range []string{``, `{}`, `{"message":"   "}`, `not json`, `{"message":"hi","voice":"Nobody"}`, `{"message":"hi","style":{"length":"epic"}}`} {
		rec := httptest.NewRecorder()
		routes(a).ServeHTTP(rec, chatRequest(t, signer, body))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("body %q: status %d, want 400", body, rec.Code)
		}
	}
}

func TestChatReportsAFailedAnswer(t *testing.T) {
	a, signer := newTestAPI(t)
	read := time.Now().UTC()
	a.freshness.hasRead, a.freshness.readAt, a.freshness.value = true, time.Now(), &read

	for _, tc := range []struct {
		err  error
		want int
	}{
		{errors.New("model service: 429 quota"), http.StatusBadGateway},
		{context.DeadlineExceeded, http.StatusGatewayTimeout},
	} {
		withAssistant(a, &fakeAssistant{err: tc.err})
		rec := httptest.NewRecorder()
		routes(a).ServeHTTP(rec, chatRequest(t, signer, `{"message":"hi"}`))
		if rec.Code != tc.want {
			t.Errorf("%v: status %d, want %d", tc.err, rec.Code, tc.want)
		}
		if strings.Contains(rec.Body.String(), "quota") {
			t.Errorf("the upstream's error text reached the browser: %s", rec.Body)
		}
	}
}

func TestChatStreamSendsTheAnswerAsEvents(t *testing.T) {
	a, signer := newTestAPI(t)
	fake := &fakeAssistant{reply: &chat.Reply{Answer: "Doanh thu 1,2 tỷ.", Queries: []chat.RanQuery{{Query: chat.Query{"measures": json.RawMessage(`["Sales.net_revenue"]`)}, RowCount: 1}}, History: []chat.Step{chat.UserStep("q")}}}
	withAssistant(a, fake)
	a.cfg.GeminiVoice = "Kore"
	read := time.Now().UTC()
	a.freshness.hasRead, a.freshness.readAt, a.freshness.value = true, time.Now(), &read

	req := chatRequest(t, signer, `{"message":"doanh thu?","voice":true,"style":{"length":"short"}}`)
	req.URL.Path = "/api/chat/stream"
	rec := httptest.NewRecorder()
	routes(a).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d, body %s", rec.Code, rec.Body)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/event-stream" {
		t.Errorf("Content-Type %q", ct)
	}
	if fake.got.Voice != "Kore" {
		t.Errorf("voice %q, want the deployment's own", fake.got.Voice)
	}
	if fake.got.Style.Length != "short" {
		t.Errorf("style %+v", fake.got.Style)
	}

	// The events, in order: text, text, query, done, and the sound after
	// the reply, since the voice outlasts the writing.
	var names []string
	var payloads []string
	for _, block := range strings.Split(strings.TrimSpace(rec.Body.String()), "\n\n") {
		lines := strings.SplitN(block, "\n", 2)
		names = append(names, strings.TrimPrefix(lines[0], "event: "))
		payloads = append(payloads, strings.TrimPrefix(lines[1], "data: "))
	}
	if got := strings.Join(names, " "); got != "text text query done audio" {
		t.Fatalf("events: %s", got)
	}
	if payloads[0] != `{"delta":"Doanh thu "}` {
		t.Errorf("first text: %s", payloads[0])
	}
	var audio struct {
		PCM  string `json:"pcm"`
		Rate int    `json:"rate"`
	}
	_ = json.Unmarshal([]byte(payloads[4]), &audio)
	if audio.Rate != 24000 || len(audio.PCM) != 64000 {
		t.Errorf("audio: rate %d, %d bytes of base64", audio.Rate, len(audio.PCM))
	}
	var done chat.Reply
	if err := json.Unmarshal([]byte(payloads[3]), &done); err != nil || done.Answer != "Doanh thu 1,2 tỷ." || len(done.History) != 1 {
		t.Errorf("done: %s (%v)", payloads[3], err)
	}
}

func TestChatStreamReportsAFailureInTheStream(t *testing.T) {
	a, signer := newTestAPI(t)
	withAssistant(a, &fakeAssistant{err: context.DeadlineExceeded})
	read := time.Now().UTC()
	a.freshness.hasRead, a.freshness.readAt, a.freshness.value = true, time.Now(), &read

	req := chatRequest(t, signer, `{"message":"hi"}`)
	req.URL.Path = "/api/chat/stream"
	rec := httptest.NewRecorder()
	routes(a).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `event: error`) || !strings.Contains(rec.Body.String(), `"timeout"`) {
		t.Errorf("status %d, body %s", rec.Code, rec.Body)
	}
}

// adminRequest carries a session of the given scope: an administrator's when
// it is every unit, a reader's otherwise, which is what the tests written
// before the two were separate meant by the scope.
func adminRequest(t *testing.T, signer *auth.Signer, method, path, body string, scope string) *http.Request {
	t.Helper()
	role := auth.RoleReader
	if scope == auth.ScopeEverything {
		role = auth.RoleAdmin
	}
	return roleRequest(t, signer, method, path, body, scope, role)
}

// roleRequest carries a session of exactly this scope and role.
func roleRequest(t *testing.T, signer *auth.Signer, method, path, body, scope, role string) *http.Request {
	t.Helper()
	value, err := signer.Issue(auth.Session{UserID: "root", BranchScope: scope, Role: role, ExpiresAt: time.Now().Add(time.Hour)})
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: value})
	return req
}

func TestAssistantSettingsOverrideTheEnvironment(t *testing.T) {
	a, signer := newTestAPI(t)
	withAssistant(a, &fakeAssistant{})
	store := &fakeSettings{}
	a.settings = store
	read := time.Now().UTC()
	a.freshness.hasRead, a.freshness.readAt, a.freshness.value = true, time.Now(), &read

	// Before anything is saved the environment rules: a key, the default
	// model, no voice.
	rec := httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodGet, "/api/admin/assistant", "", "*"))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET: %d %s", rec.Code, rec.Body)
	}
	var shown struct {
		Settings   chat.Config `json:"settings"`
		Saved      bool        `json:"saved"`
		APIKeySet  bool        `json:"apiKeySet"`
		APIKeyHint string      `json:"apiKeyHint"`
		EnvKeySet  bool        `json:"envKeySet"`
		Voices     []struct{ Name string }
	}
	_ = json.NewDecoder(rec.Body).Decode(&shown)
	if shown.Saved || !shown.APIKeySet || shown.APIKeyHint != "…-env" || !shown.EnvKeySet || shown.Settings.Model != "m-env" || shown.Settings.APIKey != "" {
		t.Errorf("before saving: %+v", shown)
	}
	if strings.Contains(rec.Body.String(), "k-env") {
		t.Errorf("the key reached the browser: %s", rec.Body)
	}

	// Not an administrator: refused.
	rec = httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodPut, "/api/admin/assistant", `{"enabled":true,"model":"m"}`, "BM"))
	if rec.Code != http.StatusForbidden {
		t.Errorf("a scoped account saved settings: %d", rec.Code)
	}

	// Saved: a voice, rules, suggestions, another model, no key of its own.
	rec = httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodPut, "/api/admin/assistant",
		`{"enabled":true,"model":"m-saved","voice":"Puck","speechModel":"tts","rules":"Say tỷ.","suggestions":["Doanh thu?"]}`, "*"))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("PUT: %d %s", rec.Code, rec.Body)
	}
	if store.by != "root" {
		t.Errorf("saved by %q", store.by)
	}
	cfg, err := a.assistantConfig(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if cfg.APIKey != "k-env" || cfg.Model != "m-saved" || cfg.Voice != "Puck" || cfg.SpeechModel != "tts" || cfg.Rules != "Say tỷ." || len(cfg.Suggestions) != 1 {
		t.Errorf("effective: %+v", cfg)
	}

	// What the person is told: the voice and the suggestions.
	rec = httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodGet, "/api/assistant", "", "BM"))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"default":"Puck"`) || !strings.Contains(rec.Body.String(), `"Doanh thu?"`) {
		t.Errorf("assistant info: %d %s", rec.Code, rec.Body)
	}
	rec = httptest.NewRecorder()
	routes(a).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/meta", nil))
	if !strings.Contains(rec.Body.String(), `"voice":true`) {
		t.Errorf("meta: %s", rec.Body)
	}

	// A key saved from the interface replaces the environment's, and an
	// empty key on the next save keeps it.
	rec = httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodPut, "/api/admin/assistant", `{"enabled":true,"model":"m","voice":"","speechModel":"tts","apiKey":"k-saved-1234"}`, "*"))
	rec = httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodPut, "/api/admin/assistant", `{"enabled":true,"model":"m","voice":"","speechModel":"tts"}`, "*"))
	cfg, _ = a.assistantConfig(context.Background())
	if cfg.APIKey != "k-saved-1234" || cfg.Voice != "" {
		t.Errorf("after saving a key: %+v", cfg)
	}
	rec = httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodGet, "/api/admin/assistant", "", "*"))
	if !strings.Contains(rec.Body.String(), `"apiKeyHint":"…1234"`) || !strings.Contains(rec.Body.String(), `"apiKeyStored":true`) || strings.Contains(rec.Body.String(), "k-saved") {
		t.Errorf("after saving a key: %s", rec.Body)
	}

	// Cleared: back to the environment's key. Disabled: the assistant is
	// gone for everyone.
	rec = httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodPut, "/api/admin/assistant", `{"enabled":false,"model":"m","voice":"","speechModel":"tts","clearApiKey":true}`, "*"))
	cfg, _ = a.assistantConfig(context.Background())
	if cfg.APIKey != "k-env" || cfg.Available() {
		t.Errorf("after clearing: %+v", cfg)
	}
	rec = httptest.NewRecorder()
	routes(a).ServeHTTP(rec, chatRequest(t, signer, `{"message":"hi"}`))
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("chat while disabled: %d", rec.Code)
	}

	// What cannot be saved.
	for _, body := range []string{`{"enabled":true,"model":""}`, `{"enabled":true,"model":"m","voice":"Nobody"}`, `{"enabled":true,"model":"m","voice":"Kore","speechModel":""}`, `{"enabled":true,"model":"m","suggestions":["","x"]}`} {
		rec = httptest.NewRecorder()
		routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodPut, "/api/admin/assistant", body, "*"))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", body, rec.Code)
		}
	}
}
