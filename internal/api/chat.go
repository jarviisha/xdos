package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"xdos/internal/auth"
	"xdos/internal/chat"
)

// assistant is the part of the chat package the api uses, named at the
// consumer so that handler tests can stand in a fake for it.
type assistant interface {
	Answer(ctx context.Context, req chat.Request) (*chat.Reply, error)
	Stream(ctx context.Context, req chat.Request, l chat.Listener) (*chat.Reply, error)
}

const (
	// maxChatBody bounds one question with its history. The history carries
	// every earlier answer and the rows behind it, so it is the large part;
	// a conversation near this bound has been trimmed by the assistant on
	// the way back and will not grow past it.
	maxChatBody = 1 << 20

	// chatTimeout is how long one answer may take, model turns and queries
	// together. It is well past the server's write deadline for the other
	// endpoints, which is why the handler sets its own.
	chatTimeout = 90 * time.Second
)

// settingsStore is the part of the settings store the api uses, named at
// the consumer so that handler tests can stand in a fake for it.
type settingsStore interface {
	Get(ctx context.Context, key string) (json.RawMessage, bool, error)
	Put(ctx context.Context, key string, value json.RawMessage, by string) error
}

// assistantSettingsKey is where the administrator's configuration of the
// assistant is kept.
const assistantSettingsKey = "assistant"

// newAssistant wires the assistant for this deployment. It exists whether
// or not a key is set: the key may be saved from the interface later, and
// every question reads the configuration of that moment.
func (a *server) newAssistant() assistant {
	return &chat.Assistant{
		Model:     &chat.Gemini{},
		Cube:      &chat.Cube{BaseURL: a.cfg.CubeURL},
		Configure: a.assistantConfig,
	}
}

// envAssistantConfig is the assistant as the environment file sets it up:
// the defaults, and all there is on a deployment nobody has configured
// from the interface.
func (a *server) envAssistantConfig() chat.Config {
	return chat.Config{
		Enabled:     a.cfg.GeminiAPIKey != "",
		APIKey:      a.cfg.GeminiAPIKey,
		Model:       a.cfg.GeminiModel,
		Voice:       a.cfg.GeminiVoice,
		SpeechModel: a.cfg.GeminiSpeechModel,
	}
}

// storedAssistantConfig is what the administrator saved, if anything.
func (a *server) storedAssistantConfig(ctx context.Context) (chat.Config, bool, error) {
	if a.settings == nil {
		return chat.Config{}, false, nil
	}
	raw, ok, err := a.settings.Get(ctx, assistantSettingsKey)
	if err != nil || !ok {
		return chat.Config{}, false, err
	}
	var stored chat.Config
	if err := json.Unmarshal(raw, &stored); err != nil {
		return chat.Config{}, false, fmt.Errorf("stored assistant settings: %w", err)
	}
	return stored, true, nil
}

// assistantConfig is the configuration in force: what was saved from the
// interface, with the environment filling in what it left empty — the
// key, the models — and setting everything when nothing was saved.
func (a *server) assistantConfig(ctx context.Context) (chat.Config, error) {
	cfg := a.envAssistantConfig()
	stored, ok, err := a.storedAssistantConfig(ctx)
	if err != nil {
		return chat.Config{}, err
	}
	if !ok {
		if cfg.SpeechModel == "" {
			cfg.SpeechModel = chat.DefaultSpeechModel
		}
		return cfg, nil
	}
	cfg.Enabled = stored.Enabled
	cfg.Voice = stored.Voice
	cfg.Rules = stored.Rules
	cfg.Suggestions = stored.Suggestions
	if stored.APIKey != "" {
		cfg.APIKey = stored.APIKey
	}
	if stored.Model != "" {
		cfg.Model = stored.Model
	}
	if stored.SpeechModel != "" {
		cfg.SpeechModel = stored.SpeechModel
	}
	if cfg.SpeechModel == "" {
		cfg.SpeechModel = chat.DefaultSpeechModel
	}
	return cfg, nil
}

