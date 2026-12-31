package decl

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A configuration written out in full, of the shape a deployment over HTTP
// has: every walk, a declared mapping, an entity collected in two parts, and
// one that produces a staging entity of another name. It is a fixture rather
// than a deployment's own file, because a deployment's file is that
// deployment's — it moves when they move it, and a test that reads one breaks
// on the day somebody reorganises a folder that has nothing to do with this
// package.
const restConfig = "testdata/acme/source.yml"

// The same for a system read straight from its tables.
const sqlFixture = "testdata/warehouse/source.yml"

func load(t *testing.T, path string) *Config {
	t.Helper()
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return cfg
}

func TestAConfigurationWrittenInFullIsAccepted(t *testing.T) {
	cfg := load(t, restConfig)
	if err := cfg.Validate(); err != nil {
		t.Fatalf("a configuration written in full does not validate: %v", err)
	}
	if cfg.Name != "acme" || cfg.Kind != "rest" {
		t.Errorf("name=%q kind=%q", cfg.Name, cfg.Kind)
	}
	if got := cfg.Timeout.Duration(); got != time.Minute {
		t.Errorf("timeout = %v, want 1m", got)
	}
	invoice := cfg.Entities["invoice.hd"]
	if invoice.Window == nil {
		t.Fatal("the document walk lost its window")
	}
	if got := invoice.Window.Chunk.Duration(); got != Month {
		t.Errorf("chunk = %v, want one month", got)
	}
	if got := invoice.Query["type"]; got != "INV" {
		t.Errorf("document type code = %q, want INV", got)
	}
	if invoice.IDField.String() != "doc_no+doc_series" {
		t.Errorf("the document is keyed on %s; one field does not identify it", invoice.IDField)
	}
	if cfg.Entities["customer"].Full != true {
		t.Error("a catalogue takes no time filter and should say so")
	}
	// An entity may produce a staging entity of another name — a system whose
	// journal rows are already one posting each produces gl_entry.
	if got := cfg.Entities["ledger"].StagingEntity("ledger"); got != "gl_entry" {
		t.Errorf("ledger produces %q", got)
	}
	if cfg.Entities["ledger"].Window == nil {
		t.Error("the ledger is walked by date window and should keep saying so")
	}
	if want := []string{"receivables", "payables"}; strings.Join(cfg.Derives, ",") != strings.Join(want, ",") {
		t.Errorf("derives = %v, want %v", cfg.Derives, want)
	}
}

// The other kind, read from its own tables: a statement per entity and a
// keyset the framework binds.
func TestASQLConfigurationIsAccepted(t *testing.T) {
	cfg := load(t, sqlFixture)
	if err := cfg.Validate(); err != nil {
		t.Fatalf("a sql configuration does not validate: %v", err)
	}
	if cfg.Kind != "sql" || cfg.Driver != "sqlserver" {
		t.Errorf("kind=%q driver=%q", cfg.Kind, cfg.Driver)
	}
	account := cfg.Entities["account"]
	if account.SQL == "" || account.CursorFields.String() != "code" || account.PageSize != 1000 {
		t.Errorf("account = %+v", account)
	}
}

func TestSecretsAreNamedNotStored(t *testing.T) {
	cfg := load(t, restConfig)

	refs := cfg.EnvRefs()
	want := []string{"ACME_BASE_URL", "ACME_API_KEY"}
	if len(refs) != len(want) {
		t.Fatalf("EnvRefs() = %v, want %v", refs, want)
	}
	for i := range want {
		if refs[i] != want[i] {
			t.Fatalf("EnvRefs() = %v, want %v", refs, want)
		}
	}

	env := map[string]string{"ACME_BASE_URL": "https://erp.example", "ACME_API_KEY": "secret"}
	if err := cfg.Resolve(func(k string) string { return env[k] }); err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if cfg.BaseURL != "https://erp.example" || cfg.Auth.Value != "secret" {
		t.Errorf("substitution did not reach base_url or the credential: %+v", cfg.Auth)
	}
}

func TestResolveRefusesAMissingVariable(t *testing.T) {
	cfg := load(t, restConfig)
	err := cfg.Resolve(func(k string) string {
		if k == "ACME_BASE_URL" {
			return "https://erp.example"
		}
		return ""
	})
	if err == nil {
		t.Fatal("resolved with no credential in the environment")
	}
	if !strings.Contains(err.Error(), "ACME_API_KEY") {
		t.Errorf("error does not name the missing variable: %v", err)
	}
	if strings.Contains(cfg.Auth.Value, "${") {
		t.Error("an unresolved reference survived into the credential and would be sent verbatim")
	}
}

