package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"xdos/internal/console"
)

type fakeRules struct {
	saved map[string]console.Rule
}

func (f *fakeRules) Current(context.Context) (map[string]console.Rule, error) {
	if f.saved == nil {
		f.saved = map[string]console.Rule{}
	}
	return f.saved, nil
}

func (f *fakeRules) History(_ context.Context, name string, _ int) ([]console.Rule, error) {
	if rule, ok := f.saved[name]; ok {
		return []console.Rule{rule}, nil
	}
	return nil, nil
}

func (f *fakeRules) Get(_ context.Context, version int64) (*console.Rule, error) {
	for _, rule := range f.saved {
		if rule.Version == version {
			return &rule, nil
		}
	}
	return nil, nil
}

func (f *fakeRules) Save(_ context.Context, name string, rows []map[string]any, by, note string) (console.Rule, error) {
	if f.saved == nil {
		f.saved = map[string]console.Rule{}
	}
	rule := console.Rule{Name: name, Version: int64(len(f.saved) + 1), SavedBy: by, Note: note, Rows: rows}
	f.saved[name] = rule
	return rule, nil
}

// withRules gives the api a rules store and a declaration of its own, so the
// test says what the project reads rather than depending on where it is run
// from.
func withRules(t *testing.T, a *server, declaration string) *fakeRules {
	t.Helper()
	path := filepath.Join(t.TempDir(), "_seeds.yml")
	if err := os.WriteFile(path, []byte(declaration), 0o600); err != nil {
		t.Fatal(err)
	}
	rules := &fakeRules{}
	a.rules = rules
	a.seedDeclaration = path
	return rules
}

const ruleDeclaration = `version: 2
seeds:
  - name: cfg_account_map
    columns:
      - name: account_prefix
      - name: role
      - name: note
`

// The rules are what a deployment's own people argue about, so the console
// writes them; what it must not write is a column the transform layer does
// not read, which would be a rule somebody believes is being applied.
func TestARuleIsSavedAndItsColumnsAreHeldToTheDeclaration(t *testing.T) {
	a, signer := newTestAPI(t)
	rules := withRules(t, a, ruleDeclaration)

	rec := httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodPut, "/api/console/rules/cfg_account_map",
		`{"rows":[{"account_prefix":"511","role":"revenue","note":"doanh thu"}],"note":"first"}`, "*"))
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if got := rules.saved["cfg_account_map"]; len(got.Rows) != 1 || got.Rows[0]["role"] != "revenue" {
		t.Fatalf("saved %+v", got)
	}

	rec = httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodPut, "/api/console/rules/cfg_account_map",
		`{"rows":[{"account_prefix":"511","rôle":"revenue"}]}`, "*"))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("a column nothing reads was accepted: %d %s", rec.Code, rec.Body)
	}
	if !strings.Contains(rec.Body.String(), "rôle") {
		t.Errorf("the refusal does not name the column: %s", rec.Body)
	}
}

