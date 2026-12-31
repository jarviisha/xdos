package contract

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// The vocabulary here and the fixture source are two spellings of one
// contract. This is what keeps them from drifting apart.
func TestEntitiesMatchTheFixture(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("..", "..", "dbt", "fixtures", "fixture", "models", "staging", "stg_*.sql"))
	if err != nil || len(files) == 0 {
		t.Skip("fixture source not found beside this package")
	}
	var fixture []string
	for _, f := range files {
		fixture = append(fixture, strings.TrimSuffix(strings.TrimPrefix(filepath.Base(f), "stg_"), ".sql"))
	}
	sort.Strings(fixture)
	if strings.Join(fixture, ",") != strings.Join(Entities, ",") {
		t.Errorf("Entities = %v\nfixture  = %v", Entities, fixture)
	}
}

func TestEntitiesAreSortedAndMandatoryIsASubset(t *testing.T) {
	if !sort.StringsAreSorted(Entities) {
		t.Fatal("Entities must be sorted: Known searches it")
	}
	for _, r := range Mandatory {
		for _, alt := range r.Alternatives {
			for _, e := range alt.Entities {
				if !Known(e) {
					t.Errorf("mandatory requirement %s names %q, not a staging entity", r.Name, e)
				}
			}
		}
	}
	if Known("journal") || !Known("gl_entry") {
		t.Error("Known does not answer for the vocabulary")
	}
}