// admin is a session allowed to configure the deployment: one whose account
// has the administrator role. Its scope is another matter — an administrator
// confined to one unit configures the deployment and sees that unit's
// figures, and an account that sees every unit is not thereby one. A false
// return means the response has been written.
func (a *server) admin(w http.ResponseWriter, r *http.Request) (auth.Session, bool) {
	session, ok := a.session(w, r)
	if !ok {
		return auth.Session{}, false
	}
	if session.Role != auth.RoleAdmin {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "not an administrator"})
		return auth.Session{}, false
	}
	return session, true
}

// chatRequest reads and checks the body the two chat endpoints share, and
// mints the token the assistant's queries carry: the session's own scope,
// exactly what /api/token would have issued. A false return means the
// response has been written.
func (a *server) chatRequest(w http.ResponseWriter, r *http.Request) (chat.Request, bool) {
	session, ok := a.session(w, r)
	if !ok {
		return chat.Request{}, false
	}
	cfg, err := a.assistantConfig(r.Context())
	if err != nil {
		slog.Error("reading assistant settings", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot read settings"})
		return chat.Request{}, false
	}
	if a.assistant == nil || !cfg.Available() {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "assistant is not configured"})
		return chat.Request{}, false
	}

	var body struct {
		Message string      `json:"message"`
		History []chat.Step `json:"history"`
		// Voice is the name of a voice, true for the deployment's own, or
		// absent for none.
		Voice json.RawMessage `json:"voice"`
		Style chat.Style      `json:"style"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, maxChatBody)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed request"})
		return chat.Request{}, false
	}
	body.Message = strings.TrimSpace(body.Message)
	if body.Message == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "message is empty"})
		return chat.Request{}, false
	}
	if err := body.Style.Validate(); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "style: " + err.Error()})
		return chat.Request{}, false
	}
	voice, ok := voiceOf(body.Voice, cfg.Voice)
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "voice is not one of the voices"})
		return chat.Request{}, false
	}

	token, err := auth.SignCubeToken(a.cfg.CubeAPISecret, auth.CubeClaims{
		Tenant:      a.cfg.Tenant,
		BranchScope: session.BranchScope,
		Expires:     time.Now().Add(auth.CubeTokenTTL).Unix(),
	})
	if err != nil {
		slog.Error("signing query token", "user", session.UserID, "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot issue token"})
		return chat.Request{}, false
	}

	updatedAt, err := a.dataUpdatedAt(r.Context())
	if err != nil {
		slog.Error("reading data freshness", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot read freshness"})
		return chat.Request{}, false
	}
	return chat.Request{Token: token, History: body.History, Message: body.Message, DataUpdatedAt: updatedAt, Voice: voice, Style: body.Style, User: session.UserID}, true
}

// voiceOf reads the voice a request asks for: a name, `true` for the
// deployment's own, anything else for none. A name that is not a voice is
// refused rather than silently unvoiced.
func voiceOf(raw json.RawMessage, fallback string) (string, bool) {
	if len(raw) == 0 {
		return "", true
	}
	var name string
	if json.Unmarshal(raw, &name) == nil {
		if !chat.ValidVoice(name) {
			return "", false
		}
		return name, true
	}
	var on bool
	if json.Unmarshal(raw, &on) == nil && on {
		return fallback, true
	}
	return "", true
}

// chatDeadline gives a chat handler the time an answer takes: longer than
// the server allows a response by default, so the handler sets its own,
// and the same one bounds the work.
func chatDeadline(w http.ResponseWriter, r *http.Request) (context.Context, context.CancelFunc) {
	if err := http.NewResponseController(w).SetWriteDeadline(time.Now().Add(chatTimeout)); err != nil && !errors.Is(err, http.ErrNotSupported) {
		slog.Warn("chat: write deadline", "error", err)
	}
	return context.WithTimeout(r.Context(), chatTimeout)
}

// chat answers one question, whole. The queries it runs carry a token
// scoped like the one /api/token would issue to the same session, so the
// assistant sees exactly what the person's own tiles see.
func (a *server) chat(w http.ResponseWriter, r *http.Request) {
	req, ok := a.chatRequest(w, r)
	if !ok {
		return
	}
	ctx, cancel := chatDeadline(w, r)
	defer cancel()

	reply, err := a.assistant.Answer(ctx, req)
	if err != nil {
		slog.Error("chat", "user", req.User, "error", err)
		status := http.StatusBadGateway
		if errors.Is(err, context.DeadlineExceeded) {
			status = http.StatusGatewayTimeout
		}
		writeJSON(w, status, map[string]string{"error": "the assistant could not answer"})
		return
	}
	writeJSON(w, http.StatusOK, reply)
}

// chatStream answers one question as a stream of events: the text as it
// is written, each query as it runs, the same reply /api/chat returns the
// moment the text is complete, and the sound of the answer when a voice
// was asked for, which goes on after the reply until the stream ends — or
// an error, in the stream, since the status line has long gone by then.
func (a *server) chatStream(w http.ResponseWriter, r *http.Request) {
	req, ok := a.chatRequest(w, r)
	if !ok {
		return
	}
	ctx, cancel := chatDeadline(w, r)
	defer cancel()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	stream := &eventStream{w: w}

	// The reply itself goes out through the listener the moment the text is
	// complete; what is left here is the failure, if there was one.
	if _, err := a.assistant.Stream(ctx, req, stream); err != nil {
		slog.Error("chat stream", "user", req.User, "error", err)
		kind := "failed"
		if errors.Is(err, context.DeadlineExceeded) {
			kind = "timeout"
		}
		stream.send("error", map[string]string{"error": kind})
	}
}

// eventStream writes the assistant's events to the response as they
// happen, each flushed at once so nothing waits for the answer to finish.
type eventStream struct {
	w http.ResponseWriter
}

func (s *eventStream) send(name string, payload any) {
	body, err := json.Marshal(payload)
	if err != nil {
		slog.Error("chat stream: encode", "event", name, "error", err)
		return
	}
	if _, err := fmt.Fprintf(s.w, "event: %s\ndata: %s\n\n", name, body); err != nil {
		return
	}
	if err := http.NewResponseController(s.w).Flush(); err != nil && !errors.Is(err, http.ErrNotSupported) {
		slog.Warn("chat stream: flush", "error", err)
	}
}

func (s *eventStream) Text(delta string)      { s.send("text", map[string]string{"delta": delta}) }
func (s *eventStream) Query(q chat.RanQuery)  { s.send("query", q) }
func (s *eventStream) Answered(r *chat.Reply) { s.send("done", r) }
func (s *eventStream) Audio(a chat.Audio) {
	s.send("audio", map[string]any{"pcm": base64.StdEncoding.EncodeToString(a.PCM), "rate": a.SampleRate})
}

// assistantInfo tells the interface what the assistant offers this person:
// whether it is there, the voices and the deployment's own, and the
// questions to suggest before the first is asked.
func (a *server) assistantInfo(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.session(w, r); !ok {
		return
	}
	cfg, err := a.assistantConfig(r.Context())
	if err != nil {
		slog.Error("reading assistant settings", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot read settings"})
		return
	}
	available := a.assistant != nil && cfg.Available()
	suggestions := cfg.Suggestions
	if suggestions == nil {
		suggestions = []string{}
	}
	body := map[string]any{
		"available":   available,
		"suggestions": suggestions,
		"voice": map[string]any{
			"default": "",
			"voices":  chat.Voices,
		},
	}
	if available && cfg.Voice != "" {
		body["voice"].(map[string]any)["default"] = cfg.Voice
	}
	writeJSON(w, http.StatusOK, body)
}

// sampleSentence is what a voice says when someone wants to hear it.
const sampleSentence = "Doanh thu ghi nhận tháng này là 412,3 tỷ đồng, tăng 6,1% so với tháng trước."

// voiceSample says the sample sentence in a voice and returns the sound as
// a wave file. A sample once made is kept, so choosing a voice costs the
// model service once per voice rather than once per listener.
func (a *server) voiceSample(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.session(w, r); !ok {
		return
	}
	cfg, err := a.assistantConfig(r.Context())
	if err != nil || !cfg.Available() || cfg.SpeechModel == "" {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "assistant is not configured"})
		return
	}
	var body struct {
		Voice string `json:"voice"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&body); err != nil || body.Voice == "" || !chat.ValidVoice(body.Voice) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "voice is not one of the voices"})
		return
	}
	key := cfg.SpeechModel + "/" + body.Voice
	a.samples.mu.Lock()
	wav, cached := a.samples.wav[key]
	a.samples.mu.Unlock()
	if !cached {
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		speech := &chat.Speech{Model: &chat.Gemini{APIKey: cfg.APIKey}, SpeechModel: cfg.SpeechModel, Voice: body.Voice}
		var pcm []byte
		rate := 24000
		if err := speech.Say(ctx, sampleSentence, func(au chat.Audio) {
			pcm = append(pcm, au.PCM...)
			rate = au.SampleRate
		}); err != nil {
			slog.Error("voice sample", "voice", body.Voice, "error", err)
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": "the speech model did not answer"})
			return
		}
		wav = waveFile(pcm, rate)
		a.samples.mu.Lock()
		if a.samples.wav == nil {
			a.samples.wav = map[string][]byte{}
		}
		a.samples.wav[key] = wav
		a.samples.mu.Unlock()
	}
	w.Header().Set("Content-Type", "audio/wav")
	w.Header().Set("Cache-Control", "private, max-age=86400")
	_, _ = w.Write(wav)
}

