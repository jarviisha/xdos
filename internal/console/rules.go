package console

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// MaxRuleRows bounds one rule. The largest in the project is an account map
// of a few hundred lines; this is room for a chart of accounts written out in
// full and a refusal well before a form becomes a way to fill a disk.
const MaxRuleRows = 20000

// Rules are the business rules the transform layer reads — which account
// prefixes are revenue, which customer groups are internal, how a receivable
// is bucketed by age. They were files in a checkout; here they are rows a
// deployment's own people can change, with every save kept.
//
// Nothing in this package knows what a rule means. The columns are whatever
// the project declares for that seed, carried through as they were given, the
// way the collector carries a payload it does not understand.
type Rules struct {
	Pool *pgxpool.Pool
}

// Rule is one saved rule: its rows, and who put them there.
type Rule struct {
	Name    string           `json:"name"`
	Version int64            `json:"version"`
	SavedAt time.Time        `json:"savedAt"`
	SavedBy string           `json:"savedBy"`
	Note    string           `json:"note,omitempty"`
	Rows    []map[string]any `json:"rows,omitempty"`
}

// Current returns the newest version of every rule this deployment has saved,
// by name. A rule nobody has saved is absent, and the source's own file still
// supplies it.
func (r *Rules) Current(ctx context.Context) (map[string]Rule, error) {
	rows, err := r.Pool.Query(ctx,
		`select distinct on (rule) rule, version, rows, saved_at, saved_by, note
		   from raw.source_rule
		  order by rule, version desc`)
	if err != nil {
		return nil, fmt.Errorf("read rules: %w", err)
	}
	defer rows.Close()

	out := map[string]Rule{}
	for rows.Next() {
		var rule Rule
		var body []byte
		if err := rows.Scan(&rule.Name, &rule.Version, &body, &rule.SavedAt, &rule.SavedBy, &rule.Note); err != nil {
			return nil, fmt.Errorf("read rules: %w", err)
		}
		if err := json.Unmarshal(body, &rule.Rows); err != nil {
			return nil, fmt.Errorf("read rule %s: %w", rule.Name, err)
		}
		out[rule.Name] = rule
	}
	return out, rows.Err()
}

// History lists the saves of one rule, newest first, without their rows.
func (r *Rules) History(ctx context.Context, name string, limit int) ([]Rule, error) {
	rows, err := r.Pool.Query(ctx,
		`select rule, version, saved_at, saved_by, note
		   from raw.source_rule
		  where rule = $1
		  order by version desc
		  limit $2`, name, limit)
	if err != nil {
		return nil, fmt.Errorf("read rule history: %w", err)
	}
	defer rows.Close()
	var out []Rule
	for rows.Next() {
		var rule Rule
		if err := rows.Scan(&rule.Name, &rule.Version, &rule.SavedAt, &rule.SavedBy, &rule.Note); err != nil {
			return nil, fmt.Errorf("read rule history: %w", err)
		}
		out = append(out, rule)
	}
	return out, rows.Err()
}

// Get returns one saved version, rows and all.
func (r *Rules) Get(ctx context.Context, version int64) (*Rule, error) {
	var rule Rule
	var body []byte
	err := r.Pool.QueryRow(ctx,
		`select rule, version, rows, saved_at, saved_by, note
		   from raw.source_rule where version = $1`, version).
		Scan(&rule.Name, &rule.Version, &body, &rule.SavedAt, &rule.SavedBy, &rule.Note)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read rule version %d: %w", version, err)
	}
	if err := json.Unmarshal(body, &rule.Rows); err != nil {
		return nil, fmt.Errorf("read rule %s: %w", rule.Name, err)
	}
	return &rule, nil
}

