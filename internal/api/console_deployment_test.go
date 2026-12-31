package api

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"xdos/internal/console"
)

// A declared column that names nothing produces a column of nulls downstream
// and no error anywhere. The dry run catches it before a collection; this
// catches it after one, against the rows that actually arrived, without
// calling the source again.
func TestTheCollectedRecordsAreReadAgainstTheDeclaredMapping(t *testing.T) {
	a, signer := newTestAPI(t)
	configs, _ := withSource(a, "acme")
	configs.saved = []console.Version{{Version: 1, Body: mappedConfig}}
	a.collection = &fakeCollection{records: map[string][]console.Collected{
		"customer": {
			{ExternalID: "1", Payload: json.RawMessage(`{"id":"1","name":"Công ty A","group":{"code":"G1"}}`)},
			{ExternalID: "2", Payload: json.RawMessage(`{"id":"2","name":"Công ty B","group":{"code":"G2"}}`)},
		},
	}}

	rec := httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodGet, "/api/console/records?entity=customer", "", "*"))
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var read struct {
		Probed  int                  `json:"probed"`
		Fields  []console.FieldProbe `json:"fields"`
		Keys    []console.PayloadKey `json:"keys"`
		Payload []map[string]any     `json:"payloads"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &read); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if read.Probed != 2 || len(read.Payload) != 2 {
		t.Fatalf("read %d records, showed %d", read.Probed, len(read.Payload))
	}

	found := map[string]console.FieldProbe{}
	for _, probe := range read.Fields {
		found[probe.Column] = probe
	}
	if got := found["customer_id"]; got.Present != 2 || got.Absent != 0 {
		t.Errorf("a column that is there reads as %+v", got)
	}
	// The record's identity is the stored key, not a field of the payload.
	// Read from the payload alone it was reported missing from every record
	// the deployment held, while the dry run on the same mapping found it —
	// two answers to one question, and the wrong one on the tab that says
	// what is actually in the database.
	if got := found["customer_key"]; got.Present != 2 || got.Absent != 0 {
		t.Errorf("the stored key reads as %+v", got)
	}
	// The one this exists for: a path spelled the way somebody spells one at
	// midnight, which nothing else in the system reports.
	if got := found["customer_name"]; got.Absent != 2 || got.Present != 0 {
		t.Errorf("a misspelled path reads as %+v", got)
	}
	if len(read.Keys) == 0 {
		t.Errorf("nothing was said about what the records do carry")
	}
}

// A deployment's own sql is the one part of it that is still a file, mounted
// read-only. Until it could be read here, reading it meant a shell on the
// host.
func TestTheDeploymentsOwnSqlIsListedAndReadOneFileAtATime(t *testing.T) {
	a, signer := newTestAPI(t)
	root := t.TempDir()
	for path, body := range map[string]string{
		"models/stg_invoice_line.sql": "select 1 as invoice_line_id\n",
		"macros/amount.sql":           "{% macro amount() %}1{% endmacro %}\n",
		"models/notes.txt":            "not sql, not listed",
	} {
		full := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("XDOS_SOURCE_SQL", root)

	rec := httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodGet, "/api/console/models", "", "*"))
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var listing struct {
		Root  string `json:"root"`
		Files []struct {
			Path string `json:"path"`
			Kind string `json:"kind"`
			Body string `json:"body"`
		} `json:"files"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listing); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(listing.Files) != 2 {
		t.Fatalf("listed %+v", listing.Files)
	}
	for _, file := range listing.Files {
		if file.Body != "" {
			t.Errorf("%s came with its text nobody asked for", file.Path)
		}
	}

	rec = httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodGet,
		"/api/console/models?file=models/stg_invoice_line.sql", "", "*"))
	if err := json.Unmarshal(rec.Body.Bytes(), &listing); err != nil {
		t.Fatalf("decode: %v", err)
	}
	read := 0
	for _, file := range listing.Files {
		if file.Body != "" {
			read++
			if !strings.Contains(file.Body, "invoice_line_id") {
				t.Errorf("%s reads as %q", file.Path, file.Body)
			}
		}
	}
	if read != 1 {
		t.Errorf("%d files came with their text", read)
	}
}

