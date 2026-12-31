package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"xdos/internal/auth"
	"xdos/internal/console"
	"xdos/internal/source"
	"xdos/internal/source/decl"
)

// sourceConfigs is the stored configuration and its history, named at the
// consumer like every other store the api uses.
type sourceConfigs interface {
	Current(ctx context.Context) (*console.Version, error)
	Oldest(ctx context.Context) (*console.Version, error)
	Get(ctx context.Context, version int64) (*console.Version, error)
	History(ctx context.Context, limit int) ([]console.Version, error)
	Save(ctx context.Context, body, by, note string, base *int64) (console.Version, error)
}

// sourceSecrets is the values a configuration names. Lookup is the only way to
// read one and no handler here calls it: what the console is shown is which
// names have a value, never the value.
type sourceSecrets interface {
	Names(ctx context.Context) ([]console.Secret, error)
	Set(ctx context.Context, name, value, by string) error
	Delete(ctx context.Context, name string) (bool, error)
	Lookup(ctx context.Context) (map[string]string, error)
}

const (
	// How many saves the history shows. Long enough to cover the day a
	// source is being brought up, when it is saved many times an hour.
	configHistoryLimit = 50

	// A dry run fetches one page and shows the first few records of it. The
	// page itself may be two hundred wide rows; what an operator is reading
	// is whether the fields are the ones they expected.
	dryRunRecords = 5

	// How many records of the page the declared mapping is read against. The
	// whole page where it is small, and a bounded part of a large one: a path
	// that names nothing shows up in the first dozen records, and a page of a
	// thousand wide rows is not worth walking twice to say so again.
	dryRunProbeRecords = 200

	// A source that has not answered in this long is not going to during a
	// request somebody is watching.
	dryRunTimeout = 60 * time.Second
)

// effectiveConfig is the configuration this deployment collects on: the saved
// one, or the file it falls back to. The body is empty for a source
// implemented in Go, which has neither.
func (a *server) effectiveConfig(ctx context.Context) (body string, origin string, version *console.Version, err error) {
	stored, err := a.configs.Current(ctx)
	if err != nil {
		return "", "", nil, err
	}
	if stored != nil {
		return stored.Body, "saved", stored, nil
	}
	if a.cfg.SourceConfig == "" {
		return "", "code", nil, nil
	}
	read, err := os.ReadFile(a.cfg.SourceConfig)
	if err != nil {
		// The file being unreadable is itself the answer the page needs.
		return "", "file", nil, nil
	}
	return string(read), "file", nil, nil
}

// collectsAs is the name this deployment stores its rows under: the one its
// first saved configuration gave it, and the environment's only while it has
// saved none. It is read once and kept, because it cannot change — the whole
// point of taking it from the first version is that every row ever written
// here agrees with it.
func (a *server) collectsAs(ctx context.Context) string {
	a.sourceOnce.Lock()
	defer a.sourceOnce.Unlock()
	if a.sourceName != "" {
		return a.sourceName
	}
	if a.configs == nil {
		return a.cfg.SourceName
	}
	if first, err := a.configs.Oldest(ctx); err == nil && first != nil {
		if cfg, err := decl.Parse([]byte(first.Body)); err == nil && cfg.Name != "" {
			a.sourceName = cfg.Name
			return a.sourceName
		}
	}
	return a.cfg.SourceName
}

// describe renders a configuration the way the console shows it, counting a
// stored secret as a value the deployment holds — because to the collector it
// is one, and saying which of the two supplies a name is the difference
// between a deployment that survives its environment file being rewritten and
// one that does not. The origin is carried through: a description that could
// not say where its text came from left the page naming no file and no
// version at all.
func (a *server) describe(ctx context.Context, body, origin string) console.SourceInfo {
	held := map[string]bool{}
	if stored, err := a.secrets.Names(ctx); err == nil {
		for _, secret := range stored {
			held[secret.Name] = true
		}
	}
	supplies := func(name string) string {
		if held[name] {
			return "stored"
		}
		if os.Getenv(name) != "" {
			return "env"
		}
		return ""
	}
	name := a.collectsAs(ctx)
	if body == "" {
		return console.Describe("", name, supplies)
	}
	info := console.DescribeBody([]byte(body), name, supplies)
	if origin == "file" {
		info.ConfigPath = a.cfg.SourceConfig
	}
	return info
}

