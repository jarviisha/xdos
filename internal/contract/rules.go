package contract

import (
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

// SeedRule is what the project says about one rule: the columns it reads, in
// the order it writes them out, the type each is seeded as, and the tests the
// build runs on it. It is the whole of what can be checked about a rule
// without building, which makes it the whole of what a console can refuse
// before somebody reads a report written from it.
type SeedRule struct {
	Name    string
	Columns []string
	// Types is the column's seeded type, as the project declares it: text,
	// boolean, integer, numeric(18,2), date. A value that cannot be read as
	// one stops the seed from loading at all.
	Types map[string]string
	// Unique, NotNull and Accepted are the tests declared on a column. They
	// fail a build rather than a load, which is later and quieter.
	Unique   map[string]bool
	NotNull  map[string]bool
	Accepted map[string][]string
}

// SeedColumns is every seed the project declares and the columns it declares
// for it, in order. A rule written out for a build follows this: the order is
// the project's to say.
//
// The columns are read from the seeded types, which name every column, and
// extended by any column that carries only a test. Reading the tested columns
// alone leaves out every column the project has nothing to check about —
// which is most of them, and includes the ones a plan figure is written in.
func SeedColumns(path string) (map[string][]string, error) {
	rules, err := SeedRules(path)
	if err != nil {
		return nil, err
	}
	out := map[string][]string{}
	for name, rule := range rules {
		out[name] = rule.Columns
	}
	return out, nil
}

// SeedRules reads the project's seed declaration whole.
func SeedRules(path string) (map[string]SeedRule, error) {
	body, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Seeds []struct {
			Name   string `yaml:"name"`
			Config struct {
				// A node rather than a map: the declared order is the order
				// the csv is written in, and a map loses it.
				ColumnTypes yaml.Node `yaml:"column_types"`
			} `yaml:"config"`
			Columns []struct {
				Name  string      `yaml:"name"`
				Tests []yaml.Node `yaml:"data_tests"`
			} `yaml:"columns"`
		} `yaml:"seeds"`
	}
	if err := yaml.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}

	out := map[string]SeedRule{}
	for _, seed := range parsed.Seeds {
		rule := SeedRule{
			Name:     seed.Name,
			Types:    map[string]string{},
			Unique:   map[string]bool{},
			NotNull:  map[string]bool{},
			Accepted: map[string][]string{},
		}
		placed := map[string]bool{}
		types := seed.Config.ColumnTypes
		for i := 0; i+1 < len(types.Content); i += 2 {
			column := types.Content[i].Value
			if column == "" || placed[column] {
				continue
			}
			placed[column] = true
			rule.Columns = append(rule.Columns, column)
			rule.Types[column] = types.Content[i+1].Value
		}
		for _, column := range seed.Columns {
			if column.Name == "" {
				continue
			}
			if !placed[column.Name] {
				placed[column.Name] = true
				rule.Columns = append(rule.Columns, column.Name)
			}
			for _, test := range column.Tests {
				readTest(&rule, column.Name, test)
			}
		}
		out[seed.Name] = rule
	}
	return out, nil
}

// readTest records one declared test. Anything it does not recognise is left
// alone: a test this code cannot check is still run by the build, and
// pretending otherwise here would be worse than saying nothing.
func readTest(rule *SeedRule, column string, test yaml.Node) {
	if test.Kind == yaml.ScalarNode {
		switch test.Value {
		case "unique":
			rule.Unique[column] = true
		case "not_null":
			rule.NotNull[column] = true
		}
		return
	}
	if test.Kind != yaml.MappingNode {
		return
	}
	for i := 0; i+1 < len(test.Content); i += 2 {
		if test.Content[i].Value != "accepted_values" {
			continue
		}
		if values := acceptedValues(test.Content[i+1]); len(values) > 0 {
			rule.Accepted[column] = values
		}
	}
}

// acceptedValues digs the list out of an accepted_values test, written either
// with its arguments nested or given directly.
func acceptedValues(node *yaml.Node) []string {
	if node == nil || node.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		switch node.Content[i].Value {
		case "values":
			return scalars(node.Content[i+1])
		case "arguments":
			if found := acceptedValues(node.Content[i+1]); len(found) > 0 {
				return found
			}
		}
	}
	return nil
}

func scalars(node *yaml.Node) []string {
	if node == nil || node.Kind != yaml.SequenceNode {
		return nil
	}
	var out []string
	for _, item := range node.Content {
		if item.Kind == yaml.ScalarNode {
			out = append(out, item.Value)
		}
	}
	return out
}

// RuleProblem is one thing wrong with a rule's rows. Row is 1-based, as the
// person editing the table counts; zero means the rule as a whole.
type RuleProblem struct {
	Row     int    `json:"row,omitempty"`
	Column  string `json:"column,omitempty"`
	Message string `json:"message"`
}

func (p RuleProblem) String() string {
	where := ""
	if p.Row > 0 {
		where = fmt.Sprintf("row %d", p.Row)
	}
	if p.Column != "" {
		if where != "" {
			where += ", "
		}
		where += p.Column
	}
	if where == "" {
		return p.Message
	}
	return where + ": " + p.Message
}

