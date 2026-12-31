package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"strconv"

	"xdos/internal/auth"
	"xdos/internal/console"
	"xdos/internal/contract"
)

// sourceRules is the business rules this deployment reads, named at the
// consumer like every other store the api uses.
type sourceRules interface {
	Current(ctx context.Context) (map[string]console.Rule, error)
	History(ctx context.Context, name string, limit int) ([]console.Rule, error)
	Get(ctx context.Context, version int64) (*console.Rule, error)
	Save(ctx context.Context, name string, rows []map[string]any, by, note string) (console.Rule, error)
}

const (
	// How many saves of one rule the history shows. A rule is argued over in
	// a meeting and changed a few times after it; this covers a year of that.
	ruleHistoryLimit = 50

	// A rule is a table somebody reads. Larger than this is a chart of
	// accounts that belongs in the source system, not in a form.
	maxRuleBody = 4 << 20
)

// listRules says what rules this deployment reads, where each one's rows come
// from, and what columns it has. The declaration is the transform layer's own
// file, shipped in this image: a console that offered a column dbt does not
// enforce would be a console that lies.
func (a *server) listRules(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.admin(w, r); !ok {
		return
	}
	declared, err := a.ruleColumns()
	if err != nil {
		slog.Error("reading the rule declaration", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot read what rules this build declares"})
		return
	}
	saved, err := a.rules.Current(r.Context())
	if err != nil {
		slog.Error("reading rules", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot read rules"})
		return
	}

	type entry struct {
		Name    string   `json:"name"`
		Columns []string `json:"columns"`
		// Saved is false for a rule this deployment has never written: it is
		// then whatever the folder it was installed from supplies, and the
		// first save here is what takes it over.
		Saved   bool   `json:"saved"`
		Rows    int    `json:"rows"`
		Version int64  `json:"version,omitempty"`
		SavedAt string `json:"savedAt,omitempty"`
		SavedBy string `json:"savedBy,omitempty"`
		Note    string `json:"note,omitempty"`
	}

	out := []entry{}
	seen := map[string]bool{}
	add := func(name string, columns []string) {
		if seen[name] {
			return
		}
		seen[name] = true
		e := entry{Name: name, Columns: columns}
		if rule, ok := saved[name]; ok {
			e.Saved = true
			e.Rows = len(rule.Rows)
			e.Version = rule.Version
			e.SavedAt = rule.SavedAt.Format("2006-01-02T15:04:05Z07:00")
			e.SavedBy = rule.SavedBy
			e.Note = rule.Note
			if len(e.Columns) == 0 {
				e.Columns = rule.Columns()
			}
		}
		out = append(out, e)
	}
	for _, name := range sortedNames(declared) {
		add(name, declared[name])
	}
	// A rule saved here that the project does not declare is a deployment's
	// own file — an opening balance its system keeps but does not serve —
	// and it is edited the same way.
	for _, name := range sortedRuleNames(saved) {
		add(name, nil)
	}
	writeJSON(w, http.StatusOK, out)
}

// readRule returns one rule's rows, to show and to edit.
func (a *server) readRule(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.admin(w, r); !ok {
		return
	}
	name := r.PathValue("name")
	saved, err := a.rules.Current(r.Context())
	if err != nil {
		slog.Error("reading rules", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot read rules"})
		return
	}
	declaration, err := a.ruleDeclaration()
	if err != nil {
		slog.Error("reading the rule declaration", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot read what rules this build declares"})
		return
	}
	declared := map[string][]string{}
	for ruleName, rule := range declaration {
		declared[ruleName] = rule.Columns
	}

	rule, ok := saved[name]
	columns := declared[name]
	keys := keyColumns(declaration[name])
	if !ok {
		if _, isDeclared := declared[name]; !isDeclared {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such rule"})
			return
		}
		// Declared and never saved: the shape is known, the rows are not
		// here. The page shows an empty table with the right columns, which
		// is the truth and is also where somebody starts.
		writeJSON(w, http.StatusOK, map[string]any{
			"name": name, "columns": columns, "keys": keys, "saved": false, "rows": []any{},
		})
		return
	}
	if len(columns) == 0 {
		columns = rule.Columns()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"name":    rule.Name,
		"columns": columns,
		// The columns the transform layer declares unique. Two versions of a
		// rule are read against each other by these: without them a changed
		// row reads as one row added and another removed.
		"keys":    keys,
		"saved":   true,
		"version": rule.Version,
		"savedAt": rule.SavedAt,
		"savedBy": rule.SavedBy,
		"note":    rule.Note,
		"rows":    rule.Rows,
	})
}

// writeRule saves a new version of one rule. Nothing is overwritten: the
// figures a report showed last month can still be read against the rule they
// were computed with.
func (a *server) writeRule(w http.ResponseWriter, r *http.Request) {
	session, ok := a.admin(w, r)
	if !ok {
		return
	}
	name := r.PathValue("name")
	var request struct {
		Rows []map[string]any `json:"rows"`
		Note string           `json:"note"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRuleBody)).Decode(&request); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed request"})
		return
	}
	if request.Rows == nil {
		request.Rows = []map[string]any{}
	}

	declared, err := a.ruleDeclaration()
	if err != nil {
		slog.Error("reading the rule declaration", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot read what rules this build declares"})
		return
	}
	// What the build would refuse, refused here instead: a column no model
	// reads, a value the seed cannot be loaded with, a test that would fail.
	// The difference is when somebody finds out — now, or from a report
	// written a night later from a rule that never took effect.
	var warnings []contract.RuleProblem
	if rule, isDeclared := declared[name]; isDeclared {
		problems, warned := contract.CheckRule(rule, request.Rows)
		warnings = warned
		if len(problems) > 0 {
			writeJSON(w, http.StatusBadRequest, map[string]any{
				"error":    name + ": " + problems[0].String(),
				"problems": problems,
			})
			return
		}
	}

	saved, err := a.rules.Save(r.Context(), name, request.Rows, session.UserID, request.Note)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	slog.Info("rule saved", "user", session.UserID, "rule", name, "version", saved.Version, "rows", len(request.Rows))
	a.record(r.Context(), auth.Event{
		Actor: session.UserID, Action: auth.ActionRuleSave, Target: name,
		Detail: fmt.Sprintf("version %d, %d rows%s", saved.Version, len(request.Rows), noted(request.Note)),
	})
	// Warnings are what the build accepts and a person usually did not mean.
	// They travel with the save rather than blocking it, because whether one
	// is a mistake depends on how the rule is read.
	if warnings == nil {
		warnings = []contract.RuleProblem{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"name":     saved.Name,
		"version":  saved.Version,
		"savedAt":  saved.SavedAt,
		"savedBy":  saved.SavedBy,
		"note":     saved.Note,
		"rows":     len(request.Rows),
		"warnings": warnings,
	})
}

// ruleVersions lists the saves of one rule.
func (a *server) ruleVersions(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.admin(w, r); !ok {
		return
	}
	versions, err := a.rules.History(r.Context(), r.PathValue("name"), ruleHistoryLimit)
	if err != nil {
		slog.Error("reading rule history", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot read history"})
		return
	}
	if versions == nil {
		versions = []console.Rule{}
	}
	writeJSON(w, http.StatusOK, versions)
}

// ruleVersion returns one save, rows and all, for reading an old rule against
// the figures it produced.
func (a *server) ruleVersion(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.admin(w, r); !ok {
		return
	}
	number, err := strconv.ParseInt(r.PathValue("version"), 10, 64)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "not a version number"})
		return
	}
	version, err := a.rules.Get(r.Context(), number)
	if err != nil {
		slog.Error("reading rule version", "version", number, "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot read version"})
		return
	}
	if version == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such version"})
		return
	}
	writeJSON(w, http.StatusOK, version)
}

// ruleColumns is what the transform layer declares every rule to have. Read
// on each request rather than at startup: it costs a file read, and a build
// whose declaration changed under a running api is a build that would
// otherwise be described by the one before it.
func (a *server) ruleColumns() (map[string][]string, error) {
	declared, err := a.ruleDeclaration()
	if err != nil {
		return nil, err
	}
	out := map[string][]string{}
	for name, rule := range declared {
		out[name] = rule.Columns
	}
	return out, nil
}

// ruleDeclaration is the whole of what the transform layer says about its
// rules: the columns, the types they are seeded as, and the tests the build
// runs on them.
func (a *server) ruleDeclaration() (map[string]contract.SeedRule, error) {
	path, err := contract.FindSeeds(a.seedDeclaration)
	if err != nil {
		return nil, err
	}
	return contract.SeedRules(path)
}

func sortedNames(m map[string][]string) []string {
	out := make([]string, 0, len(m))
	for name := range m {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

func sortedRuleNames(m map[string]console.Rule) []string {
	out := make([]string, 0, len(m))
	for name := range m {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// keyColumns is what two versions of a rule are read against each other by:
// the columns the transform layer declares unique, in the order it writes
// them. A rule with none is compared row by whole row, because there is
// nothing that says which row is which.
func keyColumns(rule contract.SeedRule) []string {
	keys := []string{}
	for _, column := range rule.Columns {
		if rule.Unique[column] {
			keys = append(keys, column)
		}
	}
	return keys
}
