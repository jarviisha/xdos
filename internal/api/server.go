// Package api is the http surface of a deployment: sign-in, the query token,
// the preferences, the assistant and the operator's console. Every handler
// answers from a store it is given, never from the request alone, and the
// command that starts the server is the only thing that wires the stores.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"xdos/internal/auth"
	"xdos/internal/config"
	"xdos/internal/console"
)

// SchemaContract is the version of the query vocabulary the browser app is
// built against. It counts breaking changes only: adding a measure or a
// dimension leaves it alone, and removing or renaming one is what bumps it
// after the old name has survived a release as a deprecation.
//
// It is its own integer rather than a release number, because the two
// artifacts version independently and comparing release numbers would show a
// reload banner from the first deploy onwards until people learned to ignore
// it.
const SchemaContract = 1

// credentials is the part of the account store the api uses. Named here, at
// the consumer, so that handler tests do not need a database to check what a
// refused sign-in returns.
type credentials interface {
	Authenticate(ctx context.Context, id, password string) (auth.User, error)
}

// preferences is the part of the preference store the api uses, named at
// the consumer for the same reason.
type preferences interface {
	All(ctx context.Context, userID string) (map[string]json.RawMessage, error)
	Put(ctx context.Context, userID, key string, value json.RawMessage) error
	Delete(ctx context.Context, userID, key string) error
}

type server struct {
	cfg    config.Serve
	pool   *pgxpool.Pool
	signer *auth.Signer
	users  credentials
	prefs  preferences
	// settings is what an administrator saved for the deployment; nil in
	// handler tests, where the environment is all there is.
	settings settingsStore
	// assistant answers questions, when the deployment's configuration
	// allows it; each request checks.
	assistant assistant
	samples   voiceSamples
	// collection is the run history the console reads and adds to.
	collection collection
	// builds is the transform history: when the tables the cockpit reads
	// were last rebuilt, and what the console has asked to have rebuilt.
	builds builds
	counts countsCache
	// accounts is the same store as users, with the rest of it: who can sign
	// in, rather than whether this password is theirs.
	accounts accounts
	// configs is the source configuration this deployment collects on, and
	// its history; secrets are the values it names.
	configs sourceConfigs
	secrets sourceSecrets
	// rules is the business rules the transform layer reads, which this
	// deployment's own people change.
	rules sourceRules
	// models is the sql this deployment wrote for itself, saved from the
	// console; the mounted folder is the fallback for a name it does not hold.
	models sourceModels
	// cubeRoot is where the semantic layer's model sits, holding cube/model
	// and cube/scope.js. Empty is the image's own layout; tests point it at
	// the repository.
	cubeRoot string
	// seedDeclaration names the file saying what columns each rule has.
	// Empty is the usual case: it is found where the image ships it.
	seedDeclaration string
	// audit is what was done to this deployment and by whom. Nil in handler
	// tests that do not read it back; every write goes through a.record,
	// which says nothing when there is nowhere to say it.
	audit auditLog
	// attempts counts wrong passwords, so that guessing one costs more than
	// the time a hash takes.
	attempts *auth.Attempts
	// setup is the window in which a deployment nobody has claimed yet can
	// be given its first account.
	setup setup
	// sourceName is what this deployment collects under, resolved once from
	// the first configuration it ever saved.
	sourceOnce sync.Mutex
	sourceName string

	// Checking a password is deliberately expensive, which makes an
	// unauthenticated endpoint that does it a way to spend the whole
	// machine's cpu. Sign-ins run a few at a time and the rest wait briefly
	// rather than piling up; this box also runs the database.
	loginSlots chan struct{}

	freshness freshnessCache
}

const (
	concurrentLogins = 4
	loginQueueWait   = 5 * time.Second

	// How long a freshness reading is reused. Collection runs on a schedule
	// measured in tens of minutes, so a reading this old says the same thing
	// as a fresh one — and the query behind it scans a table that only ever
	// grows, on an endpoint no credential guards.
	freshnessTTL = time.Minute
)

// freshnessCache holds the last reading and serialises the readers, so a
// burst of requests costs one query rather than one each.
type freshnessCache struct {
	mu      sync.Mutex
	readAt  time.Time
	value   *time.Time
	builtAt *time.Time
	hasRead bool
}

