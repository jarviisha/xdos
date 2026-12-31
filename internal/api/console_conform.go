package api

import (
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"xdos/internal/contract"
)

// checkDeployment is the acceptance gate, asked of a running deployment
// rather than of a repository.
//
// It used to be a step in the project's own checks, which worked only while a
// source was a folder somebody committed. A deployment's source is its own
// now — saved in its database, with the sql it wrote itself in a folder it
// mounts — so the question "does this deployment provide what the cockpit
// needs" can only be answered here, by the deployment, about itself.
func (a *server) checkDeployment(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.admin(w, r); !ok {
		return
	}

	// What it provides is read from the models it has and the fields its
	// configuration declares, so the configuration in force is written where
	// the check can read it, exactly as a build would.
	body, _, _, err := a.effectiveConfig(r.Context())
	if err != nil {
		slog.Error("reading source configuration", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot read source configuration"})
		return
	}

	folder := a.sourceFolder()
	dir, err := os.MkdirTemp("", "conform")
	if err != nil {
		slog.Error("checking the deployment", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot check this deployment"})
		return
	}
	defer os.RemoveAll(dir)

	// The folder is read-only to this service and the configuration in force
	// may not be the file in it, so the check reads a copy: the models and
	// rules as they are, and the configuration as it is saved.
	if err := linkInto(folder, dir); err != nil {
		slog.Error("checking the deployment", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot read this deployment's folder"})
		return
	}
	if body != "" {
		if err := os.WriteFile(filepath.Join(dir, "source.yml"), []byte(body), 0o600); err != nil {
			slog.Error("checking the deployment", "error", err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot check this deployment"})
			return
		}
	}
	// And the sql saved from the console, over the folder's, as the build
	// reads it: a model saved here provides its entity as much as a file.
	if a.models != nil {
		saved, err := a.models.Current(r.Context())
		if err != nil {
			slog.Error("checking the deployment", "error", err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot read saved models"})
			return
		}
		if err := savedInto(saved, dir); err != nil {
			slog.Error("checking the deployment", "error", err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot check this deployment"})
			return
		}
	}

	declaration, err := contract.FindSeeds("")
	if err != nil {
		slog.Error("checking the deployment", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot read what rules this build declares"})
		return
	}
	rules, err := contract.DeclaredSeeds(declaration)
	if err != nil {
		slog.Error("checking the deployment", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	checks, err := contract.ConformSource(dir, rules)
	if err != nil {
		slog.Error("checking the deployment", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	type reported struct {
		OK     bool     `json:"ok"`
		Name   string   `json:"name"`
		Detail string   `json:"detail,omitempty"`
		Code   string   `json:"code,omitempty"`
		Items  []string `json:"items,omitempty"`
	}
	out := make([]reported, 0, len(checks))
	accepted := true
	for _, c := range checks {
		out = append(out, reported{OK: c.OK, Name: c.Name, Detail: c.Detail, Code: c.Code, Items: c.Items})
		accepted = accepted && c.OK
	}

	// The same reading, turned into what an implementer asks: which entities
	// this source has, what each core table still wants, and what the next
	// thing to map would earn. The gate answers whether the deployment is
	// acceptable; this answers what it is missing and what that costs.
	source, err := contract.ReadSource(dir)
	if err != nil {
		slog.Error("checking the deployment", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot read this deployment's folder"})
		return
	}
	provides := source.Provides()

	type entity struct {
		Name string `json:"name"`
		From string `json:"from,omitempty"`
	}
	from := map[string]string{}
	for _, e := range source.Models {
		from[e] = "model"
	}
	for _, e := range source.Fields {
		if from[e] == "" {
			from[e] = "fields"
		}
	}
	entities := make([]entity, 0, len(contract.Entities))
	for _, name := range contract.Entities {
		entities = append(entities, entity{Name: name, From: from[name]})
	}

	type alternative struct {
		Entities []string `json:"entities"`
		Derives  string   `json:"derives,omitempty"`
	}
	type table struct {
		Name         string        `json:"name"`
		Kind         string        `json:"kind"`
		Cube         string        `json:"cube,omitempty"`
		Built        bool          `json:"built"`
		Missing      []string      `json:"missing,omitempty"`
		Alternatives []alternative `json:"alternatives"`
	}
	states := contract.Coverage(provides, source.Derives)
	tables := make([]table, 0, len(states))
	for _, state := range states {
		alts := make([]alternative, 0, len(state.Alternatives))
		for _, alt := range state.Alternatives {
			alts = append(alts, alternative{Entities: alt.Entities, Derives: alt.Derives})
		}
		tables = append(tables, table{
			Name: state.Name, Kind: state.Kind, Cube: state.Cube,
			Built: state.Built, Missing: state.Missing, Alternatives: alts,
		})
	}

	type unlock struct {
		Name   string   `json:"name"`
		Tables []string `json:"tables"`
		Alone  bool     `json:"alone"`
	}
	unlocks := []unlock{}
	for _, u := range contract.Unlocks(provides, source.Derives) {
		unlocks = append(unlocks, unlock{Name: u.Name, Tables: u.Tables, Alone: u.Alone})
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"accepted": accepted,
		"checks":   out,
		"entities": entities,
		"derives":  source.Derives,
		"tables":   tables,
		"unlocks":  unlocks,
	})
}

// sourceFolder is where this deployment keeps what it wrote itself.
func (a *server) sourceFolder() string {
	if sql := os.Getenv("XDOS_SOURCE_SQL"); sql != "" {
		return sql
	}
	if a.cfg.SourceConfig != "" {
		return filepath.Dir(a.cfg.SourceConfig)
	}
	return "/data/sources"
}

// linkInto copies a source folder's shape into a directory this service can
// write: the models, the macros and the rules, one level of folders, nothing
// followed further. A deployment's folder is mounted read-only on purpose.
func linkInto(from, to string) error {
	entries, err := os.ReadDir(from)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		// A hidden file is never part of a source's declared shape, and a
		// deployment's folder is where that deployment keeps its own things
		// — its .env among them, readable by nobody but its owner. This
		// service runs as nobody and mounts the folder read-only, so
		// reading one fails; copying what the check does not read in order
		// to fail on it is how the whole check stopped working.
		if strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		src, dst := filepath.Join(from, entry.Name()), filepath.Join(to, entry.Name())
		if !entry.IsDir() {
			body, err := os.ReadFile(src)
			if err != nil {
				return err
			}
			if err := os.WriteFile(dst, body, 0o600); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(dst, 0o700); err != nil {
			return err
		}
		if err := linkInto(src, dst); err != nil {
			return err
		}
	}
	return nil
}

// writeUnder writes one file into a subfolder of a copied deployment folder,
// creating the subfolder on the way.
func writeUnder(dir, sub, name, body string) error {
	if err := os.MkdirAll(filepath.Join(dir, sub), 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, sub, name), []byte(body), 0o600)
}
