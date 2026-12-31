package decl

import "sort"

// The closed lists a configuration chooses from, exported so that a form
// can offer exactly what Validate accepts and nothing else. Each is derived
// from, or held beside, the table that validation reads, so the two cannot
// drift apart.

// AuthKinds is every way a rest system can be authorised to.
var AuthKinds = []string{"header", "bearer", "basic", "oauth2_client_credentials"}

// PaginationKinds is every way a rest entity's next page can be asked for.
var PaginationKinds = []string{"cursor", "page", "offset", "none"}

// Walks is how an entity is asked for over time. Incremental is read so
// that it can be refused by name, and is not offered.
var Walks = []string{"full", "window"}

// ColumnTypes is what a generated column may be cast to; numeric may also
// carry a precision and scale, as numeric(18,2).
var ColumnTypes = []string{"text", "integer", "bigint", "boolean", "date", "timestamptz", "numeric"}

// WindowFormats lists the date formats a window parameter can be rendered in.
func WindowFormats() []string {
	return sortedNames(dateFormats)
}

// ApplyWords lists the transformations that take no argument; date:<format>
// is the one that does.
func ApplyWords() []string {
	return sortedNames(wordApplies)
}

// SQLDrivers lists the databases the sql kind can dial in this binary.
func SQLDrivers() []string {
	return sortedNames(sqlDrivers)
}

func sortedNames[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for name := range m {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}