// sourceConfig returns what the deployment collects on, where it came from,
// and what is wrong with it if anything.
func (a *server) sourceConfig(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.admin(w, r); !ok {
		return
	}
	body, origin, version, err := a.effectiveConfig(r.Context())
	if err != nil {
		slog.Error("reading source configuration", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot read source configuration"})
		return
	}
	out := map[string]any{
		"origin":   origin,
		"body":     body,
		"filePath": a.cfg.SourceConfig,
		"source":   a.describe(r.Context(), body, origin),
		"warnings": a.configWarnings(r.Context(), body),
	}
	if version != nil {
		out["version"] = version.Version
		out["savedAt"] = version.SavedAt
		out["savedBy"] = version.SavedBy
		out["note"] = version.Note
	}
	writeJSON(w, http.StatusOK, out)
}

// checkSourceConfig reads a configuration without saving it, which is what the
// editor calls while somebody is typing.
func (a *server) checkSourceConfig(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.admin(w, r); !ok {
		return
	}
	body, ok := a.readConfigBody(w, r)
	if !ok {
		return
	}
	problem := a.configProblem(r.Context(), body)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      problem == "",
		"problem": problem,
		// Text being typed comes from neither the file nor a save, so it is
		// described without claiming either.
		"source":   a.describe(r.Context(), body, ""),
		"warnings": a.configWarnings(r.Context(), body),
	})
}

// editSourceConfig makes one form's change to a configuration's text and
// answers with the text and the same reading a check gives it. Nothing is
// saved: the page holds the answer as its draft, and the draft is checked,
// compared and saved the way any text is — one way to save, one history.
func (a *server) editSourceConfig(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.admin(w, r); !ok {
		return
	}
	var request struct {
		Body string       `json:"body"`
		Edit console.Edit `json:"edit"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2*console.MaxConfigSize)).Decode(&request); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed request"})
		return
	}
	body := request.Body
	if body == "" {
		current, _, _, err := a.effectiveConfig(r.Context())
		if err != nil {
			slog.Error("reading source configuration", "error", err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot read source configuration"})
			return
		}
		body = current
	}
	edited, err := console.ApplyEdit(body, request.Edit)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	problem := a.configProblem(r.Context(), edited)
	writeJSON(w, http.StatusOK, map[string]any{
		"body":     edited,
		"ok":       problem == "",
		"problem":  problem,
		"source":   a.describe(r.Context(), edited, ""),
		"warnings": a.configWarnings(r.Context(), edited),
	})
}

// putSourceConfig saves a new version, once it holds together. A configuration
// that does not is refused here rather than at three in the morning by a cron
// job: the collector writes into a table nothing can take rows back out of.
func (a *server) putSourceConfig(w http.ResponseWriter, r *http.Request) {
	session, ok := a.admin(w, r)
	if !ok {
		return
	}
	// BaseVersion is the version the page loaded and edited — 0 when it
	// loaded the deployment's file — and absent from a request that has no
	// version in hand, which is saved as before. With it, a save over a
	// version somebody else has already replaced is refused with the version
	// that is current, so the two edits meet on the page instead of in the
	// history.
	var request struct {
		Body        string `json:"body"`
		Note        string `json:"note"`
		BaseVersion *int64 `json:"baseVersion"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, console.MaxConfigSize)).Decode(&request); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed request"})
		return
	}
	if problem := a.configProblem(r.Context(), request.Body); problem != "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": problem})
		return
	}

	saved, err := a.configs.Save(r.Context(), request.Body, session.UserID, request.Note, request.BaseVersion)
	var stale console.StaleError
	if errors.As(err, &stale) {
		slog.Info("source configuration save refused as stale", "user", session.UserID, "base", *request.BaseVersion, "current", stale.Current)
		writeJSON(w, http.StatusConflict, map[string]any{"error": stale.Error(), "version": stale.Current})
		return
	}
	if err != nil {
		slog.Error("saving source configuration", "user", session.UserID, "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot save source configuration"})
		return
	}
	slog.Info("source configuration saved", "user", session.UserID, "version", saved.Version, "note", saved.Note)
	a.record(r.Context(), auth.Event{
		Actor: session.UserID, Action: auth.ActionConfigSave,
		Target: fmt.Sprintf("version %d", saved.Version), Detail: saved.Note,
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"version":  saved.Version,
		"savedAt":  saved.SavedAt,
		"savedBy":  saved.SavedBy,
		"note":     saved.Note,
		"warnings": a.configWarnings(r.Context(), saved.Body),
	})
}