// What a deployment is, in the form another one is brought up from — and
// without the one thing that must not travel in a file.
func TestTheExportCarriesTheConfigurationAndRulesAndNoCredential(t *testing.T) {
	a, signer := newTestAPI(t)
	configs, _ := withSource(a, "acme")
	configs.saved = []console.Version{{Version: 3, Body: goodConfig, SavedBy: "root"}}
	rules := withRules(t, a, ruleDeclaration)
	rules.saved = map[string]console.Rule{
		"cfg_account_map": {Name: "cfg_account_map", Version: 2, Rows: []map[string]any{
			{"account_prefix": "511", "role": "revenue", "note": "doanh thu"},
		}},
	}

	rec := httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodGet, "/api/console/export", "", "*"))
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if got := rec.Header().Get("Content-Disposition"); !strings.Contains(got, "acme-") {
		t.Errorf("the download is not named after the deployment: %q", got)
	}

	body := rec.Body.Bytes()
	archive, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatalf("not a zip: %v", err)
	}
	held := map[string]string{}
	for _, file := range archive.File {
		opened, err := file.Open()
		if err != nil {
			t.Fatalf("open %s: %v", file.Name, err)
		}
		text, err := io.ReadAll(opened)
		opened.Close()
		if err != nil {
			t.Fatalf("read %s: %v", file.Name, err)
		}
		held[file.Name] = string(text)
	}

	if !strings.Contains(held["source.yml"], "name: acme") {
		t.Errorf("source.yml is %q", held["source.yml"])
	}
	if !strings.Contains(held["seeds/cfg_account_map.csv"], "511,revenue") {
		t.Errorf("the rule is %q", held["seeds/cfg_account_map.csv"])
	}
	if _, has := held["README.txt"]; !has {
		t.Errorf("nothing in the file says what it is: %v", held)
	}
	// The values a configuration names stay where they are. That they are
	// named is the whole of what travels.
	for name, text := range held {
		if strings.Contains(text, "a-real-api-key") {
			t.Errorf("%s carries a credential", name)
		}
	}
}

// A figure the catalogue already knows, so a deployment with millions of rows
// answers it as fast as an empty one.
func TestStorageSaysWhatTakesTheRoom(t *testing.T) {
	a, signer := newTestAPI(t)
	withSource(a, "acme")
	a.collection = &fakeCollection{sizes: console.Storage{Database: 5 << 30, Records: 4 << 30, Core: 1 << 29}}

	rec := httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodGet, "/api/console/storage", "", "*"))
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var sizes console.Storage
	if err := json.Unmarshal(rec.Body.Bytes(), &sizes); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if sizes.Records != 4<<30 || sizes.Database != 5<<30 {
		t.Fatalf("sizes %+v", sizes)
	}
}

