package rls

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTenantEnv(t *testing.T, body string) string {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "tenants", "acme")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return root
}

const goodEnv = `
# deployment settings
XDOS_TENANT=acme
XDOS_DATABASE_URL=postgres://xdos:secret@postgres:5432/xdos
CUBEJS_DEV_MODE=false
CUBEJS_API_SECRET="0123456789abcdef0123456789abcdef"
XDOS_SESSION_KEY=ffffffffffffffffffffffffffffffff
CUBEJS_DB_USER=cube_user
CUBEJS_CUBESTORE_HOST=cube-store
CUBEJS_CUBESTORE_PORT=3030
POSTGRES_USER=xdos
POSTGRES_PASSWORD=secret
POSTGRES_DB=xdos
`

func findCheck(t *testing.T, r *Report, needle string) Check {
	t.Helper()
	for _, c := range r.Checks {
		if strings.Contains(c.Name, needle) {
			return c
		}
	}
	t.Fatalf("no check mentioning %q in %+v", needle, r.Checks)
	return Check{}
}

func TestVerifyAcceptsSoundSettings(t *testing.T) {
	report, err := Verify(writeTenantEnv(t, goodEnv), "acme")
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if !report.OK() {
		t.Errorf("sound settings reported a failure: %+v", report.Checks)
	}
}

func TestVerifyRejects(t *testing.T) {
	for _, tc := range []struct {
		name  string
		env   string
		check string
	}{
		{"tenant unset", strings.Replace(goodEnv, "XDOS_TENANT=acme\n", "", 1), "XDOS_TENANT"},
		{"tenant names another deployment", strings.Replace(goodEnv, "XDOS_TENANT=acme", "XDOS_TENANT=other", 1), "XDOS_TENANT"},
		{"development mode on", strings.Replace(goodEnv, "CUBEJS_DEV_MODE=false", "CUBEJS_DEV_MODE=true", 1), "CUBEJS_DEV_MODE"},
		{"development mode unset", strings.Replace(goodEnv, "CUBEJS_DEV_MODE=false\n", "", 1), "CUBEJS_DEV_MODE"},
		{"api secret missing", strings.Replace(goodEnv, `CUBEJS_API_SECRET="0123456789abcdef0123456789abcdef"`, "", 1), "CUBEJS_API_SECRET"},
		{"api secret short", strings.Replace(goodEnv, `"0123456789abcdef0123456789abcdef"`, "short", 1), "CUBEJS_API_SECRET"},
		{"one key for both credentials", strings.Replace(goodEnv, "XDOS_SESSION_KEY=ffffffffffffffffffffffffffffffff", "XDOS_SESSION_KEY=0123456789abcdef0123456789abcdef", 1), "XDOS_SESSION_KEY"},
		{"semantic layer connects as an admin role", strings.Replace(goodEnv, "CUBEJS_DB_USER=cube_user", "CUBEJS_DB_USER=postgres", 1), "CUBEJS_DB_USER"},
		{"semantic layer connects as the table owner", strings.Replace(goodEnv, "CUBEJS_DB_USER=cube_user", "CUBEJS_DB_USER=xdos", 1), "CUBEJS_DB_USER"},
		{"database url missing", strings.Replace(goodEnv, "XDOS_DATABASE_URL=postgres://xdos:secret@postgres:5432/xdos\n", "", 1), "XDOS_DATABASE_URL"},
		{"database url names no role", strings.Replace(goodEnv, "postgres://xdos:secret@postgres:5432/xdos", "postgres://postgres:5432/xdos", 1), "XDOS_DATABASE_URL"},
		{"no cache store", strings.Replace(goodEnv, "CUBEJS_CUBESTORE_HOST=cube-store\n", "", 1), "CUBEJS_CUBESTORE_HOST"},
		{"cache store host carries a port", strings.Replace(goodEnv, "CUBEJS_CUBESTORE_HOST=cube-store", "CUBEJS_CUBESTORE_HOST=cube-store:3030", 1), "CUBEJS_CUBESTORE_HOST"},
		{"cache store host carries a scheme", strings.Replace(goodEnv, "CUBEJS_CUBESTORE_HOST=cube-store", "CUBEJS_CUBESTORE_HOST=http://cube-store", 1), "CUBEJS_CUBESTORE_HOST"},
		{"cache store port unset", strings.Replace(goodEnv, "CUBEJS_CUBESTORE_PORT=3030\n", "", 1), "CUBEJS_CUBESTORE_PORT"},
		{"cache store port is a name", strings.Replace(goodEnv, "CUBEJS_CUBESTORE_PORT=3030", "CUBEJS_CUBESTORE_PORT=cube-store", 1), "CUBEJS_CUBESTORE_PORT"},
		{"cache store port out of range", strings.Replace(goodEnv, "CUBEJS_CUBESTORE_PORT=3030", "CUBEJS_CUBESTORE_PORT=70000", 1), "CUBEJS_CUBESTORE_PORT"},
		{"database container names another user", strings.Replace(goodEnv, "POSTGRES_USER=xdos", "POSTGRES_USER=postgres", 1), "POSTGRES_USER"},
		{"database container names another database", strings.Replace(goodEnv, "POSTGRES_DB=xdos", "POSTGRES_DB=analytics", 1), "POSTGRES_DB"},
		{"database container holds another password", strings.Replace(goodEnv, "POSTGRES_PASSWORD=secret", "POSTGRES_PASSWORD=other", 1), "POSTGRES_PASSWORD"},
		{"database container settings missing", strings.Replace(goodEnv, "POSTGRES_DB=xdos\n", "", 1), "POSTGRES_DB"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, err := Verify(writeTenantEnv(t, tc.env), "acme")
			if err != nil {
				t.Fatalf("Verify: %v", err)
			}
			if report.OK() {
				t.Fatalf("accepted: %+v", report.Checks)
			}
			if got := findCheck(t, report, tc.check); got.Status != Fail {
				t.Errorf("check %q is %s, want FAIL", got.Name, got.Status)
			}
		})
	}
}

