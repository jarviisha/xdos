package console

import (
	"os"
	"strings"
	"testing"

	"xdos/internal/source/decl"
)

func fixtureText(t *testing.T, path string) string {
	t.Helper()
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

// The part of a text from one marker on, for saying that a region an edit
// did not own is byte for byte what it was.
func from(text, marker string) string {
	_, after, found := strings.Cut(text, marker)
	if !found {
		return "<" + marker + " not found>"
	}
	return after
}

func between(text, start, end string) string {
	inner := from(text, start)
	before, _, _ := strings.Cut(inner, end)
	return before
}

func TestAConnectionEditTouchesOnlyItsOwnKeys(t *testing.T) {
	body := fixtureText(t, restFixture)
	out, err := ApplyEdit(body, Edit{Connection: &ConnectionEdit{
		Kind:      "rest",
		BaseURL:   "${ACME_URL}",
		Auth:      AuthEdit{Kind: "bearer", Token: "${ACME_TOKEN}"},
		RateLimit: "10/s",
		Timeout:   "30s",
	}})
	if err != nil {
		t.Fatal(err)
	}

	// The comment at the top and everything from derives on are not the
	// edit's to touch.
	if !strings.HasPrefix(out, between(body, "", "name: acme")) {
		t.Errorf("the head comment changed:\n%s", out)
	}
	if got, want := from(out, "derives:"), from(body, "derives:"); got != want {
		t.Errorf("the rest of the file changed:\n%s", got)
	}

	cfg, err := decl.Parse([]byte(out))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.BaseURL != "${ACME_URL}" || cfg.Auth.Kind != "bearer" || cfg.Auth.Token != "${ACME_TOKEN}" || cfg.Auth.Header != "" || cfg.Auth.Value != "" {
		t.Errorf("connection read back as %+v %+v", cfg.BaseURL, cfg.Auth)
	}
	if cfg.RateLimit != "10/s" || cfg.Timeout.Duration().Seconds() != 30 {
		t.Errorf("rate %q timeout %v", cfg.RateLimit, cfg.Timeout.Duration())
	}
	if err := cfg.Validate(); err != nil {
		t.Errorf("the edited configuration does not hold together: %v", err)
	}

	// A form that reads "60s" back as "1m" and sends it unchanged leaves
	// the line as it was written.
	same, err := ApplyEdit(body, Edit{Connection: &ConnectionEdit{
		Kind: "rest", BaseURL: "${ACME_BASE_URL}",
		Auth:      AuthEdit{Kind: "header", Header: "X-API-KEY", Value: "${ACME_API_KEY}"},
		RateLimit: "5/s", Timeout: "1m",
	}})
	if err != nil {
		t.Fatal(err)
	}
	if same != body {
		t.Errorf("an edit that changes nothing rewrote the text:\n%s", same)
	}
}

func TestAnEntityEditKeepsItsFieldsAndItsNeighbours(t *testing.T) {
	body := fixtureText(t, restFixture)
	one := 1
	out, err := ApplyEdit(body, Edit{Entity: &EntityEdit{Name: "customer", Entity: &DeclaredEntity{
		Path:        "/api/v2/customers",
		RecordsPath: "items",
		IDField:     []string{"code"},
		Pagination:  &PageWalk{Kind: "page", PageParam: "page", SizeParam: "size", Size: 100, FirstPage: &one},
		Walk:        "full",
	}}})
	if err != nil {
		t.Fatal(err)
	}

	// The neighbours, the comment above the entity and the fields block the
	// edit did not carry are as they were.
	if got, want := between(out, "  invoice.ln:", "  # A catalogue"), between(body, "  invoice.ln:", "  # A catalogue"); got != want {
		t.Errorf("invoice.ln changed:\n%s", got)
	}
	if got, want := from(out, "  # A journal walked"), from(body, "  # A journal walked"); got != want {
		t.Errorf("ledger changed:\n%s", got)
	}
	if !strings.Contains(out, "  # A catalogue: no time filter") {
		t.Errorf("the comment above the entity is gone")
	}
	if !strings.Contains(out, "        apply: [trim, nullif_empty]") {
		t.Errorf("the fields block was rewritten:\n%s", out)
	}

	cfg, err := decl.Parse([]byte(out))
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	c := cfg.Entities["customer"]
	if c.Path != "/api/v2/customers" || c.RecordsPath != "items" || !c.Full || c.Pagination.Kind != "page" || c.Pagination.Size != 100 || *c.Pagination.FirstPage != 1 {
		t.Errorf("customer read back as %+v", c)
	}
	if len(c.Fields) != 4 {
		t.Errorf("customer kept %d fields, want 4", len(c.Fields))
	}
	if err := cfg.Validate(); err != nil {
		t.Errorf("does not hold together: %v", err)
	}
}

func TestANewEntityIsAppendedAndARemovedOneIsGone(t *testing.T) {
	body := fixtureText(t, restFixture)
	out, err := ApplyEdit(body, Edit{Entity: &EntityEdit{Name: "item", Entity: &DeclaredEntity{
		Path: "/api/items", RecordsPath: "data", IDField: []string{"sku", "warehouse"},
		Pagination: &PageWalk{Kind: "none"}, Walk: "full",
		Query: []Setting{{Name: "active", Value: "1"}},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := between(out, "entities:", "\n  item:"), from(body, "entities:"); got != want {
		t.Errorf("the entities before the new one changed:\n%s", got)
	}
	// A value that reads as a number is written so that it stays a string.
	if !strings.Contains(out, `active: "1"`) {
		t.Errorf("the query value lost its quotes:\n%s", from(out, "  item:"))
	}
	if !strings.Contains(out, "id_field: [sku, warehouse]") {
		t.Errorf("a composite key is not written as a list:\n%s", from(out, "  item:"))
	}
	cfg, err := decl.Parse([]byte(out))
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if item, ok := cfg.Entities["item"]; !ok || item.Path != "/api/items" || !item.Full || item.Query["active"] != "1" {
		t.Errorf("item read back as %+v", cfg.Entities["item"])
	}
	if err := cfg.Validate(); err != nil {
		t.Errorf("does not hold together: %v", err)
	}

	out, err = ApplyEdit(out, Edit{Entity: &EntityEdit{Name: "invoice.ln", Remove: true}})
	if err != nil {
		t.Fatal(err)
	}
	cfg, err = decl.Parse([]byte(out))
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if _, still := cfg.Entities["invoice.ln"]; still {
		t.Errorf("invoice.ln is still there")
	}
	if len(cfg.Entities) != 4 {
		t.Errorf("%d entities, want 4", len(cfg.Entities))
	}
	if _, err := ApplyEdit(out, Edit{Entity: &EntityEdit{Name: "nothing", Remove: true}}); err == nil {
		t.Errorf("removing an entity that is not there was not refused")
	}
}

func TestAFieldsEditReplacesTheMappingAlone(t *testing.T) {
	body := fixtureText(t, restFixture)
	out, err := ApplyEdit(body, Edit{Fields: &FieldsEdit{Entity: "ledger", Fields: []FieldRef{
		{Column: "journal_id", From: "$id", Type: "text"},
		{Column: "entry_date", From: "date", Type: "date", Apply: []string{"date:DD/MM/YYYY"}},
		{Column: "posted", Type: "boolean", Default: "true"},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := from(out, "    pagination:\n      kind: cursor"), from(body, "    pagination:\n      kind: cursor"); got != want {
		t.Errorf("what follows the fields changed:\n%s", got)
	}
	if got, want := between(out, "", "  ledger:"), between(body, "", "  ledger:"); got != want {
		t.Errorf("what precedes the entity changed")
	}
	if !strings.Contains(out, `default: "true"`) {
		t.Errorf("a boolean-looking default is not kept as text:\n%s", between(out, "    fields:", "    pagination:"))
	}
	cfg, err := decl.Parse([]byte(out))
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	fields := cfg.Entities["ledger"].Fields
	if len(fields) != 3 || fields[1].Apply[0] != "date:DD/MM/YYYY" || fields[2].Default != "true" {
		t.Errorf("fields read back as %+v", fields)
	}
	if err := cfg.Validate(); err != nil {
		t.Errorf("does not hold together: %v", err)
	}

	// An empty mapping removes the block rather than declaring nothing.
	out, err = ApplyEdit(out, Edit{Fields: &FieldsEdit{Entity: "ledger"}})
	if err != nil {
		t.Fatal(err)
	}
	cfg, _ = decl.Parse([]byte(out))
	if len(cfg.Entities["ledger"].Fields) != 0 {
		t.Errorf("the fields block is still there")
	}
}

const anchored = `name: acme
kind: rest
base_url: ${ACME_BASE_URL}
auth:
  kind: header
  header: X-API-KEY
  value: ${ACME_API_KEY}
entities:
  # The journal, one entity per book, all read the same way.
  ledger.hd: &ledger
    path: /api/journal
    records_path: rows
    id_field: [voucher, line]
    query:
      book: HD
    pagination:
      kind: none
    window:
      start_param: from
      end_param: to
      format: date
      chunk: 1month
  ledger.nm:
    <<: *ledger
    query:
      book: NM
`

func TestAnAnchorSurvivesAndAnAliasIsWrittenOut(t *testing.T) {
	info := DescribeBody([]byte(anchored), "acme", func(string) string { return "" })
	byName := map[string]DeclaredEntity{}
	for _, e := range info.Entities {
		byName[e.Name] = e
	}
	if byName["ledger.hd"].Anchor != "ledger" || byName["ledger.nm"].Inherits != "ledger" {
		t.Fatalf("lineage read as hd=%+v nm=%+v", byName["ledger.hd"], byName["ledger.nm"])
	}

	// Editing the anchor keeps it, so the alias still reads from it.
	hd := byName["ledger.hd"]
	hd.Path = "/api/v2/journal"
	out, err := ApplyEdit(anchored, Edit{Entity: &EntityEdit{Name: "ledger.hd", Entity: &hd}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "  ledger.hd: &ledger\n") {
		t.Errorf("the anchor is gone:\n%s", out)
	}
	cfg, err := decl.Parse([]byte(out))
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if cfg.Entities["ledger.nm"].Path != "/api/v2/journal" || cfg.Entities["ledger.nm"].Query["book"] != "NM" {
		t.Errorf("the alias no longer reads from the anchor: %+v", cfg.Entities["ledger.nm"])
	}

	// Editing the alias writes what the form holds out in full; the alias
	// line stays and what is written beside it overrides it.
	nm := byName["ledger.nm"]
	nm.Query = []Setting{{Name: "book", Value: "NM2"}}
	out, err = ApplyEdit(anchored, Edit{Entity: &EntityEdit{Name: "ledger.nm", Entity: &nm}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(from(out, "  ledger.nm:"), "<<: *ledger") {
		t.Errorf("the alias line was removed:\n%s", out)
	}
	if !strings.Contains(from(out, "  ledger.nm:"), "path: /api/journal") {
		t.Errorf("what was inherited was not written out:\n%s", out)
	}
	cfg, err = decl.Parse([]byte(out))
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if e := cfg.Entities["ledger.nm"]; e.Path != "/api/journal" || e.Query["book"] != "NM2" || e.Window == nil || e.Window.StartParam != "from" {
		t.Errorf("the written-out entity lost what it inherited: %+v", e)
	}
	if err := cfg.Validate(); err != nil {
		t.Errorf("does not hold together: %v", err)
	}
}

func TestASQLEntityIsReplacedWithinItsOwnLines(t *testing.T) {
	body := fixtureText(t, sqlFixture)
	info := DescribeBody([]byte(body), "warehouse", func(string) string { return "" })
	var account, invoice DeclaredEntity
	for _, e := range info.Entities {
		switch e.Name {
		case "account":
			account = e
		case "invoice":
			invoice = e
		}
	}
	if account.SQL == "" || invoice.SQL == "" {
		t.Fatalf("the fixture has no sql: %+v", info.Entities)
	}

	account.SQL = "select top (@size) code, name\nfrom accounts\nwhere code > @cursor_1\norder by code"
	account.CursorStart = []string{""}
	out, err := ApplyEdit(body, Edit{Entity: &EntityEdit{Name: "account", Entity: &account}})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := from(out, "  invoice:"), from(body, "  invoice:"); got != want {
		t.Errorf("the invoice entity changed:\n%s", got)
	}
	cfg, err := decl.Parse([]byte(out))
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !strings.Contains(cfg.Entities["account"].SQL, "from accounts") {
		t.Errorf("sql read back as %q", cfg.Entities["account"].SQL)
	}
	if !strings.Contains(cfg.Entities["invoice"].SQL, "@size") {
		t.Errorf("the other entity's sql is damaged: %q", cfg.Entities["invoice"].SQL)
	}
	if err := cfg.Validate(); err != nil {
		t.Errorf("does not hold together: %v\n%s", err, out)
	}
}

const flowFields = `name: acme
kind: rest
base_url: ${ACME_BASE_URL}
auth:
  kind: header
  header: X-API-KEY
  value: ${ACME_API_KEY}
entities:
  account:
    path: /api/accounts
    records_path: data
    id_field: code
    pagination:
      kind: none
    full: true
    fields:
      account_code:      { from: $id,        type: text }
      account_name:      { from: name,       type: text, apply: [trim, nullif_empty] }
      parent_code:       { from: parent,     type: text }
      is_active:         { type: boolean, default: "true" }
`

// A mapping written one column to a line, with one column changed and one
// added, shows one line changed and one added — in the same style.
func TestAFieldsEditChangesOnlyTheColumnsThatChanged(t *testing.T) {
	out, err := ApplyEdit(flowFields, Edit{Fields: &FieldsEdit{Entity: "account", Fields: []FieldRef{
		{Column: "account_code", From: "$id", Type: "text"},
		{Column: "account_name", From: "name", Type: "text", Apply: []string{"trim", "nullif_empty"}},
		{Column: "parent_code", From: "parent_code", Type: "text"},
		{Column: "is_active", Type: "boolean", Default: "true"},
		{Column: "account_type", From: "kind", Type: "text", Apply: []string{"upper"}},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "      account_code:      { from: $id,        type: text }\n") {
		t.Errorf("an unchanged column was rewritten:\n%s", out)
	}
	if !strings.Contains(out, "      parent_code: {from: parent_code, type: text}\n") {
		t.Errorf("the changed column is not written in the block's style:\n%s", out)
	}
	if !strings.Contains(out, "      account_type: {from: kind, type: text, apply: upper}\n") {
		t.Errorf("the added column is not after the last one, in its style:\n%s", out)
	}
	cfg, err := decl.Parse([]byte(out))
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if fields := cfg.Entities["account"].Fields; len(fields) != 5 || fields[2].From != "parent_code" || fields[4].Apply[0] != "upper" {
		t.Errorf("fields read back as %+v", fields)
	}
	if err := cfg.Validate(); err != nil {
		t.Errorf("does not hold together: %v", err)
	}

	// The same mapping sent unchanged changes nothing at all.
	same, err := ApplyEdit(flowFields, Edit{Fields: &FieldsEdit{Entity: "account", Fields: []FieldRef{
		{Column: "account_code", From: "$id", Type: "text"},
		{Column: "account_name", From: "name", Type: "text", Apply: []string{"trim", "nullif_empty"}},
		{Column: "parent_code", From: "parent", Type: "text"},
		{Column: "is_active", Type: "boolean", Default: "true"},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	if same != flowFields {
		t.Errorf("an unchanged mapping rewrote the text:\n%s", same)
	}

	// And a walk changed from window to full takes the window block out.
	body := fixtureText(t, restFixture)
	info := DescribeBody([]byte(body), "acme", func(string) string { return "" })
	var ln DeclaredEntity
	for _, e := range info.Entities {
		if e.Name == "invoice.ln" {
			ln = e
		}
	}
	ln.Walk = "full"
	ln.Window = nil
	out, err = ApplyEdit(body, Edit{Entity: &EntityEdit{Name: "invoice.ln", Entity: &ln}})
	if err != nil {
		t.Fatal(err)
	}
	cfg, err = decl.Parse([]byte(out))
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if e := cfg.Entities["invoice.ln"]; !e.Full || e.Window != nil {
		t.Errorf("the walk did not change: %+v", e)
	}
	if got, want := between(out, "  invoice.hd:", "  invoice.ln:"), between(body, "  invoice.hd:", "  invoice.ln:"); got != want {
		t.Errorf("the entity before changed")
	}
	if err := cfg.Validate(); err != nil {
		t.Errorf("does not hold together: %v", err)
	}
}

// A rename rewrites the key on its line and moves nothing under it; with
// an edit alongside, both happen.
func TestAnEntityIsRenamedOnItsOwnLine(t *testing.T) {
	body := fixtureText(t, restFixture)
	out, err := ApplyEdit(body, Edit{Entity: &EntityEdit{Name: "ledger", Rename: "ledger.gl"}})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := from(out, "  ledger.gl:\n"), from(body, "  ledger:\n"); got != want {
		t.Errorf("what is under the entity changed:\n%s", got)
	}
	if got, want := between(out, "", "  ledger.gl:"), between(body, "", "  ledger:"); got != want {
		t.Errorf("what precedes the entity changed")
	}
	cfg, err := decl.Parse([]byte(out))
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if _, old := cfg.Entities["ledger"]; old {
		t.Errorf("the old name is still there")
	}
	if e, ok := cfg.Entities["ledger.gl"]; !ok || e.Staging != "gl_entry" || len(e.Fields) != 5 {
		t.Errorf("the renamed entity reads as %+v", e)
	}
	if err := cfg.Validate(); err != nil {
		t.Errorf("does not hold together: %v", err)
	}

	for _, refused := range []EntityEdit{
		{Name: "ledger", Rename: "customer"},  // taken
		{Name: "nothing", Rename: "ledger.x"}, // not there
	} {
		if _, err := ApplyEdit(body, Edit{Entity: &refused}); err == nil {
			t.Errorf("rename %+v was not refused", refused)
		}
	}

	// Renamed and edited at once: the key changes and so does the path.
	info := DescribeBody([]byte(body), "acme", func(string) string { return "" })
	var ledger DeclaredEntity
	for _, e := range info.Entities {
		if e.Name == "ledger" {
			ledger = e
		}
	}
	ledger.Path = "/api/v2/journal"
	out, err = ApplyEdit(body, Edit{Entity: &EntityEdit{Name: "ledger", Rename: "ledger.gl", Entity: &ledger}})
	if err != nil {
		t.Fatal(err)
	}
	cfg, err = decl.Parse([]byte(out))
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if e := cfg.Entities["ledger.gl"]; e.Path != "/api/v2/journal" || e.Staging != "gl_entry" {
		t.Errorf("the renamed entity reads as %+v", e)
	}
}

func TestAnEditOfNothingOrOfBrokenTextIsRefused(t *testing.T) {
	if _, err := ApplyEdit("name: x\n", Edit{}); err == nil {
		t.Errorf("an empty edit was accepted")
	}
	if _, err := ApplyEdit("name: [\n", Edit{Derives: &[]string{"receivables"}}); err == nil {
		t.Errorf("text that does not parse was edited")
	}
	out, err := ApplyEdit("name: x\nkind: rest\n", Edit{Derives: &[]string{"receivables", "payables"}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "derives: [receivables, payables]") {
		t.Errorf("derives written as:\n%s", out)
	}
}
