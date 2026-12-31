package contract

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// The condition a build obeys is each core model's own `config(enabled=…)`.
// CoreTables is that condition in a form a deployment can answer with, and
// nothing in a build reads it — so these tests are the only thing holding the
// two together. They compare the sets each side names rather than parsing the
// expression: an entity added to or dropped from a model's condition is what
// drifts, and that is what this catches.

var (
	configBlock = regexp.MustCompile(`(?s)\{\{\s*config\((.*?)\)\s*\}\}`)
	providedRe  = regexp.MustCompile(`provided\(([^)]*)\)`)
	derivesRe   = regexp.MustCompile(`derives\('([a-z_]+)'\)`)
	quoted      = regexp.MustCompile(`'([a-z_]+)'`)
)

// coreModels reads the core layer's models and the entities and derivations
// each one's config names.
func coreModels(t *testing.T, root string) map[string][]string {
	t.Helper()
	dir := filepath.Join(root, "dbt", "models", "core")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]string{}
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		body, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		// Only the config block: a model may also ask `provided()` in its
		// body, to take in a column where the source has one, and that is not
		// a condition for the table existing at all.
		block := configBlock.FindStringSubmatch(string(body))
		var named []string
		if block != nil {
			for _, call := range providedRe.FindAllStringSubmatch(block[1], -1) {
				for _, arg := range quoted.FindAllStringSubmatch(call[1], -1) {
					named = append(named, arg[1])
				}
			}
			for _, call := range derivesRe.FindAllStringSubmatch(block[1], -1) {
				named = append(named, "derives:"+call[1])
			}
		}
		sort.Strings(named)
		out[strings.TrimSuffix(entry.Name(), ".sql")] = compact(named)
	}
	return out
}

func compact(in []string) []string {
	var out []string
	for i, v := range in {
		if i == 0 || in[i-1] != v {
			out = append(out, v)
		}
	}
	return out
}

func TestCoreTablesMatchTheModels(t *testing.T) {
	root := repoRoot(t)
	models := coreModels(t, root)

	declared := map[string]bool{}
	for _, table := range CoreTables {
		declared[table.Name] = true
		if _, ok := models[table.Name]; !ok {
			t.Errorf("CoreTables names %s, which is not a model in dbt/models/core", table.Name)
		}
	}
	for name := range models {
		if !declared[name] {
			t.Errorf("core model %s has no entry in CoreTables: a deployment would be told it is built whatever its source provides", name)
		}
	}

	for _, table := range CoreTables {
		named, ok := models[table.Name]
		if !ok {
			continue
		}
		var mine []string
		for _, alt := range table.Alternatives {
			mine = append(mine, alt.Entities...)
			if alt.Derives != "" {
				mine = append(mine, "derives:"+alt.Derives)
			}
		}
		sort.Strings(mine)
		mine = compact(mine)
		if strings.Join(mine, ",") != strings.Join(named, ",") {
			t.Errorf("%s: config(enabled=…) names [%s], CoreTables names [%s]",
				table.Name, strings.Join(named, " "), strings.Join(mine, " "))
		}
	}
}

func TestCoreTablesNameKnownEntities(t *testing.T) {
	for _, table := range CoreTables {
		for _, alt := range table.Alternatives {
			for _, entity := range alt.Entities {
				if !Known(entity) {
					t.Errorf("%s requires %q, which is not a contract entity", table.Name, entity)
				}
			}
			if alt.Derives != "" && !derivable(alt.Derives) {
				t.Errorf("%s names derivation %q, which core does not make", table.Name, alt.Derives)
			}
		}
		switch table.Kind {
		case KindDimension, KindFact, KindIntermediate:
		default:
			t.Errorf("%s has kind %q", table.Name, table.Kind)
		}
	}
}

// A cube named here that reads another table would send an operator looking
// for a tile that is not the one they mean.
func TestCoreTableCubesReadTheirTable(t *testing.T) {
	root := repoRoot(t)
	dir := filepath.Join(root, "cube", "model", "cubes")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Skip("cube model not found beside this package")
	}
	table := regexp.MustCompile(`(?m)^\s*sql_table:\s*core\.([a-z_]+)`)
	name := regexp.MustCompile(`(?m)^\s*-?\s*name:\s*([A-Za-z]+)`)
	byTable := map[string]string{}
	for _, entry := range entries {
		body, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		on := table.FindStringSubmatch(string(body))
		cube := name.FindStringSubmatch(string(body))
		if on == nil || cube == nil {
			continue
		}
		byTable[on[1]] = cube[1]
	}
	for _, core := range CoreTables {
		switch {
		case core.Cube == "" && byTable[core.Name] != "":
			t.Errorf("%s is read by cube %s, which CoreTables does not name", core.Name, byTable[core.Name])
		case core.Cube != "" && byTable[core.Name] != core.Cube:
			t.Errorf("%s: CoreTables names cube %s, the model has %q", core.Name, core.Cube, byTable[core.Name])
		}
	}
}

func TestCoverageOfTheLedgerOnlySource(t *testing.T) {
	// A source with a ledger, openings and no book of its own: receivables,
	// payables and purchases come from the ledger, stock does not, and the
	// cash balance cannot be built at all.
	provides := []string{"invoice_line", "customer", "supplier", "account", "warehouse",
		"gl_entry", "cash_movement", "ar_opening", "ap_opening"}
	derives := []string{"receivables", "payables", "purchases"}

	built := map[string]bool{}
	for _, state := range Coverage(provides, derives) {
		built[state.Name] = state.Built
		if state.Built && len(state.Missing) > 0 {
			t.Errorf("%s is built and still reports %v missing", state.Name, state.Missing)
		}
	}
	for _, name := range []string{"fact_sales_line", "fact_gl_entry", "fact_ar_document",
		"fact_ap_aging_snapshot", "fact_purchase_line", "dim_branch"} {
		if !built[name] {
			t.Errorf("%s should be built for a ledger-first source", name)
		}
	}
	for _, name := range []string{"fact_cash_balance", "fact_inventory_movement", "fact_inventory_balance"} {
		if built[name] {
			t.Errorf("%s should not be built: the source provides nothing it reads", name)
		}
	}

	// And the shortest way to the cash balance is the one entity it lacks.
	for _, state := range Coverage(provides, derives) {
		if state.Name == "fact_cash_balance" {
			if strings.Join(state.Missing, ",") != "cash_opening" {
				t.Errorf("fact_cash_balance missing %v, want [cash_opening]", state.Missing)
			}
		}
	}

	// Turned round: cash_opening is worth exactly one table, on its own.
	var found bool
	for _, unlock := range Unlocks(provides, derives) {
		if unlock.Name != "cash_opening" {
			continue
		}
		found = true
		if !unlock.Alone || strings.Join(unlock.Tables, ",") != "fact_cash_balance" {
			t.Errorf("cash_opening unlocks %v alone=%v", unlock.Tables, unlock.Alone)
		}
	}
	if !found {
		t.Error("cash_opening is missing and unlocks a table, but Unlocks does not name it")
	}
}