// writeCubeModel lays out a repository root holding a cube model and the file
// that says which cubes are scoped.
func writeCubeModel(t *testing.T, model, scopeTable string) string {
	t.Helper()
	root := writeTenantEnv(t, goodEnv)
	if model != "" {
		dir := filepath.Join(root, "cube", "model", "cubes")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "sales.yml"), []byte(model), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if scopeTable != "" {
		if err := os.MkdirAll(filepath.Join(root, "cube"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "cube", "scope.js"), []byte(scopeTable), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

const factCube = `
cubes:
  - name: Sales
    sql_table: core.fact_sales_line
  - name: Customers
    sql_table: core.dim_customer
`

const scopedSales = `
const SCOPED_CUBES = {
  Sales: 'Sales.branch_id',
};
module.exports = { SCOPED_CUBES };
`

const scopedNothing = `
const SCOPED_CUBES = {
};
module.exports = { SCOPED_CUBES };
`

func TestSemanticLayerScope(t *testing.T) {
	for _, tc := range []struct {
		name   string
		model  string
		scope  string
		status Status
	}{
		{"a fact cube that is scoped", factCube, scopedSales, Pass},
		{"a fact cube nobody scoped", factCube, scopedNothing, Fail},
		{"no cube model yet", "", scopedSales, Skip},
		{"a model with no scope table to check against", factCube, "// nothing here\n", Fail},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, err := Verify(writeCubeModel(t, tc.model, tc.scope), "acme")
			if err != nil {
				t.Fatalf("Verify: %v", err)
			}
			// The first check in the group is the scope one; later checks
			// cover pre-aggregations and are asserted separately.
			var got Check
			for _, c := range report.Checks {
				if c.Group == "cube" {
					got = c
					break
				}
			}
			if got.Status != tc.status {
				t.Errorf("cube check is %s (%s: %s), want %s", got.Status, got.Name, got.Detail, tc.status)
			}
		})
	}
}

// A dimension cube is not a fact cube, and scoping one would be a filter on a
// table that carries no scope column.
func TestOnlyFactCubesNeedScoping(t *testing.T) {
	const dimsOnly = "cubes:\n  - name: Customers\n    sql_table: core.dim_customer\n"
	report, err := Verify(writeCubeModel(t, dimsOnly, scopedNothing), "acme")
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	for _, c := range report.Checks {
		if c.Group == "cube" && c.Status == Fail {
			t.Errorf("a model with no fact cubes failed the scope check: %s", c.Detail)
		}
	}
}

// A rollup without the scope dimension is missed by exactly the users who are
// scoped, so the same widget is fast or slow depending on who logged in.
func TestPreAggregationMustCarryTheScopeDimension(t *testing.T) {
	const withScope = `
cubes:
  - name: Sales
    sql_table: core.fact_sales_line
    pre_aggregations:
      - name: monthly
        dimensions: [branch_id, currency]
`
	const withoutScope = `
cubes:
  - name: Sales
    sql_table: core.fact_sales_line
    pre_aggregations:
      - name: monthly
        dimensions: [currency]
`
	for _, tc := range []struct {
		name   string
		model  string
		status Status
	}{
		{"rollup keeps the scope dimension", withScope, Pass},
		{"rollup drops it", withoutScope, Fail},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, err := Verify(writeCubeModel(t, tc.model, scopedSales), "acme")
			if err != nil {
				t.Fatalf("Verify: %v", err)
			}
			var got Check
			for _, c := range report.Checks {
				if c.Group == "cube" && strings.Contains(c.Name, "pre-aggregation") {
					got = c
				}
			}
			if got.Status != tc.status {
				t.Errorf("pre-aggregation check is %s (%s: %s), want %s", got.Status, got.Name, got.Detail, tc.status)
			}
		})
	}
}

