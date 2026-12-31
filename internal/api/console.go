package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"xdos/internal/auth"
	"xdos/internal/console"
	"xdos/internal/source"
)

// ConsoleContract is the version of the shape the console page is built
// against. Unlike the query vocabulary, this one counts every change, not
// only breaking ones: the console's whole job is to show and set what the
// binary understands, so a page built before a field existed is a page that
// silently drops it.
//
// The page sends the number it was built with; a mismatch tells the operator
// to reload rather than letting them configure a source through a form that
// is missing a box.
const ConsoleContract = 22

// collection is the part of the run history the api uses, named at the
// consumer so that handler tests need no database.
type collection interface {
	Entities(ctx context.Context, source string, declared []string) ([]console.Entity, error)
	Counts(ctx context.Context, source string) (map[string]int64, error)
	Requests(ctx context.Context, limit int) ([]console.Request, error)
	Runs(ctx context.Context, limit int) ([]console.NamedRun, error)
	Request(ctx context.Context, entities []string, full bool, by string) (console.Request, error)
	Sample(ctx context.Context, source, entity string, limit int) ([]console.Collected, error)
	Sizes(ctx context.Context) (console.Storage, error)
	StagingColumns(ctx context.Context, schema string) ([]console.StagingTable, error)
}

// builds is the record of transform runs the console reads and adds to.
// Named at the consumer like every other store, so the handlers can be
// tested without a database.
type builds interface {
	Recent(ctx context.Context, limit int) ([]console.Build, error)
	Request(ctx context.Context, by, note string) (console.Build, error)
	State(ctx context.Context) (console.BuildState, error)
}

const (
	// How many builds the activity list carries. A build is one row a day
	// on a quiet deployment and a handful on a busy one.
	consoleBuildLimit = 20

	// How much history the activity list carries. Long enough to cover a
	// night of scheduled runs across every entity, short enough to render.
	consoleRunLimit     = 60
	consoleRequestLimit = 20

	// A request names entities, not payloads. Anything larger is a mistake or
	// an attempt at one.
	maxRunRequestBody = 4 << 10

	// How long a reading of the row counts is reused. Counting reads the
	// whole records table, and the answer changes only when a collection
	// run lands — which is measured in tens of minutes, not seconds.
	countsTTL = time.Minute
)