// waveFile wraps mono 16-bit samples in a wave header.
func waveFile(pcm []byte, rate int) []byte {
	out := make([]byte, 0, 44+len(pcm))
	le32 := func(v int) []byte { return []byte{byte(v), byte(v >> 8), byte(v >> 16), byte(v >> 24)} }
	le16 := func(v int) []byte { return []byte{byte(v), byte(v >> 8)} }
	out = append(out, "RIFF"...)
	out = append(out, le32(36+len(pcm))...)
	out = append(out, "WAVEfmt "...)
	out = append(out, le32(16)...)
	out = append(out, le16(1)...)
	out = append(out, le16(1)...)
	out = append(out, le32(rate)...)
	out = append(out, le32(rate*2)...)
	out = append(out, le16(2)...)
	out = append(out, le16(16)...)
	out = append(out, "data"...)
	out = append(out, le32(len(pcm))...)
	return append(out, pcm...)
}

// voiceSamples is the sound of each voice, once heard.
type voiceSamples struct {
	mu  sync.Mutex
	wav map[string][]byte
}

// adminAssistant returns the assistant's configuration for editing: what
// is saved, with the key masked, what the environment provides, and the
// choices the interface offers.
func (a *server) adminAssistant(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.admin(w, r); !ok {
		return
	}
	stored, saved, err := a.storedAssistantConfig(r.Context())
	if err != nil {
		slog.Error("reading assistant settings", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot read settings"})
		return
	}
	effective, _ := a.assistantConfig(r.Context())
	if !saved {
		stored = a.envAssistantConfig()
		if stored.SpeechModel == "" {
			stored.SpeechModel = chat.DefaultSpeechModel
		}
	}
	keyHint := ""
	if effective.APIKey != "" {
		keyHint = "…" + effective.APIKey[max(0, len(effective.APIKey)-4):]
	}
	shown := stored
	shown.APIKey = ""
	if shown.Suggestions == nil {
		shown.Suggestions = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"settings":     shown,
		"saved":        saved,
		"apiKeySet":    effective.APIKey != "",
		"apiKeyHint":   keyHint,
		"apiKeyStored": stored.APIKey != "" && saved,
		"envKeySet":    a.cfg.GeminiAPIKey != "",
		"available":    a.assistant != nil && effective.Available(),
		"models":       chat.Models,
		"speechModels": chat.SpeechModels,
		"voices":       chat.Voices,
	})
}

