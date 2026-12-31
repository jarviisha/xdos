package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"xdos/internal/console"
)

type fakeModels struct {
	saved []console.Model
	next  int64
}

func (f *fakeModels) Current(context.Context) (map[string]console.Model, error) {
	out := map[string]console.Model{}
	for _, m := range f.saved {
		out[m.Kind+"/"+m.Name] = m
	}
	return out, nil
}

func (f *fakeModels) History(_ context.Context, kind, name string, _ int) ([]console.Model, error) {
	var out []console.Model
	for i := len(f.saved) - 1; i >= 0; i-- {
		if f.saved[i].Kind == kind && f.saved[i].Name == name {
			m := f.saved[i]
			m.Body = ""
			out = append(out, m)
		}
	}
	return out, nil
}

func (f *fakeModels) Get(_ context.Context, version int64) (*console.Model, error) {
	for _, m := range f.saved {
		if m.Version == version {
			return &m, nil
		}
	}
	return nil, nil
}

func (f *fakeModels) Save(_ context.Context, kind, name, body, by, note string) (console.Model, error) {
	if strings.TrimSpace(body) == "" {
		return console.Model{}, fmt.Errorf("%s: no sql given", name)
	}
	f.next++
	m := console.Model{Name: name, Kind: kind, Version: f.next, SavedAt: time.Now(), SavedBy: by, Note: note, Body: body}
	f.saved = append(f.saved, m)
	return m, nil
}

func (f *fakeModels) Withdraw(_ context.Context, kind, name, by, note string) (console.Model, error) {
	f.next++
	m := console.Model{Name: name, Kind: kind, Version: f.next, SavedAt: time.Now(), SavedBy: by, Note: note, Withdrawn: true}
	f.saved = append(f.saved, m)
	return m, nil
}

// A model saved from the console is what the build reads, over the folder's
// file of the same name, and the listing says which is which.
func TestASavedModelIsListedOverTheFoldersFile(t *testing.T) {
	a, signer := newTestAPI(t)
	store := &fakeModels{}
	a.models = store
	a.cfg.SourceConfig = "../../internal/source/decl/testdata/acme/source.yml"
	folder := t.TempDir()
	t.Setenv("XDOS_SOURCE_SQL", folder)
	mustWrite(t, filepath.Join(folder, "models", "stg_customer.sql"), "select 'folder'")

	rec := httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodPut, "/api/console/models/models/stg_customer",
		`{"body":"select 'saved'","note":"from the console"}`, "*"))
	if rec.Code != http.StatusOK {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), "select 'saved'") {
		t.Errorf("the whole body came back with the receipt: %s", rec.Body)
	}

	rec = httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodGet, "/api/console/models?file=models/stg_customer.sql", "", "*"))
	if rec.Code != http.StatusOK {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	var listing struct {
		Files []struct {
			Path         string `json:"path"`
			Origin       string `json:"origin"`
			AlsoInFolder bool   `json:"alsoInFolder"`
			Version      int64  `json:"version"`
			Body         string `json:"body"`
		} `json:"files"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listing); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(listing.Files) != 1 {
		t.Fatalf("files %+v, want the one path once", listing.Files)
	}
	if f := listing.Files[0]; f.Origin != "saved" || !f.AlsoInFolder || f.Version != 1 || f.Body != "select 'saved'" {
		t.Fatalf("listed %+v", f)
	}

	// Withdrawn, the folder's file is what is left.
	rec = httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodDelete, "/api/console/models/models/stg_customer?note=back+to+the+file", "", "*"))
	if rec.Code != http.StatusOK {
		t.Fatalf("withdraw: %d %s", rec.Code, rec.Body)
	}
	rec = httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodGet, "/api/console/models", "", "*"))
	if err := json.Unmarshal(rec.Body.Bytes(), &listing); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(listing.Files) != 1 || listing.Files[0].Origin != "folder" {
		t.Fatalf("after withdrawing %+v", listing.Files)
	}
	// And withdrawing what is not saved is refused: the folder is the host's.
	rec = httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodDelete, "/api/console/models/models/stg_customer", "", "*"))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("withdrawing a folder file: %d %s", rec.Code, rec.Body)
	}

	rec = httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodGet, "/api/console/models/models/stg_customer/versions", "", "*"))
	var versions []console.Model
	if err := json.Unmarshal(rec.Body.Bytes(), &versions); err != nil || len(versions) != 2 || !versions[0].Withdrawn {
		t.Fatalf("versions %v %+v", err, versions)
	}
}

// A staging model is named for an entity of the contract and nothing else:
// any other name is a table nobody reads, built on every run.
func TestAStagingModelIsNamedForAContractEntity(t *testing.T) {
	a, signer := newTestAPI(t)
	a.models = &fakeModels{}
	for _, name := range []string{"stg_hoa_don", "customer", "stg_"} {
		rec := httptest.NewRecorder()
		routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodPut, "/api/console/models/models/"+name, `{"body":"select 1"}`, "*"))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	rec := httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodPut, "/api/console/models/macros/ledger_rows", `{"body":"{% macro ledger_rows() %}{% endmacro %}"}`, "*"))
	if rec.Code != http.StatusOK {
		t.Errorf("a macro: %d %s", rec.Code, rec.Body)
	}
	rec = httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodPut, "/api/console/models/views/x", `{"body":"select 1"}`, "*"))
	if rec.Code != http.StatusNotFound {
		t.Errorf("a kind that is not models or macros: %d %s", rec.Code, rec.Body)
	}
	rec = httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodPut, "/api/console/models/models/stg_customer", `{"body":"select 1"}`, "B01"))
	if rec.Code != http.StatusForbidden {
		t.Errorf("a reader saved sql: %d %s", rec.Code, rec.Body)
	}
}

func mustWrite(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}
