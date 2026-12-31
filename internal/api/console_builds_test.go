package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"xdos/internal/console"
)

type fakeBuilds struct {
	recent []console.Build
	state  console.BuildState
	err    error
}

func (f *fakeBuilds) Recent(context.Context, int) ([]console.Build, error) { return f.recent, f.err }

func (f *fakeBuilds) State(context.Context) (console.BuildState, error) { return f.state, f.err }

func (f *fakeBuilds) Request(_ context.Context, by, note string) (console.Build, error) {
	if f.err != nil {
		return console.Build{}, f.err
	}
	for _, build := range f.recent {
		if build.Waiting() {
			return console.Build{}, fmt.Errorf("a build is %w as #%d", console.ErrAlreadyQueued, build.ID)
		}
	}
	now := time.Now()
	build := console.Build{ID: int64(len(f.recent) + 1), RequestedBy: by, RequestedAt: &now, Note: note}
	f.recent = append([]console.Build{build}, f.recent...)
	return build, nil
}

// Nothing a deployment's people save moves a figure until a build reads it,
// so the page that shows what was collected has to say when that last
// happened — and the button that asks for it writes a row like every other
// request, because the api starts nothing itself.
func TestOverviewSaysWhenTheFiguresWereLastBuilt(t *testing.T) {
	a, signer := newTestAPI(t)
	a.cfg.SourceName = "acme"
	withSource(a, "acme")
	a.cfg.SourceConfig = "../source/decl/testdata/acme/source.yml"
	a.collection = &fakeCollection{}

	built := time.Now().Add(-2 * time.Hour)
	ruled := time.Now().Add(-time.Hour)
	a.builds = &fakeBuilds{state: console.BuildState{
		Last:         &console.Build{ID: 7, StartedAt: &built, FinishedAt: &built, Status: "ok"},
		LastOKAt:     &built,
		RulesSavedAt: &ruled,
	}}

	rec := httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodGet, "/api/console/overview", "", "*"))
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var body struct {
		State console.BuildState `json:"state"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.State.Last == nil || body.State.Last.ID != 7 || body.State.Last.Status != "ok" {
		t.Fatalf("last build %+v", body.State.Last)
	}
	// The one comparison the band is for: a rule saved after the last build
	// is a rule no figure has been computed with yet.
	if body.State.RulesSavedAt == nil || body.State.LastOKAt == nil ||
		!body.State.LastOKAt.Before(*body.State.RulesSavedAt) {
		t.Fatalf("state %+v", body.State)
	}
}

func TestABuildIsAskedForOnceAndShowsInTheActivity(t *testing.T) {
	a, signer := newTestAPI(t)
	withSource(a, "acme")
	a.collection = &fakeCollection{}
	a.builds = &fakeBuilds{}

	rec := httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodPost, "/api/console/builds", `{"note":"new revenue accounts"}`, "*"))
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var queued console.Build
	if err := json.Unmarshal(rec.Body.Bytes(), &queued); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !queued.Waiting() || queued.RequestedBy == "" || queued.Note != "new revenue accounts" {
		t.Fatalf("queued %+v", queued)
	}

	// A second while the first waits would read exactly what the first is
	// about to build.
	rec = httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodPost, "/api/console/builds", "", "*"))
	if rec.Code != http.StatusConflict {
		t.Fatalf("a second build was queued: %d %s", rec.Code, rec.Body)
	}

	rec = httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodGet, "/api/console/activity", "", "*"))
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var activity struct {
		Builds []console.Build `json:"builds"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &activity); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(activity.Builds) != 1 || activity.Builds[0].ID != queued.ID {
		t.Fatalf("builds %+v", activity.Builds)
	}
}

// The console configures the deployment. A session that sees one branch is a
// reader of the dashboard, and asking for a build is not theirs to do.
func TestAskingForABuildNeedsAnAdministrator(t *testing.T) {
	a, signer := newTestAPI(t)
	withSource(a, "acme")
	a.builds = &fakeBuilds{}

	rec := httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodPost, "/api/console/builds", "", "B01"))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}