// writeProject lays out the parts Conform reads: the project file, the rules
// it declares, and a source folder with its configuration and its models.
// What the source provides is not written anywhere — the models are the
// declaration — so the only thing the first argument says is what its ledger
// may stand in for.
func writeProject(t *testing.T, derives string, models map[string][]string) string {
	t.Helper()
	root := t.TempDir()
	project := "model-paths: [\"models\", \"../generated\"]\n" +
		"seed-paths: [\"seeds\", \"../generated/seeds\"]\n"
	if err := os.MkdirAll(filepath.Join(root, "dbt"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "dbt", "dbt_project.yml"), []byte(project), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "dbt", "seeds"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "dbt", "seeds", "_seeds.yml"), []byte("version: 2\nseeds:\n  - name: cfg_status_map\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "tenants", "acme", "seeds"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "tenants", "acme", "seeds", "cfg_status_map.csv"), []byte("status_raw\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "tenants", "acme"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "tenants", "acme", "source.yml"),
		[]byte("name: acme\nkind: rest\nderives: "+derives+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for sub, names := range models {
		dir := filepath.Join(root, "tenants", "acme", "models", "staging", sub)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		for _, n := range names {
			if err := os.WriteFile(filepath.Join(dir, "stg_"+n+".sql"), []byte("select 1"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	return root
}

func failing(checks []Check) []string {
	var out []string
	for _, c := range checks {
		if !c.OK {
			out = append(out, c.Detail)
		}
	}
	return out
}

func TestConformAcceptsASourceThatProvidesTheMandatorySet(t *testing.T) {
	root := writeProject(t, "[]",
		map[string][]string{"": {"gl_entry", "account", "invoice_line", "cash_movement", "ar_document"}, "generated": {"customer"}})
	checks, err := Conform(root, "acme")
	if err != nil {
		t.Fatal(err)
	}
	if bad := failing(checks); len(bad) > 0 {
		t.Errorf("a conforming source failed: %v", bad)
	}
}

func TestConformNamesWhatIsWrong(t *testing.T) {
	root := writeProject(t, "[]",
		map[string][]string{"": {"gl_entry", "account", "invoice_line", "customer", "item", "journal"}})
	checks, err := Conform(root, "acme")
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(failing(checks), "\n")
	for _, want := range []string{
		"not in the contract: journal",
		"not provided: cash_movement, receivables (ar_document or gl_entry+ar_opening derived as receivables)",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("failures do not say %q:\n%s", want, got)
		}
	}
}

// A ledger and an opening balance are the other way to say what is owed.
func TestConformAcceptsReceivablesDerivedFromTheLedger(t *testing.T) {
	root := writeProject(t, "[receivables]",
		map[string][]string{"": {"gl_entry", "account", "invoice_line", "customer", "cash_movement", "ar_opening"}})
	checks, err := Conform(root, "acme")
	if err != nil {
		t.Fatal(err)
	}
	if bad := failing(checks); len(bad) > 0 {
		t.Errorf("a source with a ledger and an opening failed: %v", bad)
	}
}

// A source with no folder of its own provides nothing, and the first thing
// said about it has to be that rather than a list of what it is missing.
func TestConformRefusesASourceWithNoModels(t *testing.T) {
	root := writeProject(t, "[]", nil)
	checks, err := Conform(root, "other")
	if err != nil {
		t.Fatal(err)
	}
	if len(checks) == 0 || checks[0].OK || !strings.Contains(checks[0].Detail, "nothing of this source") {
		t.Fatalf("checks = %+v", checks)
	}
}

// A ledger and an opening are only the receivables when the deployment has
// said its ledger is fit for that; the entities alone do not decide it.
func TestConformNeedsTheDerivationDeclared(t *testing.T) {
	root := writeProject(t, "[]",
		map[string][]string{"": {"gl_entry", "account", "invoice_line", "customer", "cash_movement", "ar_opening"}})
	checks, err := Conform(root, "acme")
	if err != nil {
		t.Fatal(err)
	}
	if bad := failing(checks); len(bad) != 1 || !strings.Contains(bad[0], "receivables") {
		t.Fatalf("failures = %v, want the receivables requirement alone", bad)
	}
}

// A deployment's models and rules join the project only through the folder
// the preparation step writes; a project file without those entries builds no
// staging at all, and dbt's first word about it is a missing ref in core.
func TestConformNeedsTheSourceFoldersOnThePath(t *testing.T) {
	root := writeProject(t, "[receivables]",
		map[string][]string{"": {"gl_entry", "account", "invoice_line", "customer", "cash_movement", "ar_opening"}})
	project := filepath.Join(root, "dbt", "dbt_project.yml")
	body, err := os.ReadFile(project)
	if err != nil {
		t.Fatal(err)
	}
	stripped := strings.Replace(string(body), `, "../generated"`, "", 1)
	stripped = strings.Replace(stripped, `, "../generated/seeds"`, "", 1)
	if err := os.WriteFile(project, []byte(stripped), 0o600); err != nil {
		t.Fatal(err)
	}
	checks, err := Conform(root, "acme")
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(failing(checks), "\n")
	for _, want := range []string{"model-paths needs ../generated", "seed-paths needs ../generated/seeds"} {
		if !strings.Contains(got, want) {
			t.Errorf("failures do not say %q:\n%s", want, got)
		}
	}
}

// A rule file nobody declared loads untyped and is read by nothing, so it
// stays a failure. One the folder does not ship is not: the deployment may
// hold it in its database, and the preparation step is what refuses to build
// when nowhere has it.
func TestConformHoldsTheSeedsToTheDeclaration(t *testing.T) {
	root := writeProject(t, "[receivables]",
		map[string][]string{"": {"gl_entry", "account", "invoice_line", "customer", "cash_movement", "ar_opening"}})
	seeds := filepath.Join(root, "tenants", "acme", "seeds")
	if err := os.Rename(filepath.Join(seeds, "cfg_status_map.csv"), filepath.Join(seeds, "cfg_status_mapp.csv")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(seeds, "ar_opening.csv"), []byte("customer_id\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	checks, err := Conform(root, "acme")
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(failing(checks), "\n")
	if !strings.Contains(got, "shipped but not in _seeds.yml: cfg_status_mapp") {
		t.Errorf("failures do not name the undeclared file:\n%s", got)
	}
	if strings.Contains(got, "declared in _seeds.yml but not shipped") {
		t.Errorf("a rule held in the deployment's database is not a failure here:\n%s", got)
	}
	if strings.Contains(got, "ar_opening") {
		t.Errorf("an opening file is the source's to ship, not a cfg_ seed:\n%s", got)
	}
}