func TestUnknownKeyIsATypo(t *testing.T) {
	_, err := Parse([]byte("name: a\nkind: rest\nbase_urls: https://x\n"))
	if err == nil {
		t.Fatal("accepted a misspelled key, which would be a setting silently never applied")
	}
}

func TestValidateReports(t *testing.T) {
	const head = "name: a\nkind: rest\nbase_url: https://erp.example\n"
	const pageBlock = `      kind: page
      page_param: pageIndex
      size_param: pageSize
      first_page: 1
      size: 100
`
	entity := func(body string) string {
		return head + "entities:\n  invoice:\n    path: /x\n    id_field: id\n    pagination:\n" + pageBlock + body
	}

	for _, tc := range []struct {
		name string
		body string
		want string
	}{
		{
			"neither window nor incremental nor full",
			entity(""),
			"declares none of",
		},
		{
			"both window and incremental",
			entity("    full: true\n    incremental:\n      param: since\n      format: rfc3339\n"),
			"declares more than one",
		},
		{
			"a date format nobody implemented",
			entity("    window:\n      start_param: from\n      end_param: to\n      format: yyyyMMdd\n      chunk: 1month\n"),
			"is not one of",
		},
		{
			// Staging keeps only what the last complete walk returned, so a
			// walk of the changes alone would empty it of everything unchanged.
			"incremental, which the transform layer cannot consume",
			entity("    incremental:\n      param: since\n      format: rfc3339\n"),
			"incremental, which is not supported",
		},
		{
			"window with no chunk",
			entity("    window:\n      start_param: from\n      end_param: to\n      format: date\n"),
			"positive chunk",
		},
		{
			"entity outside the vocabulary",
			head + "entities:\n  hoa_don:\n    path: /x\n    id_field: id\n    full: true\n    pagination:\n" + pageBlock,
			"unknown entity",
		},
		{
			"page pagination without a size parameter",
			head + "entities:\n  invoice:\n    path: /x\n    id_field: id\n    full: true\n    pagination:\n      kind: page\n      page_param: p\n      first_page: 1\n      size: 100\n",
			"needs size_param",
		},
		{
			"page pagination without a first page",
			head + "entities:\n  invoice:\n    path: /x\n    id_field: id\n    full: true\n    pagination:\n      kind: page\n      page_param: p\n      size_param: s\n      size: 100\n",
			"needs first_page",
		},
		{
			"no id field",
			head + "entities:\n  invoice:\n    path: /x\n    full: true\n    pagination:\n" + pageBlock,
			"id_field is empty",
		},
		{
			"a composite id field with a blank part",
			head + "entities:\n  invoice:\n    path: /x\n    id_field: [doc, '', slot]\n    full: true\n    pagination:\n" + pageBlock,
			"empty part",
		},
		{
			"credential fields with no kind",
			head + "auth:\n  value: leftover\n" + "entities:\n  invoice:\n    path: /x\n    id_field: id\n    full: true\n    pagination:\n" + pageBlock,
			"carries fields",
		},
		{
			"a credential field belonging to another kind",
			head + "auth:\n  kind: bearer\n  token: t\n  value: leftover\n" + "entities:\n  invoice:\n    path: /x\n    id_field: id\n    full: true\n    pagination:\n" + pageBlock,
			"does not use value",
		},
		{
			"oauth without a path to the token",
			head + "auth:\n  kind: oauth2_client_credentials\n  token_url: https://id.example/token\n  client_id: a\n  client_secret: b\n" + "entities:\n  invoice:\n    path: /x\n    id_field: id\n    full: true\n    pagination:\n" + pageBlock,
			"needs token_path",
		},
		{
			"the window named in the identity of an entity that has none",
			strings.Replace(entity("    full: true\n"), "id_field: id", "id_field: [id, \"@window\"]", 1),
			"has no window to name",
		},
		{
			"a reserved name that is not the window",
			strings.Replace(entity("    full: true\n"), "id_field: id", "id_field: [id, \"@page\"]", 1),
			"is @window",
		},
		{
			"a rate nobody can read",
			head + "rate_limit: fast\n" + "entities:\n  invoice:\n    path: /x\n    id_field: id\n    full: true\n    pagination:\n" + pageBlock,
			"rate_limit",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := Parse([]byte(tc.body))
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			err = cfg.Validate()
			if err == nil {
				t.Fatalf("accepted: %s", tc.body)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error does not mention %q:\n%v", tc.want, err)
			}
		})
	}
}