// New wires every store to the database and returns the handler the server
// listens with. The signing key and the sealer are the deployment's own; the
// stores are one connection pool read many ways.
func New(cfg config.Serve, pool *pgxpool.Pool, sealer *console.Sealer) (http.Handler, error) {
	signer, err := auth.NewSigner(cfg.SessionKey)
	if err != nil {
		return nil, err
	}
	app := &server{
		cfg:        cfg,
		pool:       pool,
		signer:     signer,
		users:      &auth.Users{Pool: pool},
		prefs:      &auth.Preferences{Pool: pool},
		settings:   &auth.Settings{Pool: pool},
		collection: &console.Store{Pool: pool},
		builds:     &console.Builds{Pool: pool},
		accounts:   &auth.Users{Pool: pool},
		configs:    &console.Configs{Pool: pool},
		secrets:    &console.Secrets{Pool: pool, Sealer: sealer},
		rules:      &console.Rules{Pool: pool},
		models:     &console.Models{Pool: pool},
		audit:      &auth.Audit{Pool: pool},
		attempts:   auth.NewAttempts(),
		loginSlots: make(chan struct{}, concurrentLogins),
	}
	app.assistant = app.newAssistant()
	return routes(app), nil
}

// routes wires the whole api. There is no handler per widget and no
// hand-written sql behind one: everything the browser asks about the data
// goes to the semantic layer, which enforces scope on the way.
func routes(a *server) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/login", a.login)
	mux.HandleFunc("POST /api/logout", a.logout)
	mux.HandleFunc("POST /api/token", a.token)
	mux.HandleFunc("GET /api/meta", a.meta)
	mux.HandleFunc("GET /api/prefs", a.listPrefs)
	mux.HandleFunc("PUT /api/prefs/{key}", a.putPref)
	mux.HandleFunc("DELETE /api/prefs/{key}", a.deletePref)
	mux.HandleFunc("POST /api/chat", a.chat)
	mux.HandleFunc("POST /api/chat/stream", a.chatStream)
	mux.HandleFunc("GET /api/assistant", a.assistantInfo)
	mux.HandleFunc("POST /api/assistant/voice-sample", a.voiceSample)
	mux.HandleFunc("GET /api/admin/assistant", a.adminAssistant)
	mux.HandleFunc("PUT /api/admin/assistant", a.putAdminAssistant)
	mux.HandleFunc("POST /api/admin/assistant/test", a.testAdminAssistant)
	mux.HandleFunc("GET /api/console/overview", a.consoleOverview)
	mux.HandleFunc("GET /api/console/counts", a.consoleCounts)
	mux.HandleFunc("GET /api/console/activity", a.consoleActivity)
	mux.HandleFunc("POST /api/console/runs", a.requestRun)
	mux.HandleFunc("POST /api/console/builds", a.requestBuild)
	mux.HandleFunc("GET /api/console/source", a.sourceConfig)
	mux.HandleFunc("PUT /api/console/source", a.putSourceConfig)
	mux.HandleFunc("POST /api/console/source/check", a.checkSourceConfig)
	mux.HandleFunc("POST /api/console/source/edit", a.editSourceConfig)
	mux.HandleFunc("GET /api/console/vocabulary", a.vocabulary)
	mux.HandleFunc("POST /api/console/source/dry-run", a.dryRun)
	mux.HandleFunc("GET /api/console/source/versions", a.sourceVersions)
	mux.HandleFunc("GET /api/console/source/versions/{version}", a.sourceVersion)
	// The two that answer without a session, because what they answer is
	// whether a session can exist here at all.
	mux.HandleFunc("GET /api/console/setup", a.setupState)
	mux.HandleFunc("POST /api/console/setup", a.claim)

	mux.HandleFunc("GET /api/console/check", a.checkDeployment)
	mux.HandleFunc("GET /api/console/storage", a.consoleStorage)
	mux.HandleFunc("GET /api/console/scope", a.consoleScope)
	mux.HandleFunc("GET /api/console/records", a.consoleRecords)
	mux.HandleFunc("GET /api/console/models", a.consoleModels)
	mux.HandleFunc("PUT /api/console/models/{kind}/{name}", a.writeModel)
	mux.HandleFunc("DELETE /api/console/models/{kind}/{name}", a.withdrawModel)
	mux.HandleFunc("GET /api/console/models/{kind}/{name}/versions", a.modelVersions)
	mux.HandleFunc("GET /api/console/models/version/{version}", a.modelVersion)
	mux.HandleFunc("GET /api/console/staging", a.consoleStaging)
	mux.HandleFunc("GET /api/console/export", a.consoleExport)
	mux.HandleFunc("GET /api/console/rules", a.listRules)
	mux.HandleFunc("GET /api/console/rules/{name}", a.readRule)
	mux.HandleFunc("PUT /api/console/rules/{name}", a.writeRule)
	mux.HandleFunc("GET /api/console/rules/{name}/versions", a.ruleVersions)
	mux.HandleFunc("GET /api/console/rules/{name}/versions/{version}", a.ruleVersion)
	mux.HandleFunc("GET /api/console/secrets", a.listSecrets)
	mux.HandleFunc("PUT /api/console/secrets/{name}", a.putSecret)
	mux.HandleFunc("DELETE /api/console/secrets/{name}", a.deleteSecret)
	mux.HandleFunc("GET /api/console/audit", a.consoleAudit)
	mux.HandleFunc("GET /api/console/accounts", a.consoleAccounts)
	mux.HandleFunc("PUT /api/console/accounts/{user}", a.putConsoleAccount)
	mux.HandleFunc("DELETE /api/console/accounts/{user}", a.deleteConsoleAccount)
	return mux
}

