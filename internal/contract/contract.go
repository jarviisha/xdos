// Package contract names the staging entities a source can provide and the
// ones it must. The columns of each entity are declared and enforced in the
// dbt project itself, where the models are built; this package holds only
// the vocabulary, for the commands that need it before a database exists —
// the model generator and the source acceptance check.
package contract

import (
	"sort"
	"strings"
)

// Entities is every staging entity a core model may read. The executable
// form of the contract is the fixture source, one model per name here, and
// a test holds the two lists together.
var Entities = []string{
	"account", "ap_document", "ap_opening", "ap_settlement", "ar_document", "ar_opening", "ar_settlement",
	"cash_movement", "cash_opening", "customer", "gl_entry",
	"inventory_balance", "inventory_movement", "inventory_opening", "invoice_line", "item",
	"purchase_line", "sales_order_line", "supplier", "warehouse",
}

// Alternative is one way to meet a requirement: a set of entities the
// source provides, and — for a family of facts derived from the ledger — the
// declaration that its ledger is fit for that derivation.
type Alternative struct {
	Entities []string
	Derives  string
}

// Requirement is one thing a source must provide, with the ways it can.
type Requirement struct {
	Name         string
	Alternatives []Alternative
}

// Mandatory is what a source must provide to be accepted at all: the profit
// and loss, the sales, the cash and the receivables. Anything else missing
// means a tile is absent; one of these missing means the product is not a
// cockpit. Receivables can come as a receivable book, or be derived from the
// ledger given the opening balance on the day its history begins — a source
// that has neither cannot say what it is owed.
var Mandatory = []Requirement{
	{"gl_entry", []Alternative{{Entities: []string{"gl_entry"}}}},
	{"account", []Alternative{{Entities: []string{"account"}}}},
	{"invoice_line", []Alternative{{Entities: []string{"invoice_line"}}}},
	{"customer", []Alternative{{Entities: []string{"customer"}}}},
	{"cash_movement", []Alternative{{Entities: []string{"cash_movement"}}}},
	{"receivables", []Alternative{
		{Entities: []string{"ar_document"}},
		{Entities: []string{"gl_entry", "ar_opening"}, Derives: "receivables"},
	}},
}

// Satisfied reports whether the provided entities and declared derivations
// meet the requirement.
func (r Requirement) Satisfied(provided, derives map[string]bool) bool {
	for _, alt := range r.Alternatives {
		ok := alt.Derives == "" || derives[alt.Derives]
		for _, e := range alt.Entities {
			if !provided[e] {
				ok = false
			}
		}
		if ok {
			return true
		}
	}
	return false
}

// String spells the requirement the way a message needs it.
func (r Requirement) String() string {
	if len(r.Alternatives) == 1 && len(r.Alternatives[0].Entities) == 1 && r.Alternatives[0].Derives == "" {
		return r.Name
	}
	var alts []string
	for _, alt := range r.Alternatives {
		text := strings.Join(alt.Entities, "+")
		if alt.Derives != "" {
			text += " derived as " + alt.Derives
		}
		alts = append(alts, text)
	}
	return r.Name + " (" + strings.Join(alts, " or ") + ")"
}

// MandatoryList spells every requirement, for a report line.
func MandatoryList() string {
	var out []string
	for _, r := range Mandatory {
		out = append(out, r.String())
	}
	return strings.Join(out, ", ")
}

// Known reports whether a name is a staging entity.
func Known(entity string) bool {
	i := sort.SearchStrings(Entities, entity)
	return i < len(Entities) && Entities[i] == entity
}

// Unmet lists the mandatory requirements a source with these entities and
// derivations does not meet. Empty is an acceptable source; anything else is
// a cockpit with a hole in it, named so that the hole is announced rather
// than discovered.
func Unmet(provides, derives []string) []string {
	provided := map[string]bool{}
	for _, e := range provides {
		provided[e] = true
	}
	derived := map[string]bool{}
	for _, f := range derives {
		derived[f] = true
	}
	var missing []string
	for _, r := range Mandatory {
		if !r.Satisfied(provided, derived) {
			missing = append(missing, r.Name)
		}
	}
	return missing
}
