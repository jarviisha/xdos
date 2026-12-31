package console

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// The two kinds of sql a deployment writes itself: a staging model over its
// collected rows, and a macro that says what its system means. Both are dbt
// files; kept here as rows so that writing one needs no shell on the host.
const (
	ModelStaging = "staging"
	ModelMacro   = "macro"
)

// MaxModelBytes bounds one model. The largest staging model on a real
// deployment is a few kilobytes of sql; this is room for a generous one and
// a refusal well before a form becomes a way to fill a disk.
const MaxModelBytes = 256 << 10

// modelName is a dbt file name without its extension: what dbt accepts as a
// model or macro identifier. Anything else is refused here rather than
// becoming a file that dbt reads by another name.
var modelName = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// Models is the sql a deployment wrote for itself — the staging models for
// payloads no declaration can describe, and its macros — as rows its own
// people can change, every save kept. What was a folder mounted into the
// build is now, like the configuration and the rules, this deployment's
// database; the folder stays the fallback for a name nothing here holds.
//
// A saved model runs in the build as the build does: this is where an
// administrator is handed the transform layer, and it says so on the page.
type Models struct {
	Pool *pgxpool.Pool
}

// Model is one saved version of one file.
type Model struct {
	Name    string    `json:"name"`
	Kind    string    `json:"kind"`
	Version int64     `json:"version"`
	SavedAt time.Time `json:"savedAt"`
	SavedBy string    `json:"savedBy"`
	Note    string    `json:"note,omitempty"`
	// Withdrawn is a version that takes the name back out: the build reads
	// nothing saved for it, and the folder's file if there is one.
	Withdrawn bool   `json:"withdrawn,omitempty"`
	Body      string `json:"body,omitempty"`
}

// Current returns the newest version of every name this deployment has
// saved, withdrawn ones included so that a caller can tell a name taken back
// from one never saved.
func (m *Models) Current(ctx context.Context) (map[string]Model, error) {
	rows, err := m.Pool.Query(ctx,
		`select distinct on (kind, name) name, kind, version, saved_at, saved_by, note, withdrawn, body
		   from raw.source_model
		  order by kind, name, version desc`)
	if err != nil {
		return nil, fmt.Errorf("read models: %w", err)
	}
	defer rows.Close()
	out := map[string]Model{}
	for rows.Next() {
		var model Model
		if err := rows.Scan(&model.Name, &model.Kind, &model.Version, &model.SavedAt, &model.SavedBy, &model.Note, &model.Withdrawn, &model.Body); err != nil {
			return nil, fmt.Errorf("read models: %w", err)
		}
		out[model.Kind+"/"+model.Name] = model
	}
	return out, rows.Err()
}

// History lists the saves of one file, newest first, without their bodies.
func (m *Models) History(ctx context.Context, kind, name string, limit int) ([]Model, error) {
	rows, err := m.Pool.Query(ctx,
		`select name, kind, version, saved_at, saved_by, note, withdrawn
		   from raw.source_model
		  where kind = $1 and name = $2
		  order by version desc
		  limit $3`, kind, name, limit)
	if err != nil {
		return nil, fmt.Errorf("read model history: %w", err)
	}
	defer rows.Close()
	var out []Model
	for rows.Next() {
		var model Model
		if err := rows.Scan(&model.Name, &model.Kind, &model.Version, &model.SavedAt, &model.SavedBy, &model.Note, &model.Withdrawn); err != nil {
			return nil, fmt.Errorf("read model history: %w", err)
		}
		out = append(out, model)
	}
	return out, rows.Err()
}

// Get returns one saved version, body and all.
func (m *Models) Get(ctx context.Context, version int64) (*Model, error) {
	var model Model
	err := m.Pool.QueryRow(ctx,
		`select name, kind, version, saved_at, saved_by, note, withdrawn, body
		   from raw.source_model where version = $1`, version).
		Scan(&model.Name, &model.Kind, &model.Version, &model.SavedAt, &model.SavedBy, &model.Note, &model.Withdrawn, &model.Body)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read model version %d: %w", version, err)
	}
	return &model, nil
}

