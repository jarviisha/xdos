package contract

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The declaration names every column under the types it seeds them as, and
// only the columns it has a test for under columns:. Reading the second list
// alone leaves a rule editable in one column out of four — which is what the
// console offered until this was fixed.
func TestSeedRulesReadEveryDeclaredColumn(t *testing.T) {
	rules, err := SeedRules(filepath.Join("..", "..", "dbt", "seeds", "_seeds.yml"))
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	target, ok := rules["cfg_target"]
	if !ok {
		t.Fatalf("no cfg_target in %v", rules)
	}
	want := []string{"period", "branch_id", "metric", "value"}
	if strings.Join(target.Columns, ",") != strings.Join(want, ",") {
		t.Errorf("columns %v, want %v", target.Columns, want)
	}
	if target.Types["value"] != "numeric(18,2)" || target.Types["period"] != "date" {
		t.Errorf("types %v", target.Types)
	}
	if len(target.Accepted["metric"]) == 0 {
		t.Errorf("accepted values %v", target.Accepted)
	}

	accounts := rules["cfg_account_map"]
	if !accounts.Unique["account_prefix"] || !accounts.NotNull["account_prefix"] {
		t.Errorf("account_prefix tests: unique %v not_null %v", accounts.Unique, accounts.NotNull)
	}
}

func declaration(t *testing.T) SeedRule {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "_seeds.yml")
	body := `version: 2
seeds:
  - name: cfg_thing
    config:
      column_types:
        code_prefix: text
        role: text
        weight: numeric(18,2)
        counts: boolean
        day: date
        note: text
    columns:
      - name: code_prefix
        data_tests:
          - unique
          - not_null
      - name: role
        data_tests:
          - accepted_values:
              arguments:
                values: ["revenue", "cogs"]
`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	rules, err := SeedRules(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	return rules["cfg_thing"]
}

func TestCheckRuleRefusesWhatTheBuildWouldRefuse(t *testing.T) {
	rule := declaration(t)
	for _, tc := range []struct {
		name string
		row  map[string]any
		want string
	}{
		{"a column no model reads", map[string]any{"code_prefix": "511", "banana": "x"}, "has no column banana"},
		{"an empty value a test forbids", map[string]any{"code_prefix": ""}, "cannot be empty"},
		{"a value outside the accepted list", map[string]any{"code_prefix": "511", "role": "profit"}, "is not one of"},
		{"a number that is not one", map[string]any{"code_prefix": "511", "weight": "a lot"}, "must be a number"},
		{"a boolean that is not one", map[string]any{"code_prefix": "511", "counts": "yes"}, "must be true or false"},
		{"a date written another way", map[string]any{"code_prefix": "511", "day": "31/01/2026"}, "must be a date"},
	} {
		problems, _ := CheckRule(rule, []map[string]any{tc.row})
		if len(problems) == 0 {
			t.Errorf("%s: accepted %v", tc.name, tc.row)
			continue
		}
		if !strings.Contains(problems[0].String(), tc.want) {
			t.Errorf("%s: %q does not say %q", tc.name, problems[0].String(), tc.want)
		}
	}

	// A value repeated in a column declared unique fails the build, which is
	// hours later and reads as a build failure rather than as a typo.
	problems, _ := CheckRule(rule, []map[string]any{
		{"code_prefix": "511", "role": "revenue"},
		{"code_prefix": "511", "role": "cogs"},
	})
	if len(problems) != 1 || !strings.Contains(problems[0].Message, "already given on row 1") {
		t.Errorf("duplicate: %v", problems)
	}
	if problems[0].Row != 2 {
		t.Errorf("reported on row %d, want the second", problems[0].Row)
	}
}

// A prefix that covers another is how one rule is meant to be written and how
// another double counts, so it is said rather than refused.
func TestCheckRuleWarnsAboutACoveredPrefix(t *testing.T) {
	rule := declaration(t)
	problems, warnings := CheckRule(rule, []map[string]any{
		{"code_prefix": "511", "role": "revenue"},
		{"code_prefix": "5113", "role": "revenue"},
	})
	if len(problems) != 0 {
		t.Fatalf("refused: %v", problems)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0].Message, "covered by 511") {
		t.Fatalf("warnings %v", warnings)
	}
	if warnings[0].Row != 2 {
		t.Errorf("warned on row %d, want the covering one", warnings[0].Row)
	}
}

func TestCheckRuleAcceptsARuleThatHolds(t *testing.T) {
	rule := declaration(t)
	problems, warnings := CheckRule(rule, []map[string]any{
		{"code_prefix": "511", "role": "revenue", "weight": "1.5", "counts": "true", "day": "2026-01-31", "note": ""},
		{"code_prefix": "632", "role": "cogs", "weight": "", "counts": "false", "day": "", "note": "cost"},
	})
	if len(problems) != 0 || len(warnings) != 0 {
		t.Fatalf("problems %v warnings %v", problems, warnings)
	}
}

// A rule this build does not declare has no columns to check against, and is
// still a rule a deployment keeps: its own opening balances, say.
func TestCheckRuleLeavesAnUndeclaredRuleAlone(t *testing.T) {
	problems, warnings := CheckRule(SeedRule{Name: "cfg_own"}, []map[string]any{{"anything": "at all"}})
	if len(problems) != 0 || len(warnings) != 0 {
		t.Fatalf("problems %v warnings %v", problems, warnings)
	}
}
