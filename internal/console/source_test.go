package console

import (
	"strings"
	"testing"
)

// A configuration of the shape a deployment over HTTP has, kept beside the
// package that parses it. A deployment's own file is that deployment's: it
// lives where they keep it, not in this repository, so what this checks is
// the description rather than any one system.
const restFixture = "../source/decl/testdata/acme/source.yml"

const sqlFixture = "../source/decl/testdata/warehouse/source.yml"

// The description is what an operator reads when collection has stopped.
func TestDescribeReadsAConfigurationFile(t *testing.T) {
	supplied := map[string]string{"ACME_BASE_URL": "env"}
	info := Describe(restFixture, "acme", func(name string) string { return supplied[name] })

	if info.Problem != "" {
		t.Fatalf("problem: %s", info.Problem)
	}
	if !info.Described || info.Name != "acme" || info.Kind != "rest" {
		t.Fatalf("described %v, name %q, kind %q", info.Described, info.Name, info.Kind)
	}
	if len(info.Derives) != 2 || info.Derives[0] != "receivables" {
		t.Errorf("derives read as %v", info.Derives)
	}

	byName := map[string]DeclaredEntity{}
	for _, e := range info.Entities {
		byName[e.Name] = e
	}
	if _, ok := byName["invoice.hd"]; !ok {
		t.Fatalf("entities %v", info.EntityNames())
	}
	if walk := byName["invoice.hd"].Walk; walk != "window" {
		t.Errorf("the document walk is %q, want window", walk)
	}
	if walk := byName["customer"].Walk; walk != "full" {
		t.Errorf("customer walks %q, want full", walk)
	}
	// customer declares its mapping in full, so its staging model is
	// generated rather than written by hand.
	if !byName["customer"].Generated {
		t.Errorf("customer should be generated from its fields block")
	}

	// Whether a credential is present is reportable; the credential is not.
	var sawKey bool
	for _, ref := range info.Env {
		if ref.Name == "ACME_API_KEY" {
			sawKey = true
			if ref.Set {
				t.Errorf("ACME_API_KEY reported set, and nothing set it")
			}
		}
		if ref.Name == "ACME_BASE_URL" && !ref.Set {
			t.Errorf("ACME_BASE_URL reported unset, and the environment holds it")
		}
	}
	if !sawKey {
		t.Errorf("env refs %v do not name the api key", info.Env)
	}
}

// A file that cannot be read is the state the page exists to explain, so it
// must render rather than fail.
func TestDescribeReportsWhatItCouldNotRead(t *testing.T) {
	info := Describe("../source/decl/testdata/acme/does-not-exist.yml", "acme", func(string) string { return "" })
	if info.Problem == "" {
		t.Fatalf("a missing file left no problem to show")
	}
	if info.Name != "acme" {
		t.Errorf("name %q, want the deployment's own", info.Name)
	}
	if info.Entities == nil || info.Env == nil {
		t.Errorf("entities and env must render as empty lists, not null")
	}
}

// A source implemented in Go has no file, and saying so is not a problem.
func TestDescribeSaysWhenThereIsNoFile(t *testing.T) {
	info := Describe("", "handwritten", func(string) string { return "" })
	if info.Described {
		t.Errorf("described from nothing")
	}
	if info.Problem != "" {
		t.Errorf("problem %q, want none", info.Problem)
	}
	if strings.TrimSpace(info.Name) != "handwritten" {
		t.Errorf("name %q", info.Name)
	}
}

// The page is a projection of the configuration, so what it projects is
// checked against two written in full: between them they use both kinds and
// every walk.
func TestDescribeProjectsWhatTheConfigurationSays(t *testing.T) {
	info := Describe(restFixture, "acme", func(string) string { return "" })
	if info.Problem != "" {
		t.Fatalf("problem: %s", info.Problem)
	}
	if info.Connection == nil || info.Connection.BaseURL == "" {
		t.Fatalf("connection %+v, want the base url the requests go to", info.Connection)
	}

	byName := map[string]DeclaredEntity{}
	for _, e := range info.Entities {
		byName[e.Name] = e
	}

	invoice := byName["invoice.hd"]
	if invoice.Path == "" {
		t.Errorf("the document entity has no path to show")
	}
	if invoice.Window == nil || invoice.Window.Chunk == "" || invoice.Window.StartParam == "" {
		t.Errorf("window %+v, want the span it is walked in", invoice.Window)
	}
	if len(invoice.IDField) == 0 {
		t.Errorf("the document entity has no identity to show")
	}
	if invoice.Pagination == nil || invoice.Pagination.Kind == "" {
		t.Errorf("pagination %+v", invoice.Pagination)
	}

	// A generated entity shows the mapping the model is generated from, which
	// is the thing a dry run is read against.
	customer := byName["customer"]
	if !customer.Generated || len(customer.Fields) == 0 {
		t.Fatalf("customer %+v, want its declared fields", customer)
	}
	var sawFrom bool
	for _, field := range customer.Fields {
		if field.Column == "" {
			t.Errorf("a field with no column: %+v", field)
		}
		if field.From != "" {
			sawFrom = true
		}
	}
	if !sawFrom {
		t.Errorf("no field names where it is read from")
	}
}

// The sql kind keeps its statement where the rest kind keeps a path, and an
// operator reading the page has to see whichever one applies.
func TestDescribeProjectsTheSQLKind(t *testing.T) {
	info := Describe(sqlFixture, "warehouse", func(string) string { return "" })
	if info.Problem != "" {
		t.Fatalf("problem: %s", info.Problem)
	}
	if info.Kind != "sql" || info.Connection == nil || info.Connection.Driver == "" {
		t.Fatalf("kind %q, connection %+v", info.Kind, info.Connection)
	}
	if info.Connection.DSN == nil {
		t.Fatalf("no dsn shown, and it is the whole connection")
	}
	// A configuration names its credential rather than holding it; saying
	// which is the point of the flag.
	if info.Connection.DSN.Literal {
		t.Errorf("the connection string is written into the file rather than named")
	}
	for _, e := range info.Entities {
		if e.SQL == "" {
			t.Errorf("%s has no statement to show", e.Name)
		}
		if len(e.CursorFields) == 0 {
			t.Errorf("%s has no keyset to page by", e.Name)
		}
	}
}