// Save records a new version of one rule. Nothing is overwritten: a figure
// computed last month can still be read against the rule it was computed
// with.
func (r *Rules) Save(ctx context.Context, name string, rows []map[string]any, by, note string) (Rule, error) {
	if strings.TrimSpace(name) == "" {
		return Rule{}, fmt.Errorf("a rule needs a name")
	}
	if rows == nil {
		// Empty is a rule somebody set to nothing — a deployment with no
		// targets — and is kept as such. Nil is a caller with nothing to
		// save, which is a different thing and a mistake.
		return Rule{}, fmt.Errorf("%s: no rows given", name)
	}
	if len(rows) > MaxRuleRows {
		return Rule{}, fmt.Errorf("%s has %d rows, more than the %d allowed", name, len(rows), MaxRuleRows)
	}
	body, err := json.Marshal(rows)
	if err != nil {
		return Rule{}, fmt.Errorf("%s: %w", name, err)
	}

	var saved Rule
	err = r.Pool.QueryRow(ctx,
		`insert into raw.source_rule (rule, rows, saved_by, note)
		 values ($1, $2, $3, $4)
		 returning rule, version, saved_at, saved_by, note`,
		name, body, by, note).Scan(&saved.Name, &saved.Version, &saved.SavedAt, &saved.SavedBy, &saved.Note)
	if err != nil {
		return Rule{}, fmt.Errorf("save rule %s: %w", name, err)
	}
	saved.Rows = rows
	return saved, nil
}

// Columns is the rule's columns in the order they are written out, taken from
// the first row and extended by any later one — a rule is rectangular, but a
// row that carries a column the first did not is not a reason to lose it.
func (rule Rule) Columns() []string {
	var order []string
	seen := map[string]bool{}
	for _, row := range rule.Rows {
		var extra []string
		for column := range row {
			if !seen[column] {
				seen[column] = true
				extra = append(extra, column)
			}
		}
		sort.Strings(extra)
		order = append(order, extra...)
	}
	return order
}

// WriteCSV writes the rule the way dbt seeds it: a header of its columns and
// a row each, in the order saved. Values are written as they came; a number
// stays a number and a missing value stays empty, because the seed's types
// are declared in the project and an invented value would pass them.
//
// The columns given are an order, never a set. The project declares only the
// columns it has something to say about — a test, a type, a description — and
// writing just those drops the rest of a rule silently: the file is still a
// csv, the seed still loads, and every model that reads a dropped column
// classifies nothing.
func (rule Rule) WriteCSV(w io.Writer, columns []string) error {
	columns = order(columns, rule.Columns())
	out := csv.NewWriter(w)
	if err := out.Write(columns); err != nil {
		return err
	}
	for _, row := range rule.Rows {
		record := make([]string, len(columns))
		for i, column := range columns {
			record[i] = cell(row[column])
		}
		if err := out.Write(record); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}

// cell renders one value for the csv. Numbers keep the digits they were given
// rather than a float's idea of them: a prefix like 0111 is an account, not a
// quantity, and json decoding has already been careful to keep it text.
func cell(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	case bool:
		if typed {
			return "true"
		}
		return "false"
	case json.Number:
		return typed.String()
	default:
		return fmt.Sprint(typed)
	}
}

// ReadCSV reads a rule from the form dbt seeds it in. Every value is kept as
// text: what a column means is the project's to say, and a reader that
// guessed at numbers would turn an account prefix into a float.
func ReadCSV(r io.Reader) ([]map[string]any, error) {
	in := csv.NewReader(r)
	in.FieldsPerRecord = -1
	records, err := in.ReadAll()
	if err != nil {
		return nil, err
	}
	if len(records) == 0 {
		return nil, fmt.Errorf("no header")
	}
	header := records[0]
	out := make([]map[string]any, 0, len(records)-1)
	for _, record := range records[1:] {
		if len(record) == 1 && strings.TrimSpace(record[0]) == "" {
			continue
		}
		row := make(map[string]any, len(header))
		for i, column := range header {
			if i < len(record) {
				row[column] = record[i]
			} else {
				row[column] = ""
			}
		}
		out = append(out, row)
	}
	return out, nil
}

// order puts the columns a rule has into the order the project names them,
// and keeps every column the project does not name after those.
func order(named, have []string) []string {
	has := map[string]bool{}
	for _, column := range have {
		has[column] = true
	}
	out := make([]string, 0, len(have))
	placed := map[string]bool{}
	for _, column := range named {
		if has[column] {
			out = append(out, column)
			placed[column] = true
		}
	}
	for _, column := range have {
		if !placed[column] {
			out = append(out, column)
		}
	}
	return out
}