// consoleOverview says what this deployment collects from and what has
// arrived. It reads the configuration file on every request rather than at
// startup, so an operator who fixes a broken file sees it fixed on reload
// instead of after a restart.
func (a *server) consoleOverview(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.admin(w, r); !ok {
		return
	}
	body, origin, _, err := a.effectiveConfig(r.Context())
	if err != nil {
		slog.Error("reading source configuration", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot read source configuration"})
		return
	}
	info := a.describe(r.Context(), body, origin)
	entities, err := a.collection.Entities(r.Context(), a.collectsAs(r.Context()), info.EntityNames())
	if err != nil {
		slog.Error("reading collection state", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot read collection state"})
		return
	}
	out := map[string]any{
		"contract": ConsoleContract,
		"tenant":   a.cfg.Tenant,
		"source":   info,
		"origin":   origin,
		"entities": entities,
		// Whether a failed run or build reaches anybody who is not looking
		// at this page. The api sends nothing itself; what it knows is
		// whether the collector and the build step were given somewhere to
		// send to.
		"alerts": a.cfg.AlertWebhook != "",
	}
	// What was collected is only half of what the operator came to find out:
	// nothing they save moves a figure until a build reads it. A deployment
	// whose build log cannot be read still answers the rest of the page —
	// the band is a sentence about the figures, not the page itself.
	if a.builds != nil {
		state, err := a.builds.State(r.Context())
		if err != nil {
			slog.Error("reading build state", "error", err)
		} else {
			out["state"] = state
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// consoleCounts is how many rows each entity holds. Its own request, and the
// only slow one: the page is drawn from the overview and fills this column in
// when it arrives, so a deployment with millions of rows still opens at once.
func (a *server) consoleCounts(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.admin(w, r); !ok {
		return
	}
	counts, err := a.entityCounts(r.Context())
	if err != nil {
		slog.Error("counting records", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot count records"})
		return
	}
	writeJSON(w, http.StatusOK, counts)
}

// entityCounts serialises the readers and reuses a recent answer, so a burst
// of requests costs one scan of the table rather than one each.
func (a *server) entityCounts(ctx context.Context) (map[string]int64, error) {
	a.counts.mu.Lock()
	defer a.counts.mu.Unlock()

	if a.counts.value != nil && time.Since(a.counts.readAt) < countsTTL {
		return a.counts.value, nil
	}
	counts, err := a.collection.Counts(ctx, a.collectsAs(ctx))
	if err != nil {
		return nil, err
	}
	a.counts.value = counts
	a.counts.readAt = time.Now()
	return counts, nil
}

// consoleActivity is the part of the page that moves: what has been asked for
// and what the collector has logged. It is split from the overview because
// the page polls this one and the overview counts rows.
func (a *server) consoleActivity(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.admin(w, r); !ok {
		return
	}
	requests, err := a.collection.Requests(r.Context(), consoleRequestLimit)
	if err != nil {
		slog.Error("reading run requests", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot read run requests"})
		return
	}
	runs, err := a.collection.Runs(r.Context(), consoleRunLimit)
	if err != nil {
		slog.Error("reading run log", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot read run log"})
		return
	}
	out := map[string]any{
		"contract": ConsoleContract,
		"requests": requests,
		"runs":     runs,
	}
	if a.builds != nil {
		recent, err := a.builds.Recent(r.Context(), consoleBuildLimit)
		if err != nil {
			slog.Error("reading builds", "error", err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot read builds"})
			return
		}
		out["builds"] = recent
	}
	writeJSON(w, http.StatusOK, out)
}

// requestRun records a collection run for the scheduled job to claim. The api
// does not start one: the only way a web service could reach the host's
// container runtime is a way in for anything else that reaches the web
// service.
func (a *server) requestRun(w http.ResponseWriter, r *http.Request) {
	session, ok := a.admin(w, r)
	if !ok {
		return
	}
	var body struct {
		Entities []string `json:"entities"`
		Full     bool     `json:"full"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRunRequestBody)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed request"})
		return
	}
	// Checked here rather than left to the run: an entity outside the shared
	// vocabulary would be written as rows nothing downstream reads, and the
	// operator would learn of it from an empty table hours later.
	for _, name := range body.Entities {
		if _, err := source.ParseEntity(name); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
	}

	queued, err := a.collection.Request(r.Context(), body.Entities, body.Full, session.UserID)
	if err != nil {
		if errors.Is(err, console.ErrAlreadyQueued) {
			writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
			return
		}
		slog.Error("queueing run", "user", session.UserID, "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot queue run"})
		return
	}
	slog.Info("run requested", "user", session.UserID, "entities", body.Entities, "full", body.Full, "id", queued.ID)
	a.record(r.Context(), auth.Event{
		Actor: session.UserID, Action: auth.ActionRunRequest,
		Target: strings.Join(body.Entities, ","),
		Detail: fmt.Sprintf("request %d%s", queued.ID, map[bool]string{true: ", the whole period"}[body.Full]),
	})
	writeJSON(w, http.StatusCreated, queued)
}

// countsCache holds the last reading of the row counts and serialises the
// readers behind it.
type countsCache struct {
	mu     sync.Mutex
	readAt time.Time
	value  map[string]int64
}

// accounts is the part of the account store the console uses, named at the
// consumer like the rest.
type accounts interface {
	Get(ctx context.Context, id string) (auth.User, bool, error)
	List(ctx context.Context) ([]auth.User, error)
	Put(ctx context.Context, id, branchScope, role, password string) error
	Remove(ctx context.Context, id string) (bool, error)
}

// account is one account as the console shows it. Nothing here could verify a
// password: the store does not return the hash and this does not ask for it.
type account struct {
	User      string    `json:"user"`
	Scope     string    `json:"scope"`
	Role      string    `json:"role"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// consoleAccounts lists who can sign in to this deployment. Accounts are per
// database and never copied between them, so this is the whole list.
func (a *server) consoleAccounts(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.admin(w, r); !ok {
		return
	}
	users, err := a.accounts.List(r.Context())
	if err != nil {
		slog.Error("listing accounts", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot list accounts"})
		return
	}
	out := make([]account, 0, len(users))
	for _, u := range users {
		out = append(out, account{User: u.ID, Scope: u.BranchScope, Role: u.Role, CreatedAt: u.CreatedAt, UpdatedAt: u.UpdatedAt})
	}
	writeJSON(w, http.StatusOK, out)
}

// putConsoleAccount creates an account or replaces the scope, role and
// password of one that exists. A password is generated unless one is given, and a
// generated one is in the response because this is the only time it exists in
// readable form.
func (a *server) putConsoleAccount(w http.ResponseWriter, r *http.Request) {
	session, ok := a.admin(w, r)
	if !ok {
		return
	}
	name := r.PathValue("user")
	var body struct {
		Scope    string `json:"scope"`
		Role     string `json:"role"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxCredentialBody)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed request"})
		return
	}

	// Demoting the last administrator locks every administrator out of this
	// page, and the way back is a shell on the host. Refused here, where
	// somebody is still able to read the refusal.
	if body.Role != auth.RoleAdmin {
		orphaned, err := a.wouldLeaveNoAdministrator(r.Context(), name)
		if err != nil {
			slog.Error("listing accounts", "error", err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot list accounts"})
			return
		}
		if orphaned {
			writeJSON(w, http.StatusConflict, map[string]string{"error": "this is the last administrator; make another account one first"})
			return
		}
	}

	password, generated := body.Password, false
	if password == "" {
		password, generated = auth.GeneratePassword(), true
	}
	if err := a.accounts.Put(r.Context(), name, body.Scope, body.Role, password); err != nil {
		// Every refusal from the store names what is wrong with the account
		// rather than that something is: the operator is fixing a form.
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	slog.Info("account written", "by", session.UserID, "user", name, "scope", body.Scope, "role", body.Role, "generated", generated)
	a.record(r.Context(), auth.Event{
		Actor: session.UserID, Action: auth.ActionAccountWrite, Target: name,
		Detail: "scope " + body.Scope + ", role " + body.Role + map[bool]string{true: ", password generated"}[generated],
	})
	out := map[string]any{"user": name, "scope": body.Scope, "role": body.Role}
	if generated {
		out["password"] = password
	}
	writeJSON(w, http.StatusOK, out)
}

// deleteConsoleAccount removes an account. Sessions already issued are signed
// rather than stored, so one stays valid until it expires: this closes the
// door, it does not empty the building.
func (a *server) deleteConsoleAccount(w http.ResponseWriter, r *http.Request) {
	session, ok := a.admin(w, r)
	if !ok {
		return
	}
	name := r.PathValue("user")
	if name == session.UserID {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "an account cannot remove itself"})
		return
	}
	orphaned, err := a.wouldLeaveNoAdministrator(r.Context(), name)
	if err != nil {
		slog.Error("listing accounts", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot list accounts"})
		return
	}
	if orphaned {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "this is the last administrator; make another account one first"})
		return
	}

	removed, err := a.accounts.Remove(r.Context(), name)
	if err != nil {
		slog.Error("removing account", "user", name, "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot remove account"})
		return
	}
	if !removed {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such account"})
		return
	}
	slog.Info("account removed", "by", session.UserID, "user", name)
	a.record(r.Context(), auth.Event{Actor: session.UserID, Action: auth.ActionAccountRemove, Target: name})
	w.WriteHeader(http.StatusNoContent)
}

// wouldLeaveNoAdministrator reports whether taking this account out of the
// administrators would leave none at all.
func (a *server) wouldLeaveNoAdministrator(ctx context.Context, name string) (bool, error) {
	users, err := a.accounts.List(ctx)
	if err != nil {
		return false, err
	}
	for _, u := range users {
		if u.Role == auth.RoleAdmin && u.ID != name {
			return false, nil
		}
	}
	// An account that does not exist yet takes nothing away; one that is not
	// an administrator does not either.
	for _, u := range users {
		if u.ID == name {
			return u.Role == auth.RoleAdmin, nil
		}
	}
	return false, nil
}