func TestValidateReportsEverythingAtOnce(t *testing.T) {
	cfg, err := Parse([]byte("kind: soap\nbase_url: nowhere\n"))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	err = cfg.Validate()
	if err == nil {
		t.Fatal("accepted an empty configuration")
	}
	for _, want := range []string{"name is empty", "kind", "base_url", "entities is empty"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("one pass does not report %q:\n%v", want, err)
		}
	}
}

func TestCheckRecorded(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "source.yml")
	body := "name: t\nkind: rest\nbase_url: https://erp.example\nentities:\n  invoice:\n    path: /i\n    records_path: data\n    id_field: id\n    full: true\n    pagination:\n      kind: none\n"
	if err := os.WriteFile(configPath, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(configPath)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	// No recorded response: unverified, not wrong.
	checked, err := cfg.CheckRecorded(configPath)
	if err != nil || len(checked) != 0 {
		t.Fatalf("checked=%v err=%v, want nothing checked and no error", checked, err)
	}

	if err := os.MkdirAll(filepath.Join(dir, "testdata"), 0o755); err != nil {
		t.Fatal(err)
	}
	recorded := filepath.Join(dir, "testdata", "invoice.json")
	write := func(content string) {
		if err := os.WriteFile(recorded, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	write(`{"data":[{"id":"a"},{"id":"b"}]}`)
	checked, err = cfg.CheckRecorded(configPath)
	if err != nil {
		t.Fatalf("CheckRecorded: %v", err)
	}
	if len(checked) != 1 || !strings.Contains(checked[0], "2 records") {
		t.Errorf("checked = %v, want one entity with 2 records", checked)
	}

	// The mistake Validate cannot catch: a path spelled correctly that names
	// nothing in the response the system actually sends.
	write(`{"rows":[{"id":"a"}]}`)
	if _, err := cfg.CheckRecorded(configPath); err == nil {
		t.Error("a records_path that names nothing was accepted")
	}

	write(`{"data":[{"name":"a"}]}`)
	if _, err := cfg.CheckRecorded(configPath); err == nil {
		t.Error("an id_field that names nothing was accepted")
	}

	write(`{"data":[]}`)
	if _, err := cfg.CheckRecorded(configPath); err == nil {
		t.Error("an empty recording was treated as a passing check")
	}
}

func TestParseDuration(t *testing.T) {
	for _, tc := range []struct {
		text string
		want time.Duration
		ok   bool
	}{
		{"30s", 30 * time.Second, true},
		{"2m", 2 * time.Minute, true},
		{"1month", Month, true},
		{"3months", 3 * Month, true},
		{"7d", 7 * 24 * time.Hour, true},
		{"", 0, false},
		{"soon", 0, false},
	} {
		got, err := ParseDuration(tc.text)
		if (err == nil) != tc.ok {
			t.Errorf("ParseDuration(%q) error = %v, want ok=%v", tc.text, err, tc.ok)
			continue
		}
		if got != tc.want {
			t.Errorf("ParseDuration(%q) = %v, want %v", tc.text, got, tc.want)
		}
	}
}

func TestFormatTime(t *testing.T) {
	when := time.Date(2026, 9, 11, 13, 30, 0, 0, time.UTC)
	for _, tc := range []struct{ format, want string }{
		{"dd-MM-yyyy", "11-09-2026"},
		{"date", "2026-09-11"},
		{"unix", "1789133400"},
	} {
		got, err := FormatTime(tc.format, when)
		if err != nil {
			t.Fatalf("FormatTime(%q): %v", tc.format, err)
		}
		if got != tc.want {
			t.Errorf("FormatTime(%q) = %q, want %q", tc.format, got, tc.want)
		}
	}
	if _, err := FormatTime("yyyyMMdd", when); err == nil {
		t.Error("formatted a date with a layout nobody implemented")
	}
}

func TestParseRate(t *testing.T) {
	for _, tc := range []struct {
		text string
		want float64
		ok   bool
	}{
		{"10/s", 10, true},
		{"600/m", 10, true},
		{"3600/h", 1, true},
		{"10", 0, false},
		{"0/s", 0, false},
		{"10/day", 0, false},
	} {
		got, err := ParseRate(tc.text)
		if (err == nil) != tc.ok {
			t.Errorf("ParseRate(%q) error = %v, want ok=%v", tc.text, err, tc.ok)
			continue
		}
		if got != tc.want {
			t.Errorf("ParseRate(%q) = %v, want %v", tc.text, got, tc.want)
		}
	}
}

func TestIDFieldReadsAsOneFieldOrSeveral(t *testing.T) {
	for _, tc := range []struct {
		yaml string
		want Key
	}{
		{"id_field: record_id", Key{"record_id"}},
		{"id_field: [doc, line, slot]", Key{"doc", "line", "slot"}},
		{"id_field:\n      - doc\n      - line", Key{"doc", "line"}},
	} {
		cfg, err := Parse([]byte("entities:\n  invoice:\n    " + tc.yaml + "\n"))
		if err != nil {
			t.Fatalf("%s: %v", tc.yaml, err)
		}
		got := cfg.Entities["invoice"].IDField
		if strings.Join(got, ",") != strings.Join(tc.want, ",") {
			t.Errorf("%s: read as %v, want %v", tc.yaml, got, tc.want)
		}
	}

	if _, err := Parse([]byte("entities:\n  invoice:\n    id_field: {a: b}\n")); err == nil {
		t.Error("a mapping was accepted as an id_field")
	}
}

func TestFieldsKeepTheirOrderAndTheirShape(t *testing.T) {
	const body = `name: a
kind: rest
base_url: https://erp.example
entities:
  customer:
    path: /c
    id_field: code
    pagination: { kind: none }
    full: true
    fields:
      customer_id:   { from: $id, type: text }
      customer_name: { from: name, type: text, apply: [trim, nullif_empty] }
      doc_date:      { from: dates.opened, type: date, apply: "date:DD/MM/YYYY" }
      currency:      { from: ccy, type: text, default: "'VND'" }
      is_active:     { type: boolean, default: "true" }
`
	cfg, err := Parse([]byte(body))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	fields := cfg.Entities["customer"].Fields
	want := []string{"customer_id", "customer_name", "doc_date", "currency", "is_active"}
	if len(fields) != len(want) {
		t.Fatalf("%d fields, want %d", len(fields), len(want))
	}
	for i, name := range want {
		if fields[i].Name != name {
			t.Errorf("field %d is %s, want %s: the order written is the column order", i, fields[i].Name, name)
		}
	}
	if got := fields[1].Apply; len(got) != 2 || got[0] != "trim" || got[1] != "nullif_empty" {
		t.Errorf("apply list read as %v", got)
	}
	if got := fields[2].Apply; len(got) != 1 || got[0] != "date:DD/MM/YYYY" {
		t.Errorf("apply word read as %v", got)
	}
	if cfg.Entities["customer"].StagingEntity("customer") != "customer" {
		t.Error("an entity with no staging name produces its own name")
	}
}

func TestFieldsAreValidated(t *testing.T) {
	entity := func(fields string) string {
		return "name: a\nkind: rest\nbase_url: https://erp.example\nentities:\n  customer:\n    path: /c\n    id_field: code\n    pagination: { kind: none }\n    full: true\n" + fields
	}
	for _, tc := range []struct {
		name string
		body string
		want string
	}{
		{"a column that is not a name", entity("    fields:\n      Customer-Id: { from: id, type: text }\n"), "not a column name"},
		{"fetched_at declared", entity("    fields:\n      fetched_at: { from: at, type: timestamptz }\n"), "written by the generator"},
		{"a type outside the list", entity("    fields:\n      x: { from: id, type: 'varchar(10)' }\n"), "type \"varchar(10)\" is not one of"},
		{"a default that is an expression", entity("    fields:\n      x: { from: id, type: text, default: \"now()\" }\n"), "not a literal"},
		{"a default with a quote in it", entity("    fields:\n      x: { from: id, type: text, default: \"'a' or '1'='1\" }\n"), "not a literal"},
		{"an apply nobody implemented", entity("    fields:\n      x: { from: id, type: text, apply: sql }\n"), "apply \"sql\" is not one of"},
		{"a date apply on a text column", entity("    fields:\n      x: { from: d, type: text, apply: 'date:YYYY' }\n"), "needs type date or timestamptz"},
		{"a date apply not last", entity("    fields:\n      x: { from: d, type: date, apply: ['date:YYYY', trim] }\n"), "must come last"},
		{"a path with a quote", entity("    fields:\n      x: { from: \"a'b\", type: text }\n"), "not a dotted path"},
		{"neither from nor default", entity("    fields:\n      x: { type: text }\n"), "neither from nor default"},
		{"a key the block does not know", entity("    fields:\n      x: { from: id, type: text, sql: 'x' }\n"), "has no \"sql\""},
		{"a staging name with no fields", entity("    staging: gl_entry\n"), "declares no fields"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := Parse([]byte(tc.body))
			if err == nil {
				err = cfg.Validate()
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want it to mention %q", err, tc.want)
			}
		})
	}
}