// sourceVersions lists the saves. Going back to one is saving its body again,
// so there is no separate way to roll back and no way to lose what was there.
func (a *server) sourceVersions(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.admin(w, r); !ok {
		return
	}
	versions, err := a.configs.History(r.Context(), configHistoryLimit)
	if err != nil {
		slog.Error("reading configuration history", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot read history"})
		return
	}
	writeJSON(w, http.StatusOK, versions)
}

// sourceVersion returns one save, body and all.
func (a *server) sourceVersion(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.admin(w, r); !ok {
		return
	}
	number, err := strconv.ParseInt(r.PathValue("version"), 10, 64)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "not a version number"})
		return
	}
	version, err := a.configs.Get(r.Context(), number)
	if err != nil {
		slog.Error("reading configuration version", "version", number, "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot read version"})
		return
	}
	if version == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such version"})
		return
	}
	writeJSON(w, http.StatusOK, version)
}

// configProblem is everything that would make a configuration collect the
// wrong thing, or nothing: it must parse, hold together on its own terms, and
// name the source this deployment stores its rows under.
func (a *server) configProblem(ctx context.Context, body string) string {
	if len(body) > console.MaxConfigSize {
		return fmt.Sprintf("configuration is %d bytes, more than the %d allowed", len(body), console.MaxConfigSize)
	}
	cfg, err := decl.Parse([]byte(body))
	if err != nil {
		return err.Error()
	}
	if err := cfg.Validate(); err != nil {
		return err.Error()
	}
	// The name is stored on every row a run writes. One that disagrees with
	// the deployment splits a source's history across two names, and nothing
	// downstream reports it.
	if collectsAs := a.collectsAs(ctx); collectsAs != "" && cfg.Name != collectsAs {
		return fmt.Sprintf("this configuration describes source %q but the deployment collects as %q", cfg.Name, collectsAs)
	}
	return ""
}

// configWarnings is what will not break a run but will surprise somebody:
// an entity whose declared fields will not be read, because a hand-written
// model of the staging entity they produce exists — saved from the console
// or in the mounted folder — and a hand-written model wins over a generated
// one. The fields then describe nothing, and editing them changes nothing.
func (a *server) configWarnings(ctx context.Context, body string) []string {
	warnings := []string{}
	if body == "" {
		return warnings
	}
	edited, err := decl.Parse([]byte(body))
	if err != nil {
		return warnings
	}
	written := map[string]string{}
	if a.models != nil {
		saved, err := a.models.Current(ctx)
		if err != nil {
			slog.Error("reading saved models", "error", err)
		}
		for _, m := range saved {
			if m.Kind == console.ModelStaging && !m.Withdrawn {
				written[m.Name] = "saved in this deployment"
			}
		}
	}
	if entries, err := os.ReadDir(filepath.Join(a.sourceFolder(), "models")); err == nil {
		for _, entry := range entries {
			name := strings.TrimSuffix(entry.Name(), ".sql")
			if _, saved := written[name]; !saved && !entry.IsDir() && strings.HasPrefix(name, "stg_") {
				written[name] = "in the deployment's folder"
			}
		}
	}
	for _, name := range sortedEntityNames(edited.Entities) {
		entity := edited.Entities[name]
		if len(entity.Fields) == 0 {
			continue
		}
		model := "stg_" + entity.StagingEntity(name)
		if where, ok := written[model]; ok {
			warnings = append(warnings,
				fmt.Sprintf("%s: its fields describe %s, but a hand-written %s exists, %s, and the build reads that one; these fields change nothing until it is withdrawn", name, model, model, where))
		}
	}
	return warnings
}