// CheckRule reads a rule's rows against what the project declares about it.
//
// Problems are what the build would refuse: a column no model reads, a value
// the seed cannot be loaded with, a test that would fail. Refusing them here
// is the difference between finding out now and finding out from a report.
//
// Warnings are what the build accepts and a person usually did not mean.
// They are not refusals, because whether one is a mistake depends on how the
// rule is read: overlapping prefixes are the intended way to write one rule
// and the way another double counts.
func CheckRule(rule SeedRule, rows []map[string]any) (problems, warnings []RuleProblem) {
	known := map[string]bool{}
	for _, column := range rule.Columns {
		known[column] = true
	}

	// Where each value of a column was first seen, for the uniqueness test
	// and for the prefix census, which both answer with the row that came
	// first rather than the row being read.
	seen := map[string]map[string]int{}

	for i, row := range rows {
		number := i + 1
		for _, column := range sortedKeys(row) {
			if len(known) > 0 && !known[column] {
				problems = append(problems, RuleProblem{
					Row: number, Column: column,
					Message: rule.Name + " has no column " + column + "; it reads " + strings.Join(rule.Columns, ", "),
				})
				continue
			}
			value := text(row[column])
			if value == "" {
				if rule.NotNull[column] {
					problems = append(problems, RuleProblem{Row: number, Column: column, Message: "cannot be empty"})
				}
				continue
			}
			if message := readsAs(rule.Types[column], value); message != "" {
				problems = append(problems, RuleProblem{Row: number, Column: column, Message: message})
			}
			if allowed, has := rule.Accepted[column]; has && !contains(allowed, value) {
				problems = append(problems, RuleProblem{
					Row: number, Column: column,
					Message: value + " is not one of: " + strings.Join(allowed, ", "),
				})
			}
			if rule.Unique[column] {
				if first, repeated := seen[column][value]; repeated {
					problems = append(problems, RuleProblem{
						Row: number, Column: column,
						Message: value + " is already given on row " + strconv.Itoa(first),
					})
				}
			}
			if seen[column] == nil {
				seen[column] = map[string]int{}
			}
			if _, has := seen[column][value]; !has {
				seen[column][value] = number
			}
		}
		for column := range rule.NotNull {
			if _, given := row[column]; !given {
				problems = append(problems, RuleProblem{Row: number, Column: column, Message: "cannot be empty"})
			}
		}
	}

	warnings = append(warnings, overlappingPrefixes(rule, seen)...)
	return problems, warnings
}

// overlappingPrefixes reports a column of prefixes where one value covers
// another. A model that takes the longest match reads such a pair as written;
// one that joins on every match counts the posting under both, which is how
// revenue moved 25% the one time it happened.
func overlappingPrefixes(rule SeedRule, seen map[string]map[string]int) []RuleProblem {
	var out []RuleProblem
	for _, column := range rule.Columns {
		if !strings.HasSuffix(column, "_prefix") {
			continue
		}
		values := make([]string, 0, len(seen[column]))
		for value := range seen[column] {
			values = append(values, value)
		}
		sort.Strings(values)
		for _, value := range values {
			for _, other := range values {
				if other == value || !strings.HasPrefix(value, other) {
					continue
				}
				out = append(out, RuleProblem{
					Row: seen[column][value], Column: column,
					Message: value + " is covered by " + other + " (row " + strconv.Itoa(seen[column][other]) +
						"): a model that matches every prefix reads this account twice",
				})
			}
		}
	}
	return out
}

// readsAs says why a value cannot be seeded as the declared type, or nothing.
// An unknown type is text as far as this is concerned: the project may seed a
// column as anything postgres accepts, and refusing what this code has not
// been taught would refuse a correct rule.
func readsAs(declared, value string) string {
	switch base(declared) {
	case "boolean", "bool":
		switch strings.ToLower(value) {
		case "true", "false":
			return ""
		}
		return "must be true or false"
	case "integer", "int", "bigint", "smallint":
		if _, err := strconv.ParseInt(value, 10, 64); err != nil {
			return "must be a whole number"
		}
	case "numeric", "decimal", "double precision", "float", "real":
		if _, err := strconv.ParseFloat(value, 64); err != nil {
			return "must be a number"
		}
	case "date":
		if _, err := time.Parse("2006-01-02", value); err != nil {
			return "must be a date, written 2026-01-31"
		}
	case "timestamp", "timestamptz", "timestamp with time zone":
		if _, err := time.Parse(time.RFC3339, value); err != nil {
			return "must be a time, written 2026-01-31T00:00:00Z"
		}
	}
	return ""
}

// base strips what a declared type carries beside its name: numeric(18,2) is
// a number, and the digits say nothing this can check.
func base(declared string) string {
	name := strings.ToLower(strings.TrimSpace(declared))
	if cut := strings.IndexByte(name, '('); cut >= 0 {
		name = strings.TrimSpace(name[:cut])
	}
	return name
}

// text renders a value the way the rule is written out to csv, so that what
// is checked is what the build will read.
func text(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(typed)
	case bool:
		if typed {
			return "true"
		}
		return "false"
	case float64:
		// A number that came through json decoding. Written out in full:
		// the default rendering turns a million into 1e+06, which is not
		// what anybody typed into the table.
		return strconv.FormatFloat(typed, 'f', -1, 64)
	default:
		return strings.TrimSpace(fmt.Sprint(typed))
	}
}

func contains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func sortedKeys(row map[string]any) []string {
	out := make([]string, 0, len(row))
	for key := range row {
		out = append(out, key)
	}
	sort.Strings(out)
	return out
}
