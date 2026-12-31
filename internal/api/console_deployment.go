package api

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"xdos/internal/auth"
	"xdos/internal/console"
	"xdos/internal/rls"
	"xdos/internal/source"
)

const (
	// How many collected records are read for the census, and how many of
	// them are shown. The same shape as a dry run, and for the same reason:
	// a mapping that holds for five records and fails on the sixth is what
	// this is here to catch.
	storedProbeRecords = 200
	storedShowRecords  = 5

	// A staging model is sql somebody wrote and reads again; anything larger
	// than this is not a model, and the page would not render it anyway.
	maxModelSize = 512 << 10
)

// consoleRecords is what this deployment has actually collected for one
// entity, and the declared mapping read against it. The dry run asks the
// source system; this asks the rows that came back from it, which is the
// question after a collection rather than before one — and it calls nothing
// and writes nothing.
func (a *server) consoleRecords(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.admin(w, r); !ok {
		return
	}
	entity, err := source.ParseEntity(r.URL.Query().Get("entity"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	stored, err := a.collection.Sample(r.Context(), a.collectsAs(r.Context()), string(entity), storedProbeRecords)
	if err != nil {
		slog.Error("reading collected records", "entity", entity, "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot read the collected records"})
		return
	}

	// The key goes in beside the payload, as it does for a dry run: a mapping
	// that reads the record's identity reads it from the key, and a probe
	// given the payload alone reported that column missing from every row.
	sample := make([]console.SampleRecord, 0, len(stored))
	shown := make([]map[string]any, 0, storedShowRecords)
	for i, record := range stored {
		var payload any
		if err := json.Unmarshal(record.Payload, &payload); err != nil {
			payload = string(record.Payload)
		}
		sample = append(sample, console.SampleRecord{ExternalID: record.ExternalID, Payload: payload})
		if i < storedShowRecords {
			shown = append(shown, map[string]any{"externalId": record.ExternalID, "payload": payload})
		}
	}

	body, origin, _, err := a.effectiveConfig(r.Context())
	if err != nil {
		slog.Error("reading source configuration", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot read source configuration"})
		return
	}
	var fields []console.FieldRef
	for _, declared := range a.describe(r.Context(), body, origin).Entities {
		if declared.Name == string(entity) {
			fields = declared.Fields
			break
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"entity":   string(entity),
		"probed":   len(sample),
		"showing":  len(shown),
		"payloads": shown,
		"fields":   console.ProbeFields(fields, sample),
		"keys":     console.Keys(fields, sample),
	})
}

// consoleModels lists the sql this deployment wrote itself — the staging
// models for payloads no declaration can describe, and the macros that say
// what its system means. They are the one part of a deployment that is still
// a file, mounted read-only, and until this they were the one part an
// operator could not see without a shell on the host.
func (a *server) consoleModels(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.admin(w, r); !ok {
		return
	}
	root := a.sourceFolder()
	out := map[string]any{"root": root, "files": []any{}}

	// What the build reads is the saved model where there is one and the
	// folder's file otherwise, so the listing is that: one entry per path,
	// saying which of the two it is, and whether a folder file sits behind
	// a saved one.
	saved := map[string]console.Model{}
	if a.models != nil {
		current, err := a.models.Current(r.Context())
		if err != nil {
			slog.Error("reading saved models", "error", err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot read saved models"})
			return
		}
		saved = current
	}

	want := r.URL.Query().Get("file")
	files := map[string]map[string]any{}
	for _, kind := range []string{"models", "macros"} {
		dir := filepath.Join(root, kind)
		entries, err := os.ReadDir(dir)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			slog.Error("reading the deployment's sql", "dir", dir, "error", err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot read this deployment's sql"})
			return
		}
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
				continue
			}
			info, err := entry.Info()
			if err != nil {
				continue
			}
			path := kind + "/" + entry.Name()
			file := map[string]any{
				"path":       path,
				"kind":       kind,
				"origin":     "folder",
				"bytes":      info.Size(),
				"modifiedAt": info.ModTime().UTC().Format(time.RFC3339),
			}
			// One file's text at a time, and only when asked for: a
			// deployment's staging layer is a few hundred kilobytes of sql
			// that nobody reads all of at once. What every file is read for
			// is the entities it reads, which is a line of it: the console
			// cannot tell from a collected entity which table is built from
			// it — eleven ledger entities become one table named after
			// neither — and the model saying so is the only record of it.
			if info.Size() <= maxModelSize {
				if body, err := os.ReadFile(filepath.Join(dir, entry.Name())); err == nil {
					if reads := console.Reads(string(body)); len(reads) > 0 {
						file["reads"] = reads
					}
					if want == path {
						file["body"] = string(body)
					}
				}
			}
			files[path] = file
		}
	}
	for _, m := range saved {
		if m.Withdrawn {
			continue
		}
		path := modelDir(m.Kind) + "/" + m.FileName()
		file := map[string]any{
			"path":       path,
			"kind":       modelDir(m.Kind),
			"origin":     "saved",
			"bytes":      len(m.Body),
			"modifiedAt": m.SavedAt.UTC().Format(time.RFC3339),
			"version":    m.Version,
			"savedBy":    m.SavedBy,
			"note":       m.Note,
		}
		if _, inFolder := files[path]; inFolder {
			file["alsoInFolder"] = true
		}
		if reads := console.Reads(m.Body); len(reads) > 0 {
			file["reads"] = reads
		}
		if want == path {
			file["body"] = m.Body
		}
		files[path] = file
	}
	listed := make([]map[string]any, 0, len(files))
	for _, file := range files {
		listed = append(listed, file)
	}
	sort.Slice(listed, func(i, j int) bool { return listed[i]["path"].(string) < listed[j]["path"].(string) })
	if len(listed) > 0 {
		out["files"] = listed
	}
	writeJSON(w, http.StatusOK, out)
}

// consoleExport writes this deployment's configuration and its rules as a zip
// the operator's browser saves. It is `xdos config export` without a shell on
// the host: the thing a deployment is, in the form another one can be brought
// up from.
//
// No secret is in it. The values a configuration names stay where they are,
// which is the whole reason they were taken out of the body in the first
// place.
func (a *server) consoleExport(w http.ResponseWriter, r *http.Request) {
	session, ok := a.admin(w, r)
	if !ok {
		return
	}
	body, origin, version, err := a.effectiveConfig(r.Context())
	if err != nil {
		slog.Error("reading source configuration", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot read source configuration"})
		return
	}
	rules, err := a.rules.Current(r.Context())
	if err != nil {
		slog.Error("reading rules", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot read rules"})
		return
	}
	declared, err := a.ruleColumns()
	if err != nil {
		slog.Error("reading the rule declaration", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot read what rules this build declares"})
		return
	}

	name := a.collectsAs(r.Context())
	if name == "" {
		// A deployment that has saved no configuration has no source name
		// yet. It still has a name — the one it is deployed under — and a
		// file called "-2026-09-24.zip" helps nobody.
		name = a.cfg.Tenant
	}
	stamp := time.Now().UTC().Format("2006-01-02")
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name+"-"+stamp+".zip"))

	// Written straight to the response: this is a few hundred kilobytes at
	// most, and a failure halfway is a truncated download rather than
	// anything to undo.
	out := zip.NewWriter(w)
	defer out.Close()

	if body != "" {
		file, err := out.Create("source.yml")
		if err == nil {
			_, err = file.Write([]byte(body))
		}
		if err != nil {
			slog.Error("writing the export", "error", err)
			return
		}
	}
	for _, rule := range sortedRuleNames(rules) {
		file, err := out.Create("seeds/" + rule + ".csv")
		if err != nil {
			slog.Error("writing the export", "error", err)
			return
		}
		if err := rules[rule].WriteCSV(file, declared[rule]); err != nil {
			slog.Error("writing the export", "rule", rule, "error", err)
			return
		}
	}
	readme, err := out.Create("README.txt")
	if err == nil {
		where := origin
		if version != nil {
			where = fmt.Sprintf("version %d, saved by %s on %s", version.Version, version.SavedBy,
				version.SavedAt.UTC().Format(time.RFC3339))
		}
		_, err = fmt.Fprintf(readme, `%s, exported %s

source.yml   the configuration this deployment collects on (%s)
seeds/*.csv  the business rules in force, newest version of each

No credential is in this file. The values source.yml names as ${...} are
stored in the deployment's own database and are not exported; the deployment
this is carried to is given them again, from its console or its environment.

Bring another deployment up from it with:  xdos config import --from <dir>
`, name, stamp, where)
	}
	if err != nil {
		slog.Error("writing the export", "error", err)
	}
	a.record(r.Context(), auth.Event{
		Actor: session.UserID, Action: auth.ActionConfigExport, Target: name,
		Detail: fmt.Sprintf("%d rules, no credentials", len(rules)),
	})
}

// consoleStorage is how much room this deployment takes, table by table. The
// collected rows are the part that only grows — nothing deletes from them, by
// design — so the question this answers is how long the disk will last.
func (a *server) consoleStorage(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.admin(w, r); !ok {
		return
	}
	sizes, err := a.collection.Sizes(r.Context())
	if err != nil {
		slog.Error("reading storage sizes", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot read how much room this deployment takes"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"database": sizes.Database,
		"records":  sizes.Records,
		"core":     sizes.Core,
		"staging":  sizes.Staging,
		"log":      sizes.Log,
		// What this deployment was told is too large, if anybody said. There
		// is no pruning behind it and deliberately so: the collected rows are
		// the one state nothing can rebuild, and what an operator needs is to
		// be told in time, not to have rows removed on their behalf.
		"warnAt": a.cfg.StorageWarn,
	})
}

// consoleScope is what this service can verify about row filtering from
// inside its own container: the semantic layer's model, which ships in the
// image, and the settings it is running with.
//
// What it cannot check is stated rather than left out. The compose file and
// the deployment's env file are on the host, and a check that silently ran
// against nothing would read as a pass — which is the failure this whole
// group exists to catch.
func (a *server) consoleScope(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.admin(w, r); !ok {
		return
	}

	type reported struct {
		Group  string `json:"group"`
		Status string `json:"status"`
		Name   string `json:"name"`
		Detail string `json:"detail,omitempty"`
	}
	out := []reported{}
	ok := true
	add := func(report *rls.Report) {
		for _, check := range report.Checks {
			out = append(out, reported{
				Group: check.Group, Status: string(check.Status), Name: check.Name, Detail: check.Detail,
			})
			if check.Status == rls.Fail {
				ok = false
			}
		}
	}

	// The settings this process is actually running with, rather than a file
	// somebody may have edited since it started.
	env := map[string]string{}
	for _, entry := range os.Environ() {
		if name, value, found := strings.Cut(entry, "="); found {
			env[name] = value
		}
	}
	add(rls.VerifySettings(env, a.cfg.Tenant))
	root := a.cubeRoot
	if root == "" {
		root = cubeModelRoot
	}
	add(rls.VerifySemanticLayer(root))

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     ok,
		"checks": out,
		// Named so the page can say what is missing rather than implying it
		// was checked: these read the host's files.
		"notHere": []string{"the compose file's published ports", "the deployment's env file as a file"},
		"command": "xdos rls verify --tenant " + a.cfg.Tenant,
	})
}

// cubeModelRoot is where the semantic layer's model sits in this image. The
// verifier reads <root>/cube/model and <root>/cube/scope.js.
const cubeModelRoot = "/"

// stagingSchema is where the transform layer builds the staging models. It
// is the project's own setting and the same for every deployment.
const stagingSchema = "stg"

// consoleStaging reports the staging columns that hold nothing at all.
//
// This is the one silent failure the rest of the system cannot report. A
// declared mapping is read against the records by the dry run and by the
// stored-records page; a hand-written model has no declaration to read, and a
// column name spelled wrong in one produces a column of nulls, a build that
// succeeds, and a tile that is empty with nothing saying why.
//
// A column can be empty for an innocent reason too — the source has no such
// field — so this reports rather than refuses, and the page says both.
func (a *server) consoleStaging(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.admin(w, r); !ok {
		return
	}
	tables, err := a.collection.StagingColumns(r.Context(), stagingSchema)
	if err != nil {
		slog.Error("reading the staging layer", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot read the staging layer"})
		return
	}
	if tables == nil {
		tables = []console.StagingTable{}
	}
	empty := 0
	for _, table := range tables {
		empty += len(table.Empty)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"schema": stagingSchema,
		"tables": tables,
		"empty":  empty,
	})
}
