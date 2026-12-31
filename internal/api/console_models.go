package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"xdos/internal/auth"
	"xdos/internal/console"
	"xdos/internal/contract"
)

// sourceModels is the part of the saved-sql store the api uses.
type sourceModels interface {
	Current(ctx context.Context) (map[string]console.Model, error)
	History(ctx context.Context, kind, name string, limit int) ([]console.Model, error)
	Get(ctx context.Context, version int64) (*console.Model, error)
	Save(ctx context.Context, kind, name, body, by, note string) (console.Model, error)
	Withdraw(ctx context.Context, kind, name, by, note string) (console.Model, error)
}

const modelHistoryLimit = 50

// modelKind maps the path a file is listed under to the kind the store
// keeps, so the page speaks in folders and the store in what a file is.
func modelKind(dir string) (string, bool) {
	switch dir {
	case "models":
		return console.ModelStaging, true
	case "macros":
		return console.ModelMacro, true
	}
	return "", false
}

func modelDir(kind string) string {
	if kind == console.ModelMacro {
		return "macros"
	}
	return "models"
}

// writeModel saves one file of this deployment's own sql. A staging model is
// named for a staging entity and nothing else: a name outside the vocabulary
// would be a table nobody reads, built on every run.
//
// What is saved runs in the next build with the build's own rights. The
// checks here are the ones a file has to pass to be read at all; whether the
// sql is right is what the build says, and the console shows how it ended.
func (a *server) writeModel(w http.ResponseWriter, r *http.Request) {
	session, ok := a.admin(w, r)
	if !ok {
		return
	}
	kind, ok := modelKind(r.PathValue("kind"))
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "a model is under models/ or macros/"})
		return
	}
	name := strings.TrimSuffix(r.PathValue("name"), ".sql")
	var body struct {
		Body string `json:"body"`
		Note string `json:"note"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, console.MaxModelBytes+4096)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed request"})
		return
	}
	if kind == console.ModelStaging {
		entity := strings.TrimPrefix(name, "stg_")
		if !strings.HasPrefix(name, "stg_") || !contract.Known(entity) {
			writeJSON(w, http.StatusBadRequest, map[string]string{
				"error": name + " is not stg_<entity> for a staging entity of the contract; the entities are " + strings.Join(contract.Entities, ", ")})
			return
		}
	}

	saved, err := a.models.Save(r.Context(), kind, name, body.Body, session.UserID, body.Note)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	slog.Info("model saved", "user", session.UserID, "kind", kind, "name", name, "version", saved.Version, "bytes", len(body.Body))
	a.record(r.Context(), auth.Event{
		Actor: session.UserID, Action: auth.ActionModelSave, Target: modelDir(kind) + "/" + saved.FileName(),
		Detail: "version " + strconv.FormatInt(saved.Version, 10) + noted(body.Note),
	})
	saved.Body = ""
	writeJSON(w, http.StatusOK, saved)
}

// withdrawModel takes a saved name back out: the build reads nothing saved
// for it from the next run, and the folder's file if there is one. The
// versions before stay readable, so this is a version too.
func (a *server) withdrawModel(w http.ResponseWriter, r *http.Request) {
	session, ok := a.admin(w, r)
	if !ok {
		return
	}
	kind, ok := modelKind(r.PathValue("kind"))
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "a model is under models/ or macros/"})
		return
	}
	name := strings.TrimSuffix(r.PathValue("name"), ".sql")
	note := r.URL.Query().Get("note")

	current, err := a.models.Current(r.Context())
	if err != nil {
		slog.Error("reading saved models", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot read saved models"})
		return
	}
	if m, saved := current[kind+"/"+name]; !saved || m.Withdrawn {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "nothing saved under that name; a file in the folder is the host's to remove"})
		return
	}

	withdrawn, err := a.models.Withdraw(r.Context(), kind, name, session.UserID, note)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	slog.Info("model withdrawn", "user", session.UserID, "kind", kind, "name", name, "version", withdrawn.Version)
	a.record(r.Context(), auth.Event{
		Actor: session.UserID, Action: auth.ActionModelRemove, Target: modelDir(kind) + "/" + withdrawn.FileName(),
		Detail: "version " + strconv.FormatInt(withdrawn.Version, 10) + noted(note),
	})
	writeJSON(w, http.StatusOK, withdrawn)
}

// modelVersions lists the saves of one file, newest first.
func (a *server) modelVersions(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.admin(w, r); !ok {
		return
	}
	kind, ok := modelKind(r.PathValue("kind"))
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "a model is under models/ or macros/"})
		return
	}
	versions, err := a.models.History(r.Context(), kind, strings.TrimSuffix(r.PathValue("name"), ".sql"), modelHistoryLimit)
	if err != nil {
		slog.Error("reading model history", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot read history"})
		return
	}
	if versions == nil {
		versions = []console.Model{}
	}
	writeJSON(w, http.StatusOK, versions)
}

// modelVersion returns one save, body and all, for reading an old model
// against the current one and for saving it again.
func (a *server) modelVersion(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.admin(w, r); !ok {
		return
	}
	version, err := strconv.ParseInt(r.PathValue("version"), 10, 64)
	if err != nil || version <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "version is a number"})
		return
	}
	model, err := a.models.Get(r.Context(), version)
	if err != nil {
		slog.Error("reading model version", "version", version, "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot read version"})
		return
	}
	if model == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such version"})
		return
	}
	writeJSON(w, http.StatusOK, model)
}

// savedInto writes the saved, not withdrawn, models of a deployment into a
// copy of its folder, where a check reads them as the build would: over the
// folder's file of the same name.
func savedInto(models map[string]console.Model, dir string) error {
	for _, m := range models {
		if m.Withdrawn {
			continue
		}
		sub := "models"
		if m.Kind == console.ModelMacro {
			sub = "macros"
		}
		if err := writeUnder(dir, sub, m.FileName(), m.Body); err != nil {
			return err
		}
	}
	return nil
}