// A rule the project declares and nobody has saved is shown with its columns
// and no rows: that is the truth about it, and where somebody starts.
func TestADeclaredRuleWithNoRowsIsStillShown(t *testing.T) {
	a, signer := newTestAPI(t)
	withRules(t, a, ruleDeclaration)

	rec := httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodGet, "/api/console/rules/cfg_account_map", "", "*"))
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var body struct {
		Columns []string `json:"columns"`
		Saved   bool     `json:"saved"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Saved || len(body.Columns) != 3 {
		t.Fatalf("body %+v", body)
	}

	rec = httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodGet, "/api/console/rules/cfg_nothing", "", "*"))
	if rec.Code != http.StatusNotFound {
		t.Errorf("a rule the project does not declare answered %d", rec.Code)
	}
}

func TestTheRulePagesRefuseASessionThatIsNotAnAdministrator(t *testing.T) {
	a, signer := newTestAPI(t)
	withRules(t, a, ruleDeclaration)

	for _, tc := range []struct{ method, path, body string }{
		{http.MethodGet, "/api/console/rules", ""},
		{http.MethodGet, "/api/console/rules/cfg_account_map", ""},
		{http.MethodPut, "/api/console/rules/cfg_account_map", `{"rows":[]}`},
		{http.MethodGet, "/api/console/rules/cfg_account_map/versions", ""},
	} {
		rec := httptest.NewRecorder()
		routes(a).ServeHTTP(rec, adminRequest(t, signer, tc.method, tc.path, tc.body, "B01"))
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s %s answered %d to a scoped account", tc.method, tc.path, rec.Code)
		}
	}
}

// The declaration as the project writes it: every column under the type it
// is seeded as, and a test on the few that carry one.
const typedRuleDeclaration = `version: 2
seeds:
  - name: cfg_target
    config:
      column_types:
        period: date
        branch_id: text
        metric: text
        value: numeric(18,2)
    columns:
      - name: metric
        data_tests:
          - accepted_values:
              arguments:
                values: ["net_revenue", "collections"]
  - name: cfg_account_map
    config:
      column_types:
        account_prefix: text
        role: text
        note: text
    columns:
      - name: account_prefix
        data_tests:
          - unique
          - not_null
`

// A column the project declares a type for and no test on is a column the
// transform layer reads. Offering only the tested ones left a plan figure
// editable in its metric and nothing else, and refused the value.
func TestAColumnWithNoTestIsStillEditable(t *testing.T) {
	a, signer := newTestAPI(t)
	rules := withRules(t, a, typedRuleDeclaration)

	rec := httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodGet, "/api/console/rules/cfg_target", "", "*"))
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var shown struct {
		Columns []string `json:"columns"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &shown); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if strings.Join(shown.Columns, ",") != "period,branch_id,metric,value" {
		t.Fatalf("columns %v", shown.Columns)
	}

	rec = httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodPut, "/api/console/rules/cfg_target",
		`{"rows":[{"period":"2026-01-01","branch_id":"B01","metric":"net_revenue","value":"1000000"}]}`, "*"))
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if got := rules.saved["cfg_target"]; len(got.Rows) != 1 || got.Rows[0]["value"] != "1000000" {
		t.Fatalf("saved %+v", got)
	}
}

// What the build would refuse is refused here, where the person who typed it
// is still looking at it — a value outside the accepted list, a date written
// another way, a key given twice.
func TestARuleIsRefusedOnWhatTheBuildWouldRefuse(t *testing.T) {
	a, signer := newTestAPI(t)
	withRules(t, a, typedRuleDeclaration)

	for _, tc := range []struct{ name, body, says string }{
		{"a metric nothing reads", `{"rows":[{"metric":"revenue","period":"2026-01-01"}]}`, "is not one of"},
		{"a date written another way", `{"rows":[{"metric":"net_revenue","period":"01/2026"}]}`, "must be a date"},
		{"a figure that is not a number", `{"rows":[{"metric":"net_revenue","value":"một tỷ"}]}`, "must be a number"},
	} {
		rec := httptest.NewRecorder()
		routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodPut, "/api/console/rules/cfg_target", tc.body, "*"))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", tc.name, rec.Code, rec.Body)
			continue
		}
		if !strings.Contains(rec.Body.String(), tc.says) {
			t.Errorf("%s: %s", tc.name, rec.Body)
		}
	}

	rec := httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodPut, "/api/console/rules/cfg_account_map",
		`{"rows":[{"account_prefix":"511","role":"revenue"},{"account_prefix":"511","role":"cogs"}]}`, "*"))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("a prefix given twice was saved: %d %s", rec.Code, rec.Body)
	}
	var refusal struct {
		Problems []struct {
			Row     int    `json:"row"`
			Column  string `json:"column"`
			Message string `json:"message"`
		} `json:"problems"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &refusal); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(refusal.Problems) != 1 || refusal.Problems[0].Row != 2 || refusal.Problems[0].Column != "account_prefix" {
		t.Fatalf("problems %+v", refusal.Problems)
	}
}

// A prefix covering another is saved and said: one rule is written that way
// on purpose, and another double counts every posting under both.
func TestACoveredPrefixIsSavedWithAWarning(t *testing.T) {
	a, signer := newTestAPI(t)
	withRules(t, a, typedRuleDeclaration)

	rec := httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodPut, "/api/console/rules/cfg_account_map",
		`{"rows":[{"account_prefix":"511","role":"revenue"},{"account_prefix":"5113","role":"revenue"}]}`, "*"))
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var saved struct {
		Warnings []struct {
			Row     int    `json:"row"`
			Message string `json:"message"`
		} `json:"warnings"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &saved); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(saved.Warnings) != 1 || !strings.Contains(saved.Warnings[0].Message, "covered by 511") {
		t.Fatalf("warnings %+v", saved.Warnings)
	}
}
