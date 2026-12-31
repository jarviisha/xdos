package api

import (
	"log/slog"
	"net/http"
	"strconv"

	"xdos/internal/auth"
)

const (
	// How many events a page of the log carries. Enough that a morning's
	// work is one page, and the page asks for the next when it is scrolled.
	auditPageLimit = 100
	auditMaxLimit  = 500
)

// consoleAudit is what was done to this deployment and by whom: sign-ins,
// the accounts, the secrets, the configuration and the rules. The
// configuration and the rules keep their own versions; this is the other
// half of the question, and the only record of what keeps no version.
func (a *server) consoleAudit(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.admin(w, r); !ok {
		return
	}
	if a.audit == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "this deployment keeps no log"})
		return
	}

	limit := auditPageLimit
	if asked := r.URL.Query().Get("limit"); asked != "" {
		parsed, err := strconv.Atoi(asked)
		if err != nil || parsed <= 0 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "limit is a number of events"})
			return
		}
		limit = min(parsed, auditMaxLimit)
	}
	var before int64
	if asked := r.URL.Query().Get("before"); asked != "" {
		parsed, err := strconv.ParseInt(asked, 10, 64)
		if err != nil || parsed < 0 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "before is an event id"})
			return
		}
		before = parsed
	}

	events, err := a.audit.Recent(r.Context(), limit, before, r.URL.Query().Get("action"))
	if err != nil {
		slog.Error("reading the log", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot read the log"})
		return
	}
	if events == nil {
		events = []auth.Event{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"contract": ConsoleContract,
		"events":   events,
		// What was asked for, so the page can tell a full page — which may
		// have more behind it — from the last one.
		"limit": limit,
		// What the log can hold, so the page can offer the filter without
		// keeping its own copy of the list.
		"actions": auth.Actions,
	})
}

// noted renders a note for an event's detail, or nothing when there is none.
func noted(note string) string {
	if note == "" {
		return ""
	}
	return " — " + note
}