func sortedEntityNames(entities map[string]decl.Entity) []string {
	names := make([]string, 0, len(entities))
	for name := range entities {
		names = append(names, name)
	}
	// The order only has to be the same twice running, so that a warning does
	// not move about the page between reads.
	for i := 1; i < len(names); i++ {
		for j := i; j > 0 && names[j] < names[j-1]; j-- {
			names[j], names[j-1] = names[j-1], names[j]
		}
	}
	return names
}

func (a *server) readConfigBody(w http.ResponseWriter, r *http.Request) (string, bool) {
	var request struct {
		Body string `json:"body"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, console.MaxConfigSize)).Decode(&request); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed request"})
		return "", false
	}
	return request.Body, true
}

// dryRun asks the source for one page and shows what came back, writing
// nothing. It is the only way to find out that a path, a parameter name or a
// credential is wrong without putting rows into a table that has no way to
// take them out again.
func (a *server) dryRun(w http.ResponseWriter, r *http.Request) {
	session, ok := a.admin(w, r)
	if !ok {
		return
	}
	var request struct {
		Body   string `json:"body"`
		Entity string `json:"entity"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, console.MaxConfigSize)).Decode(&request); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed request"})
		return
	}
	entity, err := source.ParseEntity(request.Entity)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	body := request.Body
	if body == "" {
		current, _, _, err := a.effectiveConfig(r.Context())
		if err != nil {
			slog.Error("reading source configuration", "error", err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot read source configuration"})
			return
		}
		body = current
	}
	if problem := a.configProblem(r.Context(), body); problem != "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": problem})
		return
	}

	cfg, err := decl.Parse([]byte(body))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	secrets, err := a.secrets.Lookup(r.Context())
	if err != nil {
		slog.Error("reading secrets", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot read secrets"})
		return
	}
	if err := cfg.Resolve(func(name string) string {
		if value, ok := secrets[name]; ok {
			return value
		}
		return os.Getenv(name)
	}); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	src, err := decl.Open(cfg)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	defer func() {
		if err := source.Close(src); err != nil {
			slog.Warn("closing source after a dry run", "error", err)
		}
	}()

	ctx, cancel := context.WithTimeout(r.Context(), dryRunTimeout)
	defer cancel()

	started := time.Now()
	page, err := src.Fetch(ctx, source.FetchRequest{Entity: entity})
	if err != nil {
		slog.Info("dry run failed", "user", session.UserID, "entity", entity, "error", err)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":     false,
			"entity": string(entity),
			"error":  err.Error(),
			"took":   time.Since(started).Round(time.Millisecond).String(),
		})
		return
	}

	// The whole page is read for the probe and only the first few records are
	// shown: a mapping that holds for five records and fails on the sixth is
	// exactly the mapping this is here to catch, and reading them costs
	// nothing next to the request that fetched them.
	sample := make([]console.SampleRecord, 0, len(page.Records))
	shown := make([]map[string]any, 0, dryRunRecords)
	for i, record := range page.Records {
		var payload any
		if err := json.Unmarshal(record.Payload, &payload); err != nil {
			payload = string(record.Payload)
		}
		if i < dryRunProbeRecords {
			sample = append(sample, console.SampleRecord{ExternalID: record.ExternalID, Payload: payload})
		}
		if i < dryRunRecords {
			shown = append(shown, map[string]any{"externalId": record.ExternalID, "payload": payload})
		}
	}

	var fields []console.FieldRef
	for _, declared := range a.describe(r.Context(), body, "").Entities {
		if declared.Name == string(entity) {
			fields = declared.Fields
			break
		}
	}

	slog.Info("dry run", "user", session.UserID, "entity", entity, "records", len(page.Records))
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"entity":   string(entity),
		"records":  len(page.Records),
		"more":     page.Cursor != "",
		"took":     time.Since(started).Round(time.Millisecond).String(),
		"showing":  len(shown),
		"payloads": shown,
		"probed":   len(sample),
		"fields":   console.ProbeFields(fields, sample),
		"keys":     console.Keys(fields, sample),
	})
}