// A snapshot cube that the query layer does not know as one is summed across
// month ends like any other fact, and the total is a multiple of the money.
func TestSnapshotCubeMustBePinned(t *testing.T) {
	const balances = `
cubes:
  - name: Sales
    sql_table: core.fact_sales_line
  - name: CashBalances
    sql_table: core.fact_cash_balance
  - name: ReceivablesAging
    sql_table: core.fact_ar_aging_snapshot
`
	const bothPinned = `
const SCOPED_CUBES = {
  Sales: 'Sales.branch_id',
  CashBalances: 'CashBalances.branch_id',
  ReceivablesAging: 'ReceivablesAging.branch_id',
};
const SNAPSHOT_CUBES = {
  CashBalances: 'CashBalances.snapshot_date',
  ReceivablesAging: 'ReceivablesAging.snapshot_date',
};
module.exports = { SCOPED_CUBES, SNAPSHOT_CUBES };
`
	const onePinned = `
const SCOPED_CUBES = {
  Sales: 'Sales.branch_id',
  CashBalances: 'CashBalances.branch_id',
  ReceivablesAging: 'ReceivablesAging.branch_id',
};
const SNAPSHOT_CUBES = {
  CashBalances: 'CashBalances.snapshot_date',
};
module.exports = { SCOPED_CUBES, SNAPSHOT_CUBES };
`
	const noTable = `
const SCOPED_CUBES = {
  Sales: 'Sales.branch_id',
  CashBalances: 'CashBalances.branch_id',
  ReceivablesAging: 'ReceivablesAging.branch_id',
};
module.exports = { SCOPED_CUBES };
`
	for _, tc := range []struct {
		name   string
		model  string
		scope  string
		status Status
		detail string
	}{
		{"every snapshot cube pinned", balances, bothPinned, Pass, ""},
		{"one snapshot cube left out", balances, onePinned, Fail, "ReceivablesAging"},
		{"no snapshot table at all", balances, noTable, Fail, "SNAPSHOT_CUBES"},
		{"no snapshot cube declared", factCube, scopedSales, Skip, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, err := Verify(writeCubeModel(t, tc.model, tc.scope), "acme")
			if err != nil {
				t.Fatalf("Verify: %v", err)
			}
			var got Check
			for _, c := range report.Checks {
				if c.Group == "cube" && strings.Contains(c.Name, "snapshot") {
					got = c
				}
			}
			if got.Status != tc.status {
				t.Errorf("snapshot check is %s (%s: %s), want %s", got.Status, got.Name, got.Detail, tc.status)
			}
			if !strings.Contains(got.Detail, tc.detail) {
				t.Errorf("snapshot check detail %q does not name %q", got.Detail, tc.detail)
			}
		})
	}
}

func TestOwnerRole(t *testing.T) {
	for _, tc := range []struct {
		dsn  string
		want string
		ok   bool
	}{
		{"postgres://xdos:secret@postgres:5432/xdos", "xdos", true},
		{"postgresql://xdos@postgres/xdos?sslmode=disable", "xdos", true},
		{"host=postgres user=xdos dbname=xdos", "xdos", true},
		{"postgres://postgres:5432/xdos", "", false},
		{"host=postgres dbname=xdos", "", false},
		{"", "", false},
	} {
		t.Run(tc.dsn, func(t *testing.T) {
			got, err := ownerRole(tc.dsn)
			if (err == nil) != tc.ok {
				t.Fatalf("ownerRole(%q) error = %v, want ok=%v", tc.dsn, err, tc.ok)
			}
			if got != tc.want {
				t.Errorf("ownerRole(%q) = %q, want %q", tc.dsn, got, tc.want)
			}
		})
	}
}

func TestVerifyUnknownTenant(t *testing.T) {
	if _, err := Verify(t.TempDir(), "nope"); err == nil {
		t.Fatal("verified a deployment that has no settings")
	}
}

func TestReportCountsUnverifiedSeparately(t *testing.T) {
	report, err := Verify(writeTenantEnv(t, goodEnv), "acme")
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	var b strings.Builder
	report.Write(&b)
	if !strings.Contains(b.String(), "not verified") {
		t.Errorf("report does not distinguish unverified from passed:\n%s", b.String())
	}
}

func TestVerifyNarrowsToNamedGroups(t *testing.T) {
	root := writeTenantEnv(t, goodEnv)

	report, err := Verify(root, "acme", GroupCube)
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	for _, c := range report.Checks {
		if c.Group != GroupCube {
			t.Errorf("a %s-only run produced a %s check: %+v", GroupCube, c.Group, c)
		}
	}
	if len(report.Checks) == 0 {
		t.Error("a cube-only run produced no checks at all")
	}

	report, err = Verify(root, "acme", GroupEnv, GroupDB)
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	seen := map[string]bool{}
	for _, c := range report.Checks {
		seen[c.Group] = true
	}
	if !seen[GroupEnv] || !seen[GroupDB] || seen[GroupCube] {
		t.Errorf("groups seen = %v, want env and db and not cube", seen)
	}
}

func TestVerifyRefusesAnUnknownGroup(t *testing.T) {
	if _, err := Verify(writeTenantEnv(t, goodEnv), "acme", "cubes"); err == nil {
		t.Fatal("accepted a group that does not exist; a typo would have verified nothing and passed")
	}
}

func TestVerifyNarrowedRunStillNeedsTheDeployment(t *testing.T) {
	if _, err := Verify(t.TempDir(), "nope", GroupCube); err == nil {
		t.Fatal("a cube-only run verified a deployment that has no settings")
	}
}
