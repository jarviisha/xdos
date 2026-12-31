package contract

import "sort"

// The core tables and what each one needs before it is built at all.
//
// The condition itself lives in each model's own `config(enabled=…)`, in the
// transform project, and that stays the only thing a build obeys. This is the
// same condition in a form a running deployment can answer with — the api
// image carries the contract's declarations, not the models — so that the
// people who run a deployment can see which tiles their source earns and what
// is missing from the ones it does not. A test holds the two together: every
// core model has an entry here, every entry names a model, and the entities
// and derivations each side mentions are the same set.
//
// Kind is what the reader calls the table, not what dbt does: a dimension, a
// fact, or the intermediate step behind one.
type CoreTable struct {
	Name string
	Kind string
	// Cube that reads this table, empty where no cube does — the settlement
	// facts have none, because no tile reads settlements one by one.
	Cube string
	// The ways the table can be built. Empty means always: the table reads
	// only what every accepted source must provide.
	Alternatives []Alternative
}

// Kinds of core table, in the order a reader meets them.
const (
	KindDimension    = "dimension"
	KindFact         = "fact"
	KindIntermediate = "intermediate"
)

// CoreTables is every model in the core layer.
var CoreTables = []CoreTable{
	{Name: "dim_date", Kind: KindDimension},
	{Name: "dim_branch", Kind: KindDimension, Cube: "Branches"},
	{Name: "dim_customer", Kind: KindDimension, Cube: "Customers"},
	{Name: "dim_account", Kind: KindDimension, Cube: "Accounts", Alternatives: one("account")},
	{Name: "dim_item", Kind: KindDimension, Cube: "Items", Alternatives: one("item")},
	{Name: "dim_supplier", Kind: KindDimension, Cube: "Suppliers", Alternatives: one("supplier")},
	{Name: "dim_warehouse", Kind: KindDimension, Cube: "Warehouses", Alternatives: one("warehouse")},

	{Name: "fact_sales_line", Kind: KindFact, Cube: "Sales"},
	{Name: "fact_target", Kind: KindFact, Cube: "Targets"},
	{Name: "fact_gl_entry", Kind: KindFact, Cube: "GeneralLedger", Alternatives: one("gl_entry")},
	{Name: "fact_cash_movement", Kind: KindFact, Cube: "CashMovements", Alternatives: one("cash_movement")},
	{Name: "fact_sales_order_line", Kind: KindFact, Cube: "SalesOrders", Alternatives: one("sales_order_line")},
	{Name: "fact_cash_balance", Kind: KindFact, Cube: "CashBalances", Alternatives: one("cash_movement", "cash_opening")},

	{Name: "fact_ar_document", Kind: KindFact, Cube: "Receivables", Alternatives: []Alternative{
		{Entities: []string{"ar_document"}},
		{Entities: []string{"gl_entry", "ar_opening"}, Derives: "receivables"},
	}},
	{Name: "fact_ar_settlement", Kind: KindFact, Alternatives: []Alternative{
		{Entities: []string{"ar_document", "ar_settlement"}},
		{Entities: []string{"gl_entry", "ar_opening"}, Derives: "receivables"},
	}},
	{Name: "fact_ar_aging_snapshot", Kind: KindFact, Cube: "ReceivablesAging", Alternatives: []Alternative{
		{Entities: []string{"ar_document", "ar_settlement"}},
		{Entities: []string{"gl_entry", "ar_opening"}, Derives: "receivables"},
	}},
	{Name: "fact_ap_document", Kind: KindFact, Cube: "Payables", Alternatives: []Alternative{
		{Entities: []string{"ap_document"}},
		{Entities: []string{"gl_entry", "ap_opening"}, Derives: "payables"},
	}},
	{Name: "fact_ap_settlement", Kind: KindFact, Alternatives: []Alternative{
		{Entities: []string{"ap_document", "ap_settlement"}},
		{Entities: []string{"gl_entry", "ap_opening"}, Derives: "payables"},
	}},
	{Name: "fact_ap_aging_snapshot", Kind: KindFact, Cube: "PayablesAging", Alternatives: []Alternative{
		{Entities: []string{"ap_document", "ap_settlement"}},
		{Entities: []string{"gl_entry", "ap_opening"}, Derives: "payables"},
	}},
	{Name: "fact_purchase_line", Kind: KindFact, Cube: "Purchases", Alternatives: []Alternative{
		{Entities: []string{"purchase_line"}},
		{Entities: []string{"gl_entry", "supplier"}, Derives: "purchases"},
	}},
	{Name: "fact_inventory_movement", Kind: KindFact, Cube: "InventoryMovements", Alternatives: []Alternative{
		{Entities: []string{"inventory_movement", "warehouse"}},
		{Entities: []string{"gl_entry", "warehouse"}, Derives: "stock"},
	}},
	{Name: "fact_inventory_balance", Kind: KindFact, Cube: "InventoryBalances", Alternatives: []Alternative{
		{Entities: []string{"inventory_balance", "warehouse"}},
		{Entities: []string{"inventory_movement", "inventory_opening", "warehouse"}},
		{Entities: []string{"gl_entry", "inventory_opening", "warehouse"}, Derives: "stock"},
	}},
	{Name: "int_inventory_balance_derived", Kind: KindIntermediate, Alternatives: []Alternative{
		{Entities: []string{"inventory_movement", "inventory_opening", "warehouse"}},
		{Entities: []string{"gl_entry", "inventory_opening", "warehouse"}, Derives: "stock"},
	}},
}

