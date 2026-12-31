package api

import (
	"crypto/subtle"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"sync"

	"xdos/internal/auth"
)

// A deployment nobody has claimed yet: the database is up, the image is the
// one everybody else runs, and no account exists to sign in with. Somebody has
// to make the first one, and until this existed the only way was a shell on
// the host — which is the thing this whole layout is for doing without.
//
// The window is narrow by construction. It is open only while the deployment
// has no account at all, it closes the moment one exists, and the api refuses
// to remove the last account that sees everything, so it cannot be reopened
// from inside. What guards it while it is open is a token printed in the
// deployment's own log at startup: whoever can read that log is whoever
// installed it, and somebody who merely reaches the page cannot claim it.
type setup struct {
	mu    sync.Mutex
	token string
}

// Token is the one this deployment will accept, made on first use. It lives in
// memory only: a restart makes another, which is the right behaviour — a
// deployment left unclaimed for a week should not still accept a token from a
// log somebody has since copied.
func (s *setup) Token() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.token == "" {
		s.token = auth.GeneratePassword()
	}
	return s.token
}

// Matches reports whether a given token is this deployment's, compared in
// constant time so that answering does not say how much of it was right.
func (s *setup) Matches(given string) bool {
	want := s.Token()
	return subtle.ConstantTimeCompare([]byte(strings.TrimSpace(given)), []byte(want)) == 1
}

// setupState says whether this deployment still needs claiming. It is the one
// endpoint that answers without a session, because the question it answers is
// whether a session can exist at all.
func (a *server) setupState(w http.ResponseWriter, r *http.Request) {
	unclaimed, err := a.unclaimed(r)
	if err != nil {
		slog.Error("reading accounts", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot read accounts"})
		return
	}
	if !unclaimed {
		writeJSON(w, http.StatusOK, map[string]any{"needsAdministrator": false})
		return
	}
	// Printed every time the page asks, not only at startup: whoever is
	// standing in front of an unclaimed deployment is the person who needs to
	// read this, and they may have started the container hours ago.
	slog.Warn("this deployment has no account; claim it at /console/ with the token below",
		"token", a.setup.Token())
	writeJSON(w, http.StatusOK, map[string]any{"needsAdministrator": true})
}

// claim makes the first administrator. It is refused once one exists, which
// is what makes an unauthenticated endpoint that creates an account safe: the
// window is the moment between installing a deployment and using it.
func (a *server) claim(w http.ResponseWriter, r *http.Request) {
	unclaimed, err := a.unclaimed(r)
	if err != nil {
		slog.Error("reading accounts", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot read accounts"})
		return
	}
	if !unclaimed {
		writeJSON(w, http.StatusConflict, map[string]string{
			"error": "this deployment already has accounts; sign in, or have an administrator add yours"})
		return
	}

	var request struct {
		Token    string `json:"token"`
		User     string `json:"user"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&request); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed request"})
		return
	}
	if !a.setup.Matches(request.Token) {
		slog.Warn("a claim was refused: wrong token", "user", request.User)
		writeJSON(w, http.StatusForbidden, map[string]string{
			"error": "that is not this deployment's token; it is printed in the server's log"})
		return
	}
	if strings.TrimSpace(request.User) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "an account needs a name"})
		return
	}

	password := request.Password
	generated := false
	if password == "" {
		password, generated = auth.GeneratePassword(), true
	}
	// The first account administers and sees everything: there is nobody
	// else to give it less, and a deployment whose only account cannot open
	// the console is a deployment that needs a shell again.
	if err := a.accounts.Put(r.Context(), request.User, auth.ScopeEverything, auth.RoleAdmin, password); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	slog.Info("deployment claimed", "user", request.User)
	a.record(r.Context(), auth.Event{
		Actor: request.User, Action: auth.ActionClaim, Address: clientAddress(r),
		Detail: "the first account of this deployment",
	})

	out := map[string]any{"user": request.User, "scope": auth.ScopeEverything, "role": auth.RoleAdmin}
	if generated {
		out["password"] = password
	}
	writeJSON(w, http.StatusOK, out)
}

// unclaimed reports whether this deployment has no account at all.
func (a *server) unclaimed(r *http.Request) (bool, error) {
	existing, err := a.accounts.List(r.Context())
	if err != nil {
		return false, err
	}
	return len(existing) == 0, nil
}
