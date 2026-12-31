package decl

import (
	"fmt"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Fields describes the staging model an entity produces when its records
// already carry one value per staging column: the column name, where in the
// payload it is read from, its type, and the few transformations the
// generator allows. Everything else — a column computed from several fields,
// lines nested in a header, a payload that splits into two entities — is a
// hand-written model, and the generator steps aside for one.
//
// Kept in the order written: the order becomes the column order of the
// generated model, and a generated file whose columns moved on their own is
// a diff nobody can read.
type Fields []Field

// Field is one staging column.
type Field struct {
	// Name is the column, taken from the mapping key.
	Name string

	// From is a dotted path into the payload — "docDate", "totals.amount" —
	// or "$id" for the identity the collector stored the record under, which
	// is the only way to reach a composite key. Empty means the column is a
	// constant, and Default supplies it.
	From string `yaml:"from"`

	// Type is the Postgres type the value is cast to.
	Type string `yaml:"type"`

	// Apply lists transformations from a fixed vocabulary, applied in order
	// to the text value before the cast. Written as one word or a list.
	Apply Applies `yaml:"apply"`

	// Default is a literal used when the value is null — or the whole value
	// when From is empty. A literal, never an expression: this file is
	// configuration, and configuration that holds SQL is code without tests.
	Default string `yaml:"default"`
}

// Applies is the list of transformations on one field.
type Applies []string

// UnmarshalYAML accepts "trim" and [trim, nullif_empty] alike.
func (a *Applies) UnmarshalYAML(node *yaml.Node) error {
	switch node.Kind {
	case yaml.ScalarNode:
		var one string
		if err := node.Decode(&one); err != nil {
			return err
		}
		*a = Applies{one}
		return nil
	case yaml.SequenceNode:
		var many []string
		if err := node.Decode(&many); err != nil {
			return err
		}
		*a = Applies(many)
		return nil
	}
	return fmt.Errorf("apply is neither a word nor a list of them")
}

// fieldKeys is what a field block may contain. Checked by hand because the
// strictness the top-level decoder applies does not reach a value decoded
// through a node, and an unknown key here is a transformation silently not
// applied.
var fieldKeys = map[string]bool{"from": true, "type": true, "apply": true, "default": true}

// UnmarshalYAML reads the mapping in document order.
func (f *Fields) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind != yaml.MappingNode {
		return fmt.Errorf("fields is not a mapping of column name to field")
	}
	out := make(Fields, 0, len(node.Content)/2)
	for i := 0; i+1 < len(node.Content); i += 2 {
		keyNode, valueNode := node.Content[i], node.Content[i+1]
		var field Field
		if err := keyNode.Decode(&field.Name); err != nil {
			return err
		}
		if valueNode.Kind != yaml.MappingNode {
			return fmt.Errorf("field %s is not a mapping (from, type, apply, default)", field.Name)
		}
		for j := 0; j+1 < len(valueNode.Content); j += 2 {
			var key string
			if err := valueNode.Content[j].Decode(&key); err != nil {
				return err
			}
			if !fieldKeys[key] {
				return fmt.Errorf("line %d: field %s has no %q, expected from, type, apply or default", valueNode.Content[j].Line, field.Name, key)
			}
		}
		if err := valueNode.Decode(&field); err != nil {
			return fmt.Errorf("field %s: %w", field.Name, err)
		}
		out = append(out, field)
	}
	*f = out
	return nil
}

// IDRef is the value of From that names the stored identity rather than a
// payload field.
const IDRef = "$id"

var (
	columnName = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	pathStep   = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

	// columnType is the closed list of types a generated column may have.
	// Closed because the type lands in SQL verbatim, and because a column
	// that needs a type outside this list is a column that needs a hand.
	columnType = regexp.MustCompile(`^(text|integer|int|bigint|boolean|date|timestamptz|numeric(\(\d{1,2},\d{1,2}\))?)$`)

	// literal is what Default may be: a quoted string with quotes doubled
	// inside, a number, a boolean or null. Nothing that could be a call.
	literal = regexp.MustCompile(`^('([^']|'')*'|-?[0-9]+(\.[0-9]+)?|true|false|null)$`)

	// dateFormat is what may follow "date:" — the characters a Postgres
	// to_date pattern is made of, and no quote.
	dateFormat = regexp.MustCompile(`^[A-Za-z0-9/:. -]+$`)
)

// wordApplies are the transformations that take no argument.
var wordApplies = map[string]bool{"upper": true, "lower": true, "trim": true, "nullif_empty": true}

// DateApply returns the format when an apply entry is "date:<format>".
func DateApply(entry string) (format string, ok bool) {
	return strings.CutPrefix(entry, "date:")
}

// validate reports what is wrong with the fields of one entity.
func (f Fields) validate(at func(string, ...any)) {
	seen := map[string]bool{}
	for _, field := range f {
		col := func(format string, args ...any) {
			at("field %s: "+format, append([]any{field.Name}, args...)...)
		}

		switch {
		case !columnName.MatchString(field.Name):
			col("is not a column name (lowercase letters, digits, underscore)")
		case field.Name == "fetched_at":
			col("is written by the generator on every model; leave it out")
		case seen[field.Name]:
			col("is declared twice")
		}
		seen[field.Name] = true

		switch {
		case field.From == "" && field.Default == "":
			col("has neither from nor default, so there is nothing to read")
		case field.From == IDRef:
		case field.From != "":
			for _, step := range strings.Split(field.From, ".") {
				if !pathStep.MatchString(step) {
					col("from %q is not a dotted path of field names", field.From)
					break
				}
			}
		}

		if !columnType.MatchString(field.Type) {
			col("type %q is not one of text, integer, bigint, boolean, date, timestamptz, numeric(p,s)", field.Type)
		}

		if field.Default != "" && !literal.MatchString(field.Default) {
			col("default %q is not a literal (a quoted string, a number, true, false or null)", field.Default)
		}

		dates := 0
		for i, entry := range field.Apply {
			if format, ok := DateApply(entry); ok {
				dates++
				switch {
				case !dateFormat.MatchString(format):
					col("apply %q does not carry a date format", entry)
				case field.Type != "date" && field.Type != "timestamptz":
					col("apply %q needs type date or timestamptz, not %s", entry, field.Type)
				case i != len(field.Apply)-1:
					col("apply %q must come last: it is the cast, and nothing text-shaped follows it", entry)
				}
				continue
			}
			if !wordApplies[entry] {
				col("apply %q is not one of upper, lower, trim, nullif_empty, date:<format>", entry)
			}
		}
		if dates > 1 {
			col("applies more than one date format")
		}
		if field.From == "" && len(field.Apply) > 0 {
			col("has no from, so there is no value to apply anything to")
		}
	}
}
