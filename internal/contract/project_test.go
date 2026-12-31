package contract

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// Only the source being built has its folder on the dbt project, so a
// declaration in a properties file, or a test's ref, that names a model no
// source has is not something dbt is left to notice — its warning for that
// case is silenced, because it would fire on every build for every entity
// the source does not provide. These tests hold what the warning covered,
// exactly rather than loosely: every name in a properties file is a model
// that exists, and every ref in a singular test is too.

func repoRoot(t *testing.T) string {
	t.Helper()
	root := filepath.Join("..", "..")
	if _, err := os.Stat(filepath.Join(root, "dbt", "dbt_project.yml")); err != nil {
		t.Skip("dbt project not found beside this package")
	}
	return root
}

func declaredNames(t *testing.T, path, section string) []string {
	t.Helper()
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var parsed map[string]yaml.Node
	if err := yaml.Unmarshal(body, &parsed); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	var entries []struct {
		Name string `yaml:"name"`
	}
	if node, ok := parsed[section]; ok {
		if err := node.Decode(&entries); err != nil {
			t.Fatalf("%s: %s: %v", path, section, err)
		}
	}
	var names []string
	for _, n := range entries {
		names = append(names, n.Name)
	}
	sort.Strings(names)
	return names
}

func fileStems(t *testing.T, pattern string) []string {
	t.Helper()
	files, err := filepath.Glob(pattern)
	if err != nil {
		t.Fatal(err)
	}
	var stems []string
	for _, f := range files {
		stems = append(stems, strings.TrimSuffix(filepath.Base(f), filepath.Ext(f)))
	}
	sort.Strings(stems)
	return stems
}

// The contract file declares one model per entity in the vocabulary, and
// nothing else: a name misspelled there is a staging table built with no
// contract on it.
func TestStagingContractDeclaresEveryEntityOnce(t *testing.T) {
	root := repoRoot(t)
	got := declaredNames(t, filepath.Join(root, "dbt", "models", "staging", "_stg_models.yml"), "models")
	var want []string
	for _, e := range Entities {
		want = append(want, "stg_"+e)
	}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("_stg_models.yml declares %v\nvocabulary is        %v", got, want)
	}
}

// Every core declaration is a file. The other direction is not a rule: an
// intermediate model may go undeclared.
func TestCoreDeclarationsAreFiles(t *testing.T) {
	root := repoRoot(t)
	files := map[string]bool{}
	for _, s := range fileStems(t, filepath.Join(root, "dbt", "models", "core", "*.sql")) {
		files[s] = true
	}
	for _, name := range declaredNames(t, filepath.Join(root, "dbt", "models", "core", "_core_models.yml"), "models") {
		if !files[name] {
			t.Errorf("_core_models.yml declares %q, and no such file is under core/", name)
		}
	}
}

// The cfg_* seeds are declared once, and the fixture ships every one of
// them; that a deployment does too is the acceptance gate's business.
func TestSeedDeclarationsMatchTheFixtureFiles(t *testing.T) {
	root := repoRoot(t)
	got := declaredNames(t, filepath.Join(root, "dbt", "seeds", "_seeds.yml"), "seeds")
	want := fileStems(t, filepath.Join(root, "dbt", "fixtures", "fixture", "seeds", "*.csv"))
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("_seeds.yml declares %v\nfixture ships      %v", got, want)
	}
}

// A singular test names what it reads with ref; a name that is no model or
// seed would make dbt drop the test, silently now.
func TestSingularTestsRefWhatExists(t *testing.T) {
	root := repoRoot(t)
	exists := map[string]bool{}
	for _, s := range fileStems(t, filepath.Join(root, "dbt", "models", "core", "*.sql")) {
		exists[s] = true
	}
	for _, s := range fileStems(t, filepath.Join(root, "dbt", "fixtures", "fixture", "seeds", "*.csv")) {
		exists[s] = true
	}
	for _, e := range Entities {
		exists["stg_"+e] = true
	}
	tests, err := filepath.Glob(filepath.Join(root, "dbt", "tests", "*.sql"))
	if err != nil || len(tests) == 0 {
		t.Fatal("no singular tests found")
	}
	ref := regexp.MustCompile(`ref\('([^']+)'\)`)
	for _, f := range tests {
		body, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range ref.FindAllStringSubmatch(string(body), -1) {
			if !exists[m[1]] {
				t.Errorf("%s refs %q, which is no core model, contract entity or cfg seed", filepath.Base(f), m[1])
			}
		}
	}
}

// The columns a mapping has to produce are read from the enforced contract
// itself, so this holds the reader to the file rather than to a second list.
func TestColumnsComeFromTheEnforcedContract(t *testing.T) {
	root := repoRoot(t)
	columns, err := LoadColumns(filepath.Join(root, "dbt", "models", "staging", "_stg_models.yml"))
	if err != nil {
		t.Fatalf("LoadColumns: %v", err)
	}

	for _, entity := range Entities {
		declared, ok := columns[entity]
		if !ok {
			t.Errorf("%s is in the vocabulary and has no columns in the contract", entity)
			continue
		}
		var sawGenerated bool
		for _, c := range declared {
			if c.Type == "" {
				t.Errorf("%s.%s has no type, and the type is what dbt enforces", entity, c.Name)
			}
			if c.Name == Generated {
				sawGenerated = true
			}
		}
		if !sawGenerated {
			t.Errorf("%s does not end with %s", entity, Generated)
		}
	}

	// One model read whole, so a change in shape fails here rather than in a
	// deployment: account is the smallest and the one a mapping is written
	// against first.
	want := []Column{
		{"account_code", "text"}, {"account_name", "text"},
		{"parent_code", "text"}, {"is_active", "boolean"}, {"fetched_at", "timestamptz"},
	}
	got := columns["account"]
	if len(got) != len(want) {
		t.Fatalf("account has %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("account column %d is %v, want %v", i, got[i], want[i])
		}
	}
}