// Save records a new version of one file. Nothing is overwritten: a figure
// built last month can still be read against the sql it was built with.
func (m *Models) Save(ctx context.Context, kind, name, body, by, note string) (Model, error) {
	if err := checkModelName(kind, name); err != nil {
		return Model{}, err
	}
	if strings.TrimSpace(body) == "" {
		return Model{}, fmt.Errorf("%s: no sql given; to take a saved model out, withdraw it", name)
	}
	if len(body) > MaxModelBytes {
		return Model{}, fmt.Errorf("%s is %d bytes, more than the %d allowed", name, len(body), MaxModelBytes)
	}
	return m.insert(ctx, kind, name, body, false, by, note)
}

// Withdraw records that a name is no longer saved. The build then reads
// nothing for it here, and the folder's file if there is one; the versions
// before it stay readable.
func (m *Models) Withdraw(ctx context.Context, kind, name, by, note string) (Model, error) {
	if err := checkModelName(kind, name); err != nil {
		return Model{}, err
	}
	return m.insert(ctx, kind, name, "", true, by, note)
}

func (m *Models) insert(ctx context.Context, kind, name, body string, withdrawn bool, by, note string) (Model, error) {
	var saved Model
	err := m.Pool.QueryRow(ctx,
		`insert into raw.source_model (name, kind, body, withdrawn, saved_by, note)
		 values ($1, $2, $3, $4, $5, $6)
		 returning name, kind, version, saved_at, saved_by, note, withdrawn`,
		name, kind, body, withdrawn, by, note).
		Scan(&saved.Name, &saved.Kind, &saved.Version, &saved.SavedAt, &saved.SavedBy, &saved.Note, &saved.Withdrawn)
	if err != nil {
		return Model{}, fmt.Errorf("save model %s: %w", name, err)
	}
	saved.Body = body
	return saved, nil
}

func checkModelName(kind, name string) error {
	if kind != ModelStaging && kind != ModelMacro {
		return fmt.Errorf("kind %q is not %s or %s", kind, ModelStaging, ModelMacro)
	}
	if !modelName.MatchString(name) {
		return fmt.Errorf("%q is not a name dbt reads: lower-case letters, digits and underscores, starting with a letter", name)
	}
	if kind == ModelStaging && !strings.HasPrefix(name, "stg_") {
		return fmt.Errorf("%q: a staging model is named stg_<entity>", name)
	}
	return nil
}

// FileName is the file a saved model is written out as.
func (model Model) FileName() string { return model.Name + ".sql" }

// readsEntities is every entity a staging model names as what it reads. A
// model of this layer reads raw records through one macro, and the pattern it
// passes is the only place the link between a collected entity and the
// staging table built from it is written down: nothing in the configuration
// says that eleven ledger entities become one ledger table, because the
// entity does not know and the table is not its own.
//
// A pattern may end in the sql wildcard, as 'ledger.%' does. It is returned
// as written; matching a name against it belongs to whoever has the names.
// Two ways a model says it: the macro every model of this layer reaches for,
// and the predicate a model writes itself when it cannot use the macro — the
// invoice lines do, because selecting the key first and fetching the payload
// by it afterwards is minutes against seconds on a table of that size.
var readsEntity = regexp.MustCompile(`(?i)latest_records\(\s*'([^']+)'|\bentity\s*(?:=|like)\s*'([^']+)'`)

// Reads returns the entity patterns a staging model reads, in the order they
// appear, without repeats. A model that reads none — a macro, or sql that
// goes at raw.records itself — returns nothing, and the caller says nothing
// rather than guessing.
func Reads(body string) []string {
	found := []string{}
	seen := map[string]bool{}
	for _, m := range readsEntity.FindAllStringSubmatch(body, -1) {
		name := m[1]
		if name == "" {
			name = m[2]
		}
		// A model built from the macro carries the pattern as a variable,
		// which names no entity.
		if name == "" || strings.Contains(name, "{{") || seen[name] {
			continue
		}
		seen[name] = true
		found = append(found, name)
	}
	return found
}
