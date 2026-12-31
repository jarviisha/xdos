package console

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"xdos/internal/source/decl"
)

// A record read from a source during a dry run, as the console checks it: the
// identity the collector would store it under, and the payload as it came
// back.
type SampleRecord struct {
	ExternalID string
	Payload    any
}

// FieldProbe is one declared column read against records the source actually
// returned. A path that names nothing produces a column of nulls in the
// generated staging model and no error anywhere — the source answers, the
// run succeeds, the tile is empty — so this is the one place a misspelled
// path is ever noticed.
type FieldProbe struct {
	Column string `json:"column"`
	From   string `json:"from,omitempty"`
	// Present, Null and Absent count the sample records: a value there, a
	// value explicitly null, and a path the record does not carry at all.
	// The last is the one that means the mapping is wrong; the middle one
	// may only mean the field is optional.
	Present int    `json:"present"`
	Null    int    `json:"null"`
	Absent  int    `json:"absent"`
	Sample  string `json:"sample,omitempty"`
	// Constant is a column with no path: the generator writes its default
	// as a literal, so there is nothing to read from a record.
	Constant bool `json:"constant,omitempty"`
}

// PayloadKey is one path the sample records carry, with how many of them
// carry it. Shown beside the probe because the two answer opposite halves of
// the same question: what was asked for and not found, and what came back and
// is not read.
type PayloadKey struct {
	Path  string `json:"path"`
	Count int    `json:"count"`
	Kind  string `json:"kind"`
	// Mapped is true for a path a declared field reads. False on every path
	// of a source whose staging model is hand-written, which is why the page
	// only draws attention to unmapped paths where fields are declared.
	Mapped bool   `json:"mapped"`
	Sample string `json:"sample,omitempty"`
}

// maxKeys bounds the census. A row of a large ERP is two hundred
// columns wide and its lines nest; this is room for such a record and a stop
// well before a page that cannot be read.
const maxKeys = 600

// keyDepth is how far into a payload the census goes. Deeper than the paths a
// fields block is allowed to name, and shallow enough that a document with
// its lines attached does not become a thousand rows.
const keyDepth = 4

// ProbeFields reads every declared column out of the sample, the way the
// generated staging model will read it.
func ProbeFields(fields []FieldRef, records []SampleRecord) []FieldProbe {
	out := make([]FieldProbe, 0, len(fields))
	for _, field := range fields {
		probe := FieldProbe{Column: field.Column, From: field.From}
		if field.From == "" {
			probe.Constant = true
			probe.Sample = field.Default
			out = append(out, probe)
			continue
		}
		for _, record := range records {
			value, found := resolve(record, field.From)
			switch {
			case !found:
				probe.Absent++
			case value == nil:
				probe.Null++
			default:
				probe.Present++
				if probe.Sample == "" {
					probe.Sample = spellValue(value)
				}
			}
		}
		out = append(out, probe)
	}
	return out
}

// Keys is every path the sample carries, sorted by path so that two runs of
// the same entity read the same way.
func Keys(fields []FieldRef, records []SampleRecord) []PayloadKey {
	mapped := map[string]bool{}
	for _, field := range fields {
		if field.From != "" {
			mapped[field.From] = true
		}
	}

	seen := map[string]*PayloadKey{}
	for _, record := range records {
		walkKeys(record.Payload, "", 1, seen)
	}
	out := make([]PayloadKey, 0, len(seen))
	for _, key := range seen {
		key.Mapped = mapped[key.Path]
		out = append(out, *key)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	if len(out) > maxKeys {
		out = out[:maxKeys]
	}
	return out
}

// resolve reads one dotted path out of one record. The identity reference is
// answered from the stored key rather than from the payload, which is the
// only way a record with a composite key can be read at all.
func resolve(record SampleRecord, path string) (any, bool) {
	if path == decl.IDRef {
		if record.ExternalID == "" {
			return nil, false
		}
		return record.ExternalID, true
	}
	var value any = record.Payload
	for _, step := range strings.Split(path, ".") {
		object, ok := value.(map[string]any)
		if !ok {
			return nil, false
		}
		value, ok = object[step]
		if !ok {
			return nil, false
		}
	}
	return value, true
}

func walkKeys(value any, prefix string, depth int, into map[string]*PayloadKey) {
	object, ok := value.(map[string]any)
	if !ok || depth > keyDepth {
		return
	}
	for name, child := range object {
		path := name
		if prefix != "" {
			path = prefix + "." + name
		}
		key, known := into[path]
		if !known {
			if len(into) >= maxKeys {
				continue
			}
			key = &PayloadKey{Path: path, Kind: kindOf(child)}
			into[path] = key
		}
		key.Count++
		// The first record that carries a value decides what the path looks
		// like; a later null must not overwrite it, or a column that is
		// usually filled reads as empty because one record was.
		if key.Kind == "null" && child != nil {
			key.Kind = kindOf(child)
		}
		if key.Sample == "" && child != nil {
			key.Sample = spellValue(child)
		}
		walkKeys(child, path, depth+1, into)
	}
}

func kindOf(value any) string {
	switch value.(type) {
	case nil:
		return "null"
	case bool:
		return "bool"
	case float64, int, int64:
		return "number"
	case string:
		return "text"
	case []any:
		return "list"
	case map[string]any:
		return "object"
	default:
		return "value"
	}
}

// maxSample is how much of a value is shown. Long enough to recognise a date,
// a code or a name; short enough that a description field does not push the
// column it is in off the page.
const maxSample = 60

func spellValue(value any) string {
	var text string
	switch typed := value.(type) {
	case string:
		text = typed
	case float64:
		text = strconv.FormatFloat(typed, 'f', -1, 64)
	case map[string]any:
		return fmt.Sprintf("{%d}", len(typed))
	case []any:
		return fmt.Sprintf("[%d]", len(typed))
	default:
		text = fmt.Sprint(typed)
	}
	if len(text) > maxSample {
		return text[:maxSample] + "…"
	}
	return text
}
