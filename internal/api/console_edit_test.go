package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"xdos/internal/console"
)

// A form's change comes back as text, read the way a check reads it, and
// nothing is saved by it: the draft the page holds is what a save sends,
// through the one door every save goes through.
func TestAFormEditReturnsTheTextAndSavesNothing(t *testing.T) {
	a, signer := newTestAPI(t)
	configs, _ := withSource(a, "acme")

	rec := httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodPost, "/api/console/source/edit",
		fmt.Sprintf(`{"body":%q,"edit":{"connection":{"kind":"rest","baseUrl":"${ACME_BASE_URL}","auth":{"kind":"bearer","token":"${ACME_TOKEN}"},"rateLimit":"5/s"}}}`, goodConfig), "*"))
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var answer struct {
		Body    string             `json:"body"`
		OK      bool               `json:"ok"`
		Problem string             `json:"problem"`
		Source  console.SourceInfo `json:"source"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &answer); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !answer.OK || answer.Problem != "" {
		t.Fatalf("the edited text does not hold together: %s", answer.Problem)
	}
	if !strings.Contains(answer.Body, "kind: bearer") || !strings.Contains(answer.Body, "token: ${ACME_TOKEN}") || strings.Contains(answer.Body, "X-API-KEY") {
		t.Errorf("the text is not the edit:\n%s", answer.Body)
	}
	if answer.Source.Connection == nil || answer.Source.Connection.Auth != "bearer" {
		t.Errorf("the reading does not describe the edited text: %+v", answer.Source.Connection)
	}
	// The name the source is stored under is still checked, the same way.
	for _, ref := range answer.Source.Env {
		if ref.Name == "ACME_TOKEN" && ref.Set {
			t.Errorf("a value nothing supplies reads as set")
		}
	}
	if len(configs.saved) != 0 {
		t.Errorf("an edit saved a version: %+v", configs.saved)
	}

	// An edit that cannot be made says so rather than answering with text.
	rec = httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodPost, "/api/console/source/edit",
		fmt.Sprintf(`{"body":%q,"edit":{"entity":{"name":"nothing","remove":true}}}`, goodConfig), "*"))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
}

// What a form may offer is what the parser and the contract accept, read
// from them rather than written a second time in the page.
func TestTheVocabularyIsReadFromTheContract(t *testing.T) {
	a, signer := newTestAPI(t)
	a.cubeRoot = filepath.Join("..", "..")

	rec := httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodGet, "/api/console/vocabulary", "", "*"))
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var vocabulary struct {
		Entities []struct {
			Name    string `json:"name"`
			Columns []struct {
				Name string `json:"name"`
				Type string `json:"type"`
			} `json:"columns"`
		} `json:"entities"`
		Mandatory []struct {
			Name string `json:"name"`
		} `json:"mandatory"`
		SourceEntities  []string `json:"sourceEntities"`
		AuthKinds       []string `json:"authKinds"`
		PaginationKinds []string `json:"paginationKinds"`
		WindowFormats   []string `json:"windowFormats"`
		ColumnTypes     []string `json:"columnTypes"`
		ApplyWords      []string `json:"applyWords"`
		IDRef           string   `json:"idRef"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &vocabulary); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(vocabulary.Entities) != 20 || len(vocabulary.Mandatory) != 6 {
		t.Fatalf("%d entities, %d mandatory", len(vocabulary.Entities), len(vocabulary.Mandatory))
	}
	for _, e := range vocabulary.Entities {
		if len(e.Columns) == 0 {
			t.Errorf("%s has no columns", e.Name)
		}
		for _, c := range e.Columns {
			if c.Name == "fetched_at" {
				t.Errorf("%s offers the column the generator writes itself", e.Name)
			}
			if c.Type == "" {
				t.Errorf("%s.%s has no type", e.Name, c.Name)
			}
		}
	}
	if len(vocabulary.SourceEntities) == 0 {
		t.Errorf("the collector's entity names are not offered")
	}
	if len(vocabulary.AuthKinds) != 4 || len(vocabulary.PaginationKinds) != 4 || len(vocabulary.WindowFormats) == 0 || len(vocabulary.ColumnTypes) == 0 || len(vocabulary.ApplyWords) != 4 || vocabulary.IDRef != "$id" {
		t.Errorf("the lists are %+v", vocabulary)
	}
}