// A fact cube missing from the scope table is served unfiltered to every
// token, and nothing downstream can tell. The command that checks it needs a
// checkout; this is the same check where an operator can reach it.
func TestTheConsoleVerifiesItsOwnScoping(t *testing.T) {
	a, signer := newTestAPI(t)
	a.cubeRoot = filepath.Join("..", "..")
	// The settings a deployment runs with, as the service reads them from
	// its own environment rather than from a file on the host.
	a.cfg.Tenant = "acme"
	for name, value := range map[string]string{
		"XDOS_TENANT":           "acme",
		"XDOS_SESSION_KEY":      "a-session-key-of-at-least-32-bytes--",
		"CUBEJS_API_SECRET":     "a-cube-secret-of-at-least-32-bytes--",
		"CUBEJS_DEV_MODE":       "false",
		"CUBEJS_DB_USER":        "cube_user",
		"CUBEJS_CUBESTORE_HOST": "cubestore",
		"CUBEJS_CUBESTORE_PORT": "3030",
		"XDOS_DATABASE_URL":     "postgres://xdos:pw@postgres:5432/xdos_acme",
		"POSTGRES_DB":           "xdos_acme",
		"POSTGRES_USER":         "xdos",
		"POSTGRES_PASSWORD":     "pw",
	} {
		t.Setenv(name, value)
	}

	rec := httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodGet, "/api/console/scope", "", "*"))
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var report struct {
		OK     bool `json:"ok"`
		Checks []struct {
			Group  string `json:"group"`
			Status string `json:"status"`
			Name   string `json:"name"`
		} `json:"checks"`
		NotHere []string `json:"notHere"`
		Command string   `json:"command"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &report); err != nil {
		t.Fatalf("decode: %v", err)
	}

	groups := map[string]int{}
	for _, check := range report.Checks {
		groups[check.Group]++
		if check.Status == "FAIL" {
			t.Errorf("failed: [%s] %s", check.Group, check.Name)
		}
	}
	if groups["cube"] == 0 {
		t.Errorf("the model was not read at all: %+v", report.Checks)
	}
	if groups["env"] == 0 {
		t.Errorf("the settings this process runs with were not read: %+v", report.Checks)
	}
	// What cannot be checked from inside a container is said rather than
	// left out: a check that silently ran against nothing reads as a pass.
	if len(report.NotHere) == 0 || report.Command == "" {
		t.Errorf("the report does not say what it could not check: %+v", report)
	}
}

// The page reports; it does not refuse. A column can be empty because the
// source has no such field, which is as true as a misspelling and not a
// fault — so what the api carries is the count and the names.
func TestTheStagingScanNamesTheColumnsThatHoldNothing(t *testing.T) {
	a, signer := newTestAPI(t)
	withSource(a, "acme")
	a.collection = &fakeCollection{staging: []console.StagingTable{
		{Name: "stg_invoice_line", Rows: 150515, Empty: []string{"return_doc_no", "return_line_no"}},
		{Name: "stg_customer", Rows: 6434, Empty: []string{}},
		{Name: "stg_ar_opening", Rows: 0, Empty: []string{}},
	}}

	rec := httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodGet, "/api/console/staging", "", "*"))
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var report struct {
		Schema string                 `json:"schema"`
		Tables []console.StagingTable `json:"tables"`
		Empty  int                    `json:"empty"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &report); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if report.Schema != stagingSchema || len(report.Tables) != 3 {
		t.Fatalf("report %+v", report)
	}
	if report.Empty != 2 {
		t.Errorf("counted %d empty columns, want the two on the invoice line", report.Empty)
	}
}

// A deployment's folder is where that deployment keeps its own things, and
// some of them are readable by nobody but their owner — its .env among them.
// The service runs as nobody and mounts the folder read-only, so copying one
// in order to check the source fails, and the whole check stops working over
// a file it never reads.
func TestTheDeploymentCheckIgnoresWhatItDoesNotRead(t *testing.T) {
	from, to := t.TempDir(), t.TempDir()
	if err := os.MkdirAll(filepath.Join(from, "models"), 0o755); err != nil {
		t.Fatal(err)
	}
	for path, body := range map[string]string{
		"source.yml":              "name: acme\n",
		"models/stg_customer.sql": "select 1\n",
	} {
		if err := os.WriteFile(filepath.Join(from, path), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// Unreadable, like the real one: owner-only, and this process is not
	// running as a user that may read it when it is not its own.
	secret := filepath.Join(from, ".env")
	if err := os.WriteFile(secret, []byte("ACME_API_KEY=real\n"), 0o000); err != nil {
		t.Fatal(err)
	}

	if err := linkInto(from, to); err != nil {
		t.Fatalf("linkInto: %v", err)
	}
	if _, err := os.Stat(filepath.Join(to, "source.yml")); err != nil {
		t.Errorf("the configuration was not copied: %v", err)
	}
	if _, err := os.Stat(filepath.Join(to, "models", "stg_customer.sql")); err != nil {
		t.Errorf("a model was not copied: %v", err)
	}
	if _, err := os.Stat(filepath.Join(to, ".env")); !os.IsNotExist(err) {
		t.Errorf("a hidden file was copied: %v", err)
	}
}
