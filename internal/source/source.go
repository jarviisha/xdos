// Package source holds the single contract between the ETL framework and an
// external system. Implementations may talk REST, SOAP, a read replica or a
// file drop; nothing about the protocol reaches this package.
package source

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Entity is the shared logical vocabulary. These names are ours, not the
// external system's — mapping a system's own table or endpoint names onto
// them is the job of each implementation, so that everything downstream sees
// one vocabulary regardless of where the data came from.
//
// A name may carry a qualifier after a dot — "ledger.hd", "inventory.w1" —
// when one logical entity has to be collected in parts: a system that serves
// its ledger one document type at a time, or a stock report that answers for
// one branch per call. The part before the dot is the vocabulary word and is
// what a transform reads by; the whole name is what a row is stored under,
// so that each part keeps its own position and its own place in the log, and
// a part that stops arriving is named rather than folded into a total.
type Entity string

const (
	Invoice    Entity = "invoice"
	Customer   Entity = "customer"
	Item       Entity = "item"
	Inventory  Entity = "inventory"
	Purchase   Entity = "purchase"
	Ledger     Entity = "ledger"
	SalesOrder Entity = "sales_order"
	Receipt    Entity = "receipt"
	Payment    Entity = "payment"
	Account    Entity = "account"
	// Warehouse entered the vocabulary with the first system that keeps its
	// warehouses as a table of their own rather than as a column of a stock
	// report.
	Warehouse Entity = "warehouse"
)

// qualifier is what may follow the dot: lowercase, digits and underscore,
// because the name ends up in file names and SQL literals, where case and
// punctuation are both ways to write the same thing twice.
var qualifier = regexp.MustCompile(`^[a-z0-9_]+$`)

// Base is the vocabulary word: the name with any qualifier removed.
func (e Entity) Base() Entity {
	base, _, _ := strings.Cut(string(e), ".")
	return Entity(base)
}

// Document lines are deliberately absent from this list. They are exploded out
// of the document payload downstream, so a line removed at the source stops
// existing as soon as the new header lands. Stored as their own entity they
// would survive in append-only storage forever and inflate every total. A
// system that genuinely serves lines from a separate endpoint needs a new
// entity here plus an explicit way to retire lines the header no longer names.
var knownEntities = []Entity{Invoice, Customer, Item, Inventory, Purchase, Ledger, SalesOrder, Receipt, Payment, Account, Warehouse}

// KnownEntities returns the logical vocabulary, sorted, for validation and
// for command output.
func KnownEntities() []Entity {
	out := append([]Entity(nil), knownEntities...)
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// Known reports whether e is part of the shared vocabulary, qualifier and
// all: "ledger.hd" is known, "ledger." and "ledger.HD" are not.
func (e Entity) Known() bool {
	base, q, qualified := strings.Cut(string(e), ".")
	if qualified && !qualifier.MatchString(q) {
		return false
	}
	for _, k := range knownEntities {
		if Entity(base) == k {
			return true
		}
	}
	return false
}

// ParseEntity converts a command-line or config value into an Entity, refusing
// anything outside the vocabulary rather than passing it through to a query
// that would quietly return nothing.
func ParseEntity(s string) (Entity, error) {
	e := Entity(s)
	if !e.Known() {
		return "", fmt.Errorf("unknown entity %q, expected one of %v, optionally qualified as name.part", s, KnownEntities())
	}
	return e, nil
}

// Source is the whole contract. The boundary is "give me records of this
// entity, continuing from here" — deliberately not HTTP-shaped, because the
// second system integrated is rarely the same protocol as the first.
type Source interface {
	// Name identifies the system in stored records. It must be stable across
	// runs: it is part of the identity of every row already written.
	Name() string

	// Entities lists what this system can supply. Values outside the shared
	// vocabulary are a defect and the framework rejects them.
	Entities() []Entity

	// Fetch returns one page of records, and the cursor to continue from.
	Fetch(context.Context, FetchRequest) (FetchPage, error)
}

// FetchRequest asks for one page.
type FetchRequest struct {
	Entity Entity

	// Cursor is empty on the first page of a walk. Otherwise it is whatever
	// the previous FetchPage returned, handed back untouched.
	Cursor string

	// Since is a hint: the moment the last complete walk of this entity
	// began, so that a record changed while that walk was reading is asked
	// for again. An implementation whose system cannot filter by change
	// time is free to ignore it and return everything; writes are idempotent.
	Since time.Time
}

// FetchPage is one page of records.
type FetchPage struct {
	Records []Record

	// Cursor is empty when the walk is finished. Any other value is stored
	// verbatim and handed back on the next Fetch. The framework never reads
	// inside it: a cursor may be an API token, a page number, an offset, a
	// keyset tuple or a file name, and a framework that understood cursors
	// would have to know every form in advance.
	Cursor string
}

// Record is one entity instance, exactly as the system returned it.
type Record struct {
	// ExternalID is the stable key in the external system. It is what
	// deduplication downstream keys on, so a blank or unstable value
	// silently multiplies rows rather than failing.
	ExternalID string

	// Payload is stored unparsed. Understanding it is the transform layer's
	// job; the collector's only job is to not lose it.
	Payload json.RawMessage
}

// Close releases a source's resources when it holds any. Sources that need it
// (SQL pools, SFTP sessions) implement io.Closer; the REST ones are spared an
// empty method by keeping Close out of the interface itself.
func Close(s Source) error {
	if c, ok := s.(io.Closer); ok {
		return c.Close()
	}
	return nil
}