// putAdminAssistant saves the assistant's configuration. An empty key
// keeps the one already stored — the browser never has it to send back —
// and clearApiKey removes it, so that the environment's key, if any, is
// used again.
func (a *server) putAdminAssistant(w http.ResponseWriter, r *http.Request) {
	session, ok := a.admin(w, r)
	if !ok {
		return
	}
	if a.settings == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "no settings store"})
		return
	}
	var body struct {
		chat.Config
		ClearAPIKey bool `json:"clearApiKey"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, auth.MaxSettingSize)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed request"})
		return
	}
	cfg := body.Config
	cfg.APIKey = strings.TrimSpace(cfg.APIKey)
	cfg.Model = strings.TrimSpace(cfg.Model)
	cfg.SpeechModel = strings.TrimSpace(cfg.SpeechModel)
	if err := cfg.Validate(); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	previous, saved, err := a.storedAssistantConfig(r.Context())
	if err != nil {
		slog.Error("reading assistant settings", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot read settings"})
		return
	}
	if cfg.APIKey == "" && saved && !body.ClearAPIKey {
		cfg.APIKey = previous.APIKey
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot encode settings"})
		return
	}
	if err := a.settings.Put(r.Context(), assistantSettingsKey, raw, session.UserID); err != nil {
		slog.Error("writing assistant settings", "user", session.UserID, "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot write settings"})
		return
	}
	slog.Info("assistant settings saved", "user", session.UserID, "enabled", cfg.Enabled, "model", cfg.Model, "voice", cfg.Voice, "key_stored", cfg.APIKey != "")
	a.record(r.Context(), auth.Event{
		Actor: session.UserID, Action: auth.ActionSettingsSave, Target: "assistant",
		Detail: map[bool]string{true: "on", false: "off"}[cfg.Enabled] + ", model " + cfg.Model,
	})
	// A new voice or speech model makes the samples heard so far stale.
	a.samples.mu.Lock()
	a.samples.wav = nil
	a.samples.mu.Unlock()
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

// testAdminAssistant tries the configuration against the model service —
// the settings as sent, with the stored or environment key when none is
// sent — and reports what answered. It saves nothing.
func (a *server) testAdminAssistant(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.admin(w, r); !ok {
		return
	}
	var body chat.Config
	if err := json.NewDecoder(io.LimitReader(r.Body, auth.MaxSettingSize)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed request"})
		return
	}
	effective, err := a.assistantConfig(r.Context())
	if err != nil {
		slog.Error("reading assistant settings", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot read settings"})
		return
	}
	key := strings.TrimSpace(body.APIKey)
	if key == "" {
		key = effective.APIKey
	}
	model := strings.TrimSpace(body.Model)
	if model == "" {
		model = effective.Model
	}
	speechModel := strings.TrimSpace(body.SpeechModel)
	if speechModel == "" {
		speechModel = effective.SpeechModel
	}
	result := map[string]any{"ok": false, "model": model, "voice": body.Voice}
	if key == "" {
		result["error"] = "no api key"
		writeJSON(w, http.StatusOK, result)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	g := &chat.Gemini{APIKey: key, Model: model}
	in, err := g.Complete(ctx, chat.Turn{Input: []chat.Step{chat.UserStep("Reply with the single word OK.")}})
	if err != nil {
		result["error"] = err.Error()
		writeJSON(w, http.StatusOK, result)
		return
	}
	result["answer"] = in.Text()
	if body.Voice != "" && chat.ValidVoice(body.Voice) {
		speech := &chat.Speech{Model: g, SpeechModel: speechModel, Voice: body.Voice}
		var n int
		if err := speech.Say(ctx, "Xin chào.", func(au chat.Audio) { n += len(au.PCM) }); err != nil {
			result["error"] = "voice: " + err.Error()
			writeJSON(w, http.StatusOK, result)
			return
		}
		result["voiceBytes"] = n
	}
	result["ok"] = true
	writeJSON(w, http.StatusOK, result)
}
