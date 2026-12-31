package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"xdos/internal/auth"
	"xdos/internal/console"
)

// maxBuildRequestBody bounds a build request. It carries a note and nothing
// else.
const maxBuildRequestBody = 4 << 10

// requestBuild records a rebuild of the transform layer for the scheduled job
// to claim. Like a collection run, nothing starts here: the api cannot reach
// the host's container runtime, and giving it a way to would be giving one to
// whatever reaches the api.
func (a *server) requestBuild(w http.ResponseWriter, r *http.Request) {
	session, ok := a.admin(w, r)
	if !ok {
		return
	}
	if a.builds == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "this deployment keeps no build log"})
		return
	}

	var body struct {
		Note string `json:"note"`
	}
	if r.ContentLength > 0 {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBuildRequestBody)).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed request"})
			return
		}
	}

	queued, err := a.builds.Request(r.Context(), session.UserID, body.Note)
	if errors.Is(err, console.ErrAlreadyQueued) {
		// Two builds in a row help nobody: the second would read exactly
		// what the first has just built.
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	if err != nil {
		slog.Error("queueing a build", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot queue a build"})
		return
	}
	slog.Info("build requested", "user", session.UserID, "build", queued.ID)
	a.record(r.Context(), auth.Event{
		Actor: session.UserID, Action: auth.ActionBuildRequest,
		Target: fmt.Sprintf("build %d", queued.ID), Detail: body.Note,
	})
	writeJSON(w, http.StatusOK, queued)
}