func one(entities ...string) []Alternative {
	return []Alternative{{Entities: entities}}
}

// TableState is one core table as it stands for a given source: whether it is
// built, and — when it is not — the shortest list of entities and derivations
// that would build it. Shortest, because a table with two roads to it should
// be reported as the nearer one rather than as every way at once.
type TableState struct {
	CoreTable
	Built bool
	// What is still needed, by the cheapest alternative. Entities by name; a
	// derivation as "derives:<family>", because it is declared rather than
	// collected and the reader has to know which of the two they are short of.
	Missing []string
}

// Coverage reports every core table against what a source provides and what
// its configuration says its ledger may stand in for.
func Coverage(provides, derives []string) []TableState {
	provided := map[string]bool{}
	for _, e := range provides {
		provided[e] = true
	}
	derived := map[string]bool{}
	for _, f := range derives {
		derived[f] = true
	}

	out := make([]TableState, 0, len(CoreTables))
	for _, table := range CoreTables {
		state := TableState{CoreTable: table}
		if len(table.Alternatives) == 0 {
			state.Built = true
			out = append(out, state)
			continue
		}
		for _, alt := range table.Alternatives {
			var missing []string
			for _, e := range alt.Entities {
				if !provided[e] {
					missing = append(missing, e)
				}
			}
			if alt.Derives != "" && !derived[alt.Derives] {
				missing = append(missing, "derives:"+alt.Derives)
			}
			if len(missing) == 0 {
				state.Built = true
				state.Missing = nil
				break
			}
			if state.Missing == nil || len(missing) < len(state.Missing) {
				state.Missing = missing
			}
		}
		out = append(out, state)
	}
	return out
}

// Unlocks lists, for everything a source does not provide yet, the core
// tables adding it would build — on its own, or together with the other
// things named beside it. Ordered by how much each one earns, because an
// implementer with a day to spend should spend it on the entity that lights
// the most tiles.
type Unlock struct {
	// The entity or derivation, as Missing spells it.
	Name string
	// Tables it would help build, by name.
	Tables []string
	// Whether adding this one thing alone builds them, or whether the tables
	// need something else as well.
	Alone bool
}

// Unlocks reads Coverage and turns it round: from what is missing per table
// to what each missing thing is worth.
func Unlocks(provides, derives []string) []Unlock {
	tables := map[string][]string{}
	alone := map[string]bool{}
	for _, state := range Coverage(provides, derives) {
		if state.Built {
			continue
		}
		for _, name := range state.Missing {
			tables[name] = append(tables[name], state.Name)
			if len(state.Missing) == 1 {
				alone[name] = true
			}
		}
	}
	out := make([]Unlock, 0, len(tables))
	for name, built := range tables {
		sort.Strings(built)
		out = append(out, Unlock{Name: name, Tables: built, Alone: alone[name]})
	}
	sort.Slice(out, func(i, j int) bool {
		if len(out[i].Tables) != len(out[j].Tables) {
			return len(out[i].Tables) > len(out[j].Tables)
		}
		return out[i].Name < out[j].Name
	})
	return out
}