// maxCredentialBody bounds a sign-in request. Nothing legitimate comes close,
// and an unbounded read on an unauthenticated endpoint is a way to spend the
// server's memory without an account.
const maxCredentialBody = 4 << 10

// login checks a password and returns the session cookie. It is the only
// place a password is accepted, and the cookie it sets is the credential
// everything else builds on.
func (a *server) login(w http.ResponseWriter, r *http.Request) {
	var body struct {
		User     string `json:"user"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxCredentialBody)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed request"})
		return
	}

	address := clientAddress(r)

	// A name that has just got its password wrong five times over is made to
	// wait. Hashing is deliberately slow, which bounds guessing to a few a
	// second; this is what stops the patient version, run overnight.
	if ok, wait := a.attempts.Allow(body.User, address); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
		writeJSON(w, http.StatusTooManyRequests, map[string]string{
			"error": "too many attempts, try again in " + wait.Round(time.Second).String(),
		})
		return
	}

	// Claimed only now that there is a password to check. Claiming it before
	// reading the request would let a handful of clients that never finish
	// sending one hold every slot while hashing nothing.
	select {
	case a.loginSlots <- struct{}{}:
		defer func() { <-a.loginSlots }()
	case <-time.After(loginQueueWait):
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "busy, try again"})
		return
	case <-r.Context().Done():
		return
	}

	user, err := a.users.Authenticate(r.Context(), body.User, body.Password)
	if err != nil {
		if !errors.Is(err, auth.ErrInvalidCredentials) {
			slog.Error("checking credentials", "error", err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot sign in"})
			return
		}
		slog.Info("sign-in refused", "user", body.User, "address", address)
		locked := a.attempts.Failed(body.User, address)
		a.record(r.Context(), auth.Event{
			Action: auth.ActionSignInRefused, Target: body.User, Address: address,
		})
		if locked > 0 {
			// Recorded where the lock is imposed rather than on every
			// attempt turned away afterwards, which would fill the log with
			// the consequence instead of the cause.
			a.record(r.Context(), auth.Event{
				Action: auth.ActionSignInLocked, Target: body.User, Address: address,
				Detail: "made to wait " + locked.Round(time.Second).String(),
			})
		}
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid credentials"})
		return
	}
	a.attempts.Succeeded(body.User, address)

	issuedAt := time.Now()
	expiresAt := issuedAt.Add(auth.SessionTTL)
	value, err := a.signer.Issue(auth.Session{
		UserID:      user.ID,
		BranchScope: user.BranchScope,
		Role:        user.Role,
		ExpiresAt:   expiresAt,
		IssuedAt:    issuedAt,
	})
	if err != nil {
		slog.Error("signing session", "user", user.ID, "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot sign in"})
		return
	}

	http.SetCookie(w, a.signer.Cookie(value, expiresAt))
	a.record(r.Context(), auth.Event{
		Actor: user.ID, Action: auth.ActionSignIn, Address: address,
		Detail: "scope " + user.BranchScope + ", role " + user.Role,
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"user":        user.ID,
		"branchScope": user.BranchScope,
		"role":        user.Role,
		"expiresAt":   expiresAt.UTC().Format(time.RFC3339),
	})
}

// logout clears the session cookie. The browser cannot do this itself: the
// cookie is HttpOnly precisely so that script cannot touch it.
//
// The cookie carries its own signed expiry rather than being stored here, so
// this ends the session on this browser and nowhere else. Ending one
// everywhere means changing the signing key or waiting for the expiry.
func (a *server) logout(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, a.signer.ClearCookie())
	w.WriteHeader(http.StatusNoContent)
}

// auditLog is the record of what was done to this deployment, named at the
// consumer like every other store.
type auditLog interface {
	Record(ctx context.Context, event auth.Event)
	Recent(ctx context.Context, limit int, before int64, action string) ([]auth.Event, error)
}

// record writes one event, if this deployment keeps a log. Recording never
// decides whether the thing it records happens: it is called after, and a
// log that cannot be written is a problem with the log.
func (a *server) record(ctx context.Context, event auth.Event) {
	if a.audit == nil {
		return
	}
	a.audit.Record(ctx, event)
}

// clientAddress is the client as the edge reported it. Only the edge can
// reach this service — nothing else publishes a port — so its header is the
// only account of who is calling, and the first entry is the one it added.
func clientAddress(r *http.Request) string {
	if forwarded := r.Header.Get("X-Forwarded-For"); forwarded != "" {
		if comma := strings.IndexByte(forwarded, ','); comma >= 0 {
			forwarded = forwarded[:comma]
		}
		return strings.TrimSpace(forwarded)
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// session reads the signed session from the request's cookie. When there is
// none, or it does not verify, the response has already been written: one
// answer for every reason, because telling a client which part failed only
// helps someone probing the format.
func (a *server) session(w http.ResponseWriter, r *http.Request) (auth.Session, bool) {
	cookie, err := r.Cookie(auth.CookieName)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "no session"})
		return auth.Session{}, false
	}
	session, err := a.signer.Verify(cookie.Value, time.Now())
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "no session"})
		return auth.Session{}, false
	}

	// The cookie is signed rather than stored, so on its own it outlives
	// everything done to the account behind it: an account removed, or
	// narrowed to one branch, would keep what it had for up to twelve hours,
	// and taking that back meant a shell on the host. The row is the truth,
	// read on every request, and a request that cannot read it is refused.
	//
	// The store is nil only in handler tests, which have no accounts at all.
	if a.accounts != nil {
		stored, found, err := a.accounts.Get(r.Context(), session.UserID)
		if err != nil {
			slog.Error("checking the account behind a session", "user", session.UserID, "error", err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot check the session"})
			return auth.Session{}, false
		}
		if !found {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "no session"})
			return auth.Session{}, false
		}
		// A password is changed to end whoever holds the old one, and a
		// cookie signed before the change is exactly that. The cookie keeps
		// whole seconds, so the comparison is made at that grain: a sign-in
		// in the same second as the change is not refused for it.
		if session.IssuedAt.Before(stored.UpdatedAt.Truncate(time.Second)) {
			slog.Info("session predates the account's last change",
				"user", session.UserID, "issued", session.IssuedAt, "changed", stored.UpdatedAt)
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "no session"})
			return auth.Session{}, false
		}
		if stored.BranchScope != "" && stored.BranchScope != session.BranchScope {
			slog.Info("session follows the account's scope",
				"user", session.UserID, "signed", session.BranchScope, "stored", stored.BranchScope)
			session.BranchScope = stored.BranchScope
		}
		if stored.Role != "" && stored.Role != session.Role {
			slog.Info("session follows the account's role",
				"user", session.UserID, "signed", session.Role, "stored", stored.Role)
			session.Role = stored.Role
		}
	}
	return session, true
}

// token exchanges the session cookie for a short-lived query token. The
// cookie is the long-lived credential and never leaves the cookie jar; the
// token reaches page script, so it expires quickly and carries only what
// scoping needs.
func (a *server) token(w http.ResponseWriter, r *http.Request) {
	session, ok := a.session(w, r)
	if !ok {
		return
	}

	expiresAt := time.Now().Add(auth.CubeTokenTTL)
	token, err := auth.SignCubeToken(a.cfg.CubeAPISecret, auth.CubeClaims{
		Tenant:      a.cfg.Tenant,
		BranchScope: session.BranchScope,
		Expires:     expiresAt.Unix(),
	})
	if err != nil {
		slog.Error("signing query token", "user", session.UserID, "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot issue token"})
		return
	}

	// Beside the token, what the session is: the interface has no other way
	// to learn on a reload who is signed in and what they may do, because
	// the cookie is unreadable to it and the token carries only what
	// scoping needs. Stated here rather than in the token so that the
	// token stays that.
	writeJSON(w, http.StatusOK, map[string]any{
		"token":       token,
		"expiresAt":   expiresAt.UTC().Format(time.RFC3339),
		"user":        session.UserID,
		"branchScope": session.BranchScope,
		"role":        session.Role,
	})
}

// meta reports how current the data is, and which query vocabulary this build
// serves. Freshness comes from storage, never from a query response: query
// results can be served from cache while it refreshes in the background, so a
// timestamp inferred from one would claim data is newer than it is.
func (a *server) meta(w http.ResponseWriter, r *http.Request) {
	updatedAt, err := a.dataUpdatedAt(r.Context())
	if err != nil {
		slog.Error("reading data freshness", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot read freshness"})
		return
	}

	assistantCfg, err := a.assistantConfig(r.Context())
	if err != nil {
		slog.Error("reading assistant settings", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot read settings"})
		return
	}
	available := a.assistant != nil && assistantCfg.Available()
	body := map[string]any{"contract": SchemaContract, "dataUpdatedAt": nil, "builtAt": nil, "chat": available, "voice": available && assistantCfg.Voice != ""}
	if updatedAt != nil {
		body["dataUpdatedAt"] = updatedAt.UTC().Format(time.RFC3339)
	}
	// When the tables the figures are read from were last rebuilt. A row
	// collected since is in storage and not in any figure until the next
	// build, and the interface has to be able to say which of the two it
	// is showing.
	if a.freshness.builtAt != nil {
		body["builtAt"] = a.freshness.builtAt.UTC().Format(time.RFC3339)
	}
	writeJSON(w, http.StatusOK, body)
}

// listPrefs returns everything the interface has kept for this account, by
// key. What a key means is the interface's own business; the api holds the
// values as they were sent and hands them back the same way.
func (a *server) listPrefs(w http.ResponseWriter, r *http.Request) {
	session, ok := a.session(w, r)
	if !ok {
		return
	}
	all, err := a.prefs.All(r.Context(), session.UserID)
	if err != nil {
		slog.Error("reading preferences", "user", session.UserID, "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot read preferences"})
		return
	}
	writeJSON(w, http.StatusOK, all)
}

// putPref stores one value under one key. The body has to be json — that
// much is checked, so that a broken value cannot be stored and break every
// later read — and nothing more: the api does not know what it holds.
func (a *server) putPref(w http.ResponseWriter, r *http.Request) {
	session, ok := a.session(w, r)
	if !ok {
		return
	}
	key := r.PathValue("key")
	if !auth.ValidKey(key) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed key"})
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, auth.MaxPreferenceSize))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "preference too large"})
			return
		}
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed request"})
		return
	}
	if !json.Valid(body) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed request"})
		return
	}
	if err := a.prefs.Put(r.Context(), session.UserID, key, body); err != nil {
		slog.Error("writing preference", "user", session.UserID, "key", key, "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot write preference"})
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

// deletePref removes one key. A key that was not there ends up the same
// way, so the answer is the same.
func (a *server) deletePref(w http.ResponseWriter, r *http.Request) {
	session, ok := a.session(w, r)
	if !ok {
		return
	}
	key := r.PathValue("key")
	if !auth.ValidKey(key) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed key"})
		return
	}
	if err := a.prefs.Delete(r.Context(), session.UserID, key); err != nil {
		slog.Error("deleting preference", "user", session.UserID, "key", key, "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot delete preference"})
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

// dataUpdatedAt reads how current the stored data is, reusing a recent
// reading rather than repeating a scan of the whole table. The same reading
// takes when the figures were last built, so the two are never from
// different moments.
func (a *server) dataUpdatedAt(ctx context.Context) (*time.Time, error) {
	a.freshness.mu.Lock()
	defer a.freshness.mu.Unlock()

	if a.freshness.hasRead && time.Since(a.freshness.readAt) < freshnessTTL {
		return a.freshness.value, nil
	}

	var updatedAt, builtAt *time.Time
	if err := a.pool.QueryRow(ctx,
		`select (select max(fetched_at) from raw.records),
		        (select max(finished_at) from raw.build_log where status = 'ok')`).Scan(&updatedAt, &builtAt); err != nil {
		return nil, err
	}
	a.freshness.value = updatedAt
	a.freshness.builtAt = builtAt
	a.freshness.readAt = time.Now()
	a.freshness.hasRead = true
	return updatedAt, nil
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	// These responses carry credentials and freshness claims; a cached copy
	// of either is worse than a round trip.
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		slog.Error("writing response", "error", err)
	}
}
