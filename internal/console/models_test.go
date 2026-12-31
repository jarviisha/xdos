package console

import (
	"context"
	"strings"
	"testing"
)

func testModels(t *testing.T) *Models {
	t.Helper()
	store := testStore(t)
	if _, err := store.Pool.Exec(context.Background(), `truncate raw.source_model`); err != nil {
		t.Fatalf("reset: %v", err)
	}
	return &Models{Pool: store.Pool}
}

// A saved model is a version, the newest wins, and a withdrawn one is a
// version too: the name is taken back out without losing what came before.
func TestASavedModelIsVersionedAndCanBeWithdrawn(t *testing.T) {
	models := testModels(t)
	ctx := context.Background()

	first, err := models.Save(ctx, ModelStaging, "stg_invoice_line", "select 1", "alice", "first")
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	second, err := models.Save(ctx, ModelStaging, "stg_invoice_line", "select 2", "bob", "second")
	if err != nil {
		t.Fatalf("save again: %v", err)
	}
	if second.Version <= first.Version {
		t.Fatalf("versions %d then %d", first.Version, second.Version)
	}
	current, err := models.Current(ctx)
	if err != nil {
		t.Fatalf("current: %v", err)
	}
	if got := current["staging/stg_invoice_line"]; got.Body != "select 2" || got.SavedBy != "bob" || got.Withdrawn {
		t.Fatalf("current %+v", got)
	}

	withdrawn, err := models.Withdraw(ctx, ModelStaging, "stg_invoice_line", "alice", "no longer provided")
	if err != nil {
		t.Fatalf("withdraw: %v", err)
	}
	current, err = models.Current(ctx)
	if err != nil {
		t.Fatalf("current: %v", err)
	}
	if got := current["staging/stg_invoice_line"]; !got.Withdrawn || got.Version != withdrawn.Version {
		t.Fatalf("after withdrawing %+v", got)
	}
	history, err := models.History(ctx, ModelStaging, "stg_invoice_line", 10)
	if err != nil || len(history) != 3 {
		t.Fatalf("history %v %+v", err, history)
	}
	old, err := models.Get(ctx, first.Version)
	if err != nil || old == nil || old.Body != "select 1" {
		t.Fatalf("the first version is gone: %v %+v", err, old)
	}
}

// The names refused are the ones dbt would read as something else, or not
// at all; an empty body is not a way to remove a model.
func TestAModelNameIsWhatDbtReads(t *testing.T) {
	models := testModels(t)
	ctx := context.Background()
	for _, tc := range []struct{ kind, name, body string }{
		{ModelStaging, "invoice_line", "select 1"},
		{ModelStaging, "stg_Invoice", "select 1"},
		{ModelStaging, "stg_invoice line", "select 1"},
		{"view", "stg_invoice", "select 1"},
		{ModelMacro, "../etc", "select 1"},
		{ModelMacro, "ledger_rows", ""},
		{ModelMacro, "ledger_rows", strings.Repeat("x", MaxModelBytes+1)},
	} {
		if _, err := models.Save(ctx, tc.kind, tc.name, tc.body, "alice", ""); err == nil {
			t.Errorf("saved %s %q with %d bytes", tc.kind, tc.name, len(tc.body))
		}
	}
	if _, err := models.Save(ctx, ModelMacro, "ledger_rows", "{% macro ledger_rows() %}{% endmacro %}", "alice", ""); err != nil {
		t.Fatalf("a macro with a plain name was refused: %v", err)
	}
}

func TestReadsNamesEveryEntityAStagingModelAsksFor(t *testing.T) {
	// The ledger: eleven collected entities, one table, and the pattern in
	// the macro is the only statement anywhere that this is so.
	body := `
with rows as ({{ latest_records('ledger.%') }}),
other as ({{ latest_records( 'receipt' ) }}),
again as ({{ latest_records('ledger.%') }})
select 1
`
	got := Reads(body)
	want := []string{"ledger.%", "receipt"}
	if len(got) != len(want) {
		t.Fatalf("read %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("read %v, want %v", got, want)
		}
	}
	if len(Reads("select 1 from raw.records")) != 0 {
		t.Fatal("sql that names no entity should read as naming none, not as unknown")
	}

	// A model that writes the query itself rather than calling the macro says
	// the same thing in its own predicate, and is read the same way.
	own := `
with scan as (select max(started_at) from raw.sync_log where entity = 'invoice' and status = 'ok'),
latest as (select id from raw.records r where r.source = '{{ var("source") }}' and r.entity = 'invoice')
select 1
`
	if got := Reads(own); len(got) != 1 || got[0] != "invoice" {
		t.Fatalf("a model that writes its own predicate reads %v, want [invoice]", got)
	}
	// The macro's own text names a variable, not an entity.
	if got := Reads("where entity like '{{ entity_pattern }}'"); len(got) != 0 {
		t.Fatalf("a pattern that is a variable names no entity, read %v", got)
	}
}
