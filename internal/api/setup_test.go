package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The window that lets somebody claim a deployment without a shell, and the
// two things that keep it narrow: it needs the token from the deployment's own
// log, and it closes for good the moment an account exists.
func TestAnUnclaimedDeploymentIsClaimedOnceAndThenNeverAgain(t *testing.T) {
	a, _ := newTestAPI(t)
	a.accounts = &fakeAccounts{}

	rec := httptest.NewRecorder()
	routes(a).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/console/setup", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"needsAdministrator":true`) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}

	// Without the token, nothing: whoever merely reaches the page is not
	// whoever installed the deployment.
	rec = httptest.NewRecorder()
	routes(a).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/console/setup",
		strings.NewReader(`{"token":"guess","user":"root"}`)))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("a wrong token was accepted: %d %s", rec.Code, rec.Body)
	}

	token := a.setup.Token()
	rec = httptest.NewRecorder()
	routes(a).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/console/setup",
		strings.NewReader(`{"token":"`+token+`","user":"root"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var claimed struct {
		User     string `json:"user"`
		Scope    string `json:"scope"`
		Password string `json:"password"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &claimed); err != nil {
		t.Fatal(err)
	}
	// The first account has to see everything: there is nobody to widen it
	// afterwards, and one that cannot open the console needs a shell again.
	if claimed.User != "root" || claimed.Scope != "*" || claimed.Password == "" {
		t.Fatalf("claimed %+v", claimed)
	}

	rec = httptest.NewRecorder()
	routes(a).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/console/setup", nil))
	if !strings.Contains(rec.Body.String(), `"needsAdministrator":false`) {
		t.Errorf("the window stayed open: %s", rec.Body)
	}

	rec = httptest.NewRecorder()
	routes(a).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/console/setup",
		strings.NewReader(`{"token":"`+token+`","user":"second"}`)))
	if rec.Code != http.StatusConflict {
		t.Errorf("a second account was claimed through the setup window: %d %s", rec.Code, rec.Body)
	}
}