// listSecrets reports which names the configuration asks for and which of them
// this deployment holds a value for. The values themselves do not leave the
// database.
func (a *server) listSecrets(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.admin(w, r); !ok {
		return
	}
	stored, err := a.secrets.Names(r.Context())
	if err != nil {
		slog.Error("reading secrets", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot read secrets"})
		return
	}
	held := map[string]console.Secret{}
	for _, secret := range stored {
		held[secret.Name] = secret
	}

	body, _, _, err := a.effectiveConfig(r.Context())
	if err != nil {
		slog.Error("reading source configuration", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot read source configuration"})
		return
	}
	var wanted []string
	if cfg, err := decl.Parse([]byte(body)); err == nil {
		wanted = cfg.EnvRefs()
	}

	type entry struct {
		Name string `json:"name"`
		// Stored is a value this deployment holds; InEnv is one the
		// environment file supplies. A name with neither stops a run.
		Stored bool `json:"stored"`
		InEnv  bool `json:"inEnv"`
		Wanted bool `json:"wanted"`
		// Sealed is false for a value kept as it was given, which is every
		// value on a deployment with no key. It is what a backup of this
		// database would hand somebody, so the page says it.
		Sealed    bool       `json:"sealed"`
		Current   bool       `json:"current"`
		Readable  bool       `json:"readable"`
		UpdatedAt *time.Time `json:"updatedAt,omitempty"`
		UpdatedBy string     `json:"updatedBy,omitempty"`
	}
	out := []entry{}
	seen := map[string]bool{}
	add := func(name string, wanted bool) {
		if seen[name] {
			return
		}
		seen[name] = true
		e := entry{Name: name, InEnv: os.Getenv(name) != "", Wanted: wanted}
		if secret, ok := held[name]; ok {
			e.Stored = true
			e.Sealed = secret.Sealed
			e.Current = secret.Current
			e.Readable = secret.Readable
			at := secret.UpdatedAt
			e.UpdatedAt = &at
			e.UpdatedBy = secret.UpdatedBy
		}
		out = append(out, e)
	}
	for _, name := range wanted {
		add(name, true)
	}
	for _, secret := range stored {
		add(secret.Name, false)
	}
	writeJSON(w, http.StatusOK, out)
}

// putSecret stores one value. It is written and never read back: the response
// says it was stored, not what was stored.
func (a *server) putSecret(w http.ResponseWriter, r *http.Request) {
	session, ok := a.admin(w, r)
	if !ok {
		return
	}
	name := r.PathValue("name")
	var request struct {
		Value string `json:"value"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, console.MaxSecretSize+512)).Decode(&request); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "value too large"})
			return
		}
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed request"})
		return
	}
	if err := a.secrets.Set(r.Context(), name, request.Value, session.UserID); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	// The value is not logged, and neither is its length: both are things
	// somebody reading a log should not learn.
	slog.Info("secret stored", "user", session.UserID, "name", name)
	// The name, never the value: this log is read by whoever can already
	// read the console, and a value here would be a credential in a table
	// that is meant to be readable.
	a.record(r.Context(), auth.Event{Actor: session.UserID, Action: auth.ActionSecretWrite, Target: name})
	w.WriteHeader(http.StatusNoContent)
}

// deleteSecret removes one value, leaving the environment's own — if there is
// one — as what the collector sees.
func (a *server) deleteSecret(w http.ResponseWriter, r *http.Request) {
	session, ok := a.admin(w, r)
	if !ok {
		return
	}
	name := r.PathValue("name")
	removed, err := a.secrets.Delete(r.Context(), name)
	if err != nil {
		slog.Error("deleting secret", "name", name, "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot delete secret"})
		return
	}
	if !removed {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such secret"})
		return
	}
	slog.Info("secret removed", "user", session.UserID, "name", name)
	a.record(r.Context(), auth.Event{Actor: session.UserID, Action: auth.ActionSecretRemove, Target: name})
	w.WriteHeader(http.StatusNoContent)
}
