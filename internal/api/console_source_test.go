package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"xdos/internal/console"
)

type fakeConfigs struct {
	saved []console.Version
	err   error
}

func (f *fakeConfigs) Current(ctx context.Context) (*console.Version, error) {
	if f.err != nil {
		return nil, f.err
	}
	if len(f.saved) == 0 {
		return nil, nil
	}
	last := f.saved[len(f.saved)-1]
	return &last, nil
}

func (f *fakeConfigs) Oldest(ctx context.Context) (*console.Version, error) {
	if f.err != nil {
		return nil, f.err
	}
	if len(f.saved) == 0 {
		return nil, nil
	}
	first := f.saved[0]
	return &first, nil
}

func (f *fakeConfigs) Get(ctx context.Context, version int64) (*console.Version, error) {
	for _, v := range f.saved {
		if v.Version == version {
			return &v, nil
		}
	}
	return nil, nil
}

func (f *fakeConfigs) History(ctx context.Context, limit int) ([]console.Version, error) {
	return f.saved, f.err
}

func (f *fakeConfigs) Save(ctx context.Context, body, by, note string, base *int64) (console.Version, error) {
	if f.err != nil {
		return console.Version{}, f.err
	}
	if base != nil && *base != int64(len(f.saved)) {
		return console.Version{}, console.StaleError{Current: int64(len(f.saved))}
	}
	v := console.Version{Version: int64(len(f.saved) + 1), Body: body, SavedBy: by, Note: note, SavedAt: time.Now()}
	f.saved = append(f.saved, v)
	return v, nil
}

type fakeSecrets struct {
	values map[string]string
	by     map[string]string
}

func (f *fakeSecrets) Names(ctx context.Context) ([]console.Secret, error) {
	out := []console.Secret{}
	for name := range f.values {
		out = append(out, console.Secret{Name: name, UpdatedAt: time.Now(), UpdatedBy: f.by[name]})
	}
	return out, nil
}

func (f *fakeSecrets) Set(ctx context.Context, name, value, by string) error {
	if value == "" {
		return fmt.Errorf("%s has no value", name)
	}
	if f.values == nil {
		f.values, f.by = map[string]string{}, map[string]string{}
	}
	f.values[name], f.by[name] = value, by
	return nil
}

func (f *fakeSecrets) Delete(ctx context.Context, name string) (bool, error) {
	if _, ok := f.values[name]; !ok {
		return false, nil
	}
	delete(f.values, name)
	return true, nil
}

func (f *fakeSecrets) Lookup(ctx context.Context) (map[string]string, error) { return f.values, nil }

// withSource gives an api the two stores the source pages need, and names the
// source this deployment collects as.
func withSource(a *server, name string) (*fakeConfigs, *fakeSecrets) {
	configs, secrets := &fakeConfigs{}, &fakeSecrets{}
	a.cfg.SourceName = name
	a.configs, a.secrets = configs, secrets
	return configs, secrets
}

const goodConfig = `name: acme
kind: rest
base_url: ${ACME_BASE_URL}
auth:
  kind: header
  header: X-API-KEY
  value: ${ACME_API_KEY}
entities:
  customer:
    path: /api/customers
    records_path: data
    id_field: id
    pagination:
      kind: none
    full: true
`

// A configuration naming another source would write this deployment's rows
// under a name nothing downstream reads, and no run would report it.
func TestASavedConfigurationMustNameThisDeploymentsSource(t *testing.T) {
	a, signer := newTestAPI(t)
	configs, _ := withSource(a, "somebody-else")

	rec := httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodPut, "/api/console/source",
		fmt.Sprintf(`{"body":%q}`, goodConfig), "*"))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if !strings.Contains(rec.Body.String(), "somebody-else") {
		t.Errorf("the refusal does not say which name disagrees: %s", rec.Body)
	}
	if len(configs.saved) != 0 {
		t.Errorf("saved anyway: %+v", configs.saved)
	}
}

func TestAConfigurationThatDoesNotHoldTogetherIsRefused(t *testing.T) {
	a, signer := newTestAPI(t)
	configs, _ := withSource(a, "acme")

	for _, body := range []string{
		"name: acme\nkind: rest\nentities:\n  customer: {\n",             // not yaml
		"name: acme\nkind: rest\nentities: {}\n",                         // supplies nothing
		"name: acme\nkind: rest\nentities:\n  invoices:\n    path: /x\n", // not in the vocabulary
	} {
		rec := httptest.NewRecorder()
		routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodPut, "/api/console/source",
			fmt.Sprintf(`{"body":%q}`, body), "*"))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%q: %d %s", body, rec.Code, rec.Body)
		}
	}
	if len(configs.saved) != 0 {
		t.Errorf("saved anyway: %+v", configs.saved)
	}
}

func TestSavingAConfigurationKeepsEveryVersion(t *testing.T) {
	a, signer := newTestAPI(t)
	configs, _ := withSource(a, "acme")

	for _, note := range []string{"first", "second"} {
		rec := httptest.NewRecorder()
		routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodPut, "/api/console/source",
			fmt.Sprintf(`{"body":%q,"note":%q}`, goodConfig, note), "*"))
		if rec.Code != http.StatusOK {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
	}
	if len(configs.saved) != 2 || configs.saved[0].Note != "first" || configs.saved[1].SavedBy != "root" {
		t.Fatalf("saved %+v", configs.saved)
	}

	// And the deployment now reads what was saved, not the file it fell back
	// to before.
	rec := httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodGet, "/api/console/source", "", "*"))
	var shown struct {
		Origin  string `json:"origin"`
		Version int64  `json:"version"`
		Body    string `json:"body"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &shown); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if shown.Origin != "saved" || shown.Version != 2 || !strings.Contains(shown.Body, "acme") {
		t.Fatalf("shown %+v", shown)
	}
}

// Two administrators open version 2 and both save. Without a base version the
// second silently replaces what the first just did with text that never saw
// it; the history keeps both, but nothing says so at the moment it happens.
func TestASaveOverAVersionOneHasNotSeenIsRefused(t *testing.T) {
	a, signer := newTestAPI(t)
	configs, _ := withSource(a, "acme")
	configs.saved = []console.Version{{Version: 1, Body: goodConfig}, {Version: 2, Body: goodConfig}}

	// The first administrator saves over the version both are looking at.
	rec := httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodPut, "/api/console/source",
		fmt.Sprintf(`{"body":%q,"note":"first","baseVersion":2}`, goodConfig), "*"))
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}

	// The second still names version 2, which is no longer the newest.
	rec = httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodPut, "/api/console/source",
		fmt.Sprintf(`{"body":%q,"note":"second","baseVersion":2}`, goodConfig), "*"))
	if rec.Code != http.StatusConflict {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var refused struct {
		Error   string `json:"error"`
		Version int64  `json:"version"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &refused); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if refused.Version != 3 || refused.Error == "" {
		t.Errorf("the refusal does not say which version is current: %+v", refused)
	}
	if len(configs.saved) != 3 {
		t.Errorf("saved anyway: %d versions", len(configs.saved))
	}

	// A save that names no base — an older page, the import command — is
	// taken as it always was.
	rec = httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodPut, "/api/console/source",
		fmt.Sprintf(`{"body":%q,"note":"unconditional"}`, goodConfig), "*"))
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	// And the first save on a deployment still running on its file names
	// base 0: nothing saved yet is what it saw.
	configs.saved = nil
	rec = httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodPut, "/api/console/source",
		fmt.Sprintf(`{"body":%q,"note":"adopt","baseVersion":0}`, goodConfig), "*"))
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}

// A stored value is written and never read back: the console is told which
// names are held, and that is all it can learn.
func TestASecretIsStoredButNeverReturned(t *testing.T) {
	a, signer := newTestAPI(t)
	configs, secrets := withSource(a, "acme")
	if _, err := configs.Save(context.Background(), goodConfig, "root", "", nil); err != nil {
		t.Fatalf("Save: %v", err)
	}

	rec := httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodPut, "/api/console/secrets/ACME_API_KEY", `{"value":"sk-the-real-thing"}`, "*"))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if secrets.values["ACME_API_KEY"] != "sk-the-real-thing" {
		t.Fatalf("stored %q", secrets.values["ACME_API_KEY"])
	}

	rec = httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodGet, "/api/console/secrets", "", "*"))
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), "sk-the-real-thing") {
		t.Fatalf("the value came back: %s", rec.Body)
	}
	var listed []struct {
		Name   string `json:"name"`
		Stored bool   `json:"stored"`
		Wanted bool   `json:"wanted"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listed); err != nil {
		t.Fatalf("decode: %v", err)
	}
	byName := map[string]struct {
		Name   string `json:"name"`
		Stored bool   `json:"stored"`
		Wanted bool   `json:"wanted"`
	}{}
	for _, e := range listed {
		byName[e.Name] = e
	}
	// The configuration names two; one of them is held.
	if !byName["ACME_API_KEY"].Stored || !byName["ACME_API_KEY"].Wanted {
		t.Errorf("api key %+v", byName["ACME_API_KEY"])
	}
	if byName["ACME_BASE_URL"].Stored || !byName["ACME_BASE_URL"].Wanted {
		t.Errorf("base url %+v", byName["ACME_BASE_URL"])
	}

	rec = httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodDelete, "/api/console/secrets/ACME_API_KEY", "", "*"))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	if _, held := secrets.values["ACME_API_KEY"]; held {
		t.Errorf("still held")
	}
}

// The whole point of a dry run: ask the system, show what came back, write
// nothing. The source here is a stand-in, but everything between the request
// and it is the real path a collection takes.
func TestADryRunFetchesOnePageAndStoresNothing(t *testing.T) {
	var asked []string
	erp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Path)
		if r.Header.Get("X-API-KEY") != "sk-the-real-thing" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"c-1","name":"First"},{"id":"c-2","name":"Second"}]}`))
	}))
	defer erp.Close()

	a, signer := newTestAPI(t)
	_, secrets := withSource(a, "acme")
	if err := secrets.Set(context.Background(), "ACME_BASE_URL", erp.URL, "root"); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if err := secrets.Set(context.Background(), "ACME_API_KEY", "sk-the-real-thing", "root"); err != nil {
		t.Fatalf("Set: %v", err)
	}

	rec := httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodPost, "/api/console/source/dry-run",
		fmt.Sprintf(`{"body":%q,"entity":"customer"}`, goodConfig), "*"))
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var result struct {
		OK       bool `json:"ok"`
		Records  int  `json:"records"`
		Payloads []struct {
			ExternalID string         `json:"externalId"`
			Payload    map[string]any `json:"payload"`
		} `json:"payloads"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !result.OK || result.Records != 2 || len(result.Payloads) != 2 {
		t.Fatalf("result %+v — body %s", result, rec.Body)
	}
	if result.Payloads[0].ExternalID != "c-1" || result.Payloads[0].Payload["name"] != "First" {
		t.Errorf("payload %+v", result.Payloads[0])
	}
	if len(asked) != 1 || asked[0] != "/api/customers" {
		t.Errorf("asked %v", asked)
	}
}

// A source that refuses is an answer, not a failure of the page: the operator
// is being told what the system said.
func TestADryRunReportsWhatTheSourceSaid(t *testing.T) {
	erp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer erp.Close()

	a, signer := newTestAPI(t)
	_, secrets := withSource(a, "acme")
	_ = secrets.Set(context.Background(), "ACME_BASE_URL", erp.URL, "root")
	_ = secrets.Set(context.Background(), "ACME_API_KEY", "wrong", "root")

	rec := httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodPost, "/api/console/source/dry-run",
		fmt.Sprintf(`{"body":%q,"entity":"customer"}`, goodConfig), "*"))
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var result struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if result.OK || result.Error == "" {
		t.Fatalf("result %+v", result)
	}
}

func TestTheSourcePagesRefuseASessionThatIsNotAnAdministrator(t *testing.T) {
	a, signer := newTestAPI(t)
	withSource(a, "acme")

	for _, tc := range []struct{ method, path, body string }{
		{http.MethodGet, "/api/console/source", ""},
		{http.MethodPut, "/api/console/source", `{"body":"name: acme"}`},
		{http.MethodPost, "/api/console/source/check", `{"body":"name: acme"}`},
		{http.MethodPost, "/api/console/source/dry-run", `{"entity":"customer"}`},
		{http.MethodGet, "/api/console/source/versions", ""},
		{http.MethodGet, "/api/console/secrets", ""},
		{http.MethodPut, "/api/console/secrets/ACME_API_KEY", `{"value":"x"}`},
		{http.MethodDelete, "/api/console/secrets/ACME_API_KEY", ""},
	} {
		rec := httptest.NewRecorder()
		routes(a).ServeHTTP(rec, adminRequest(t, signer, tc.method, tc.path, tc.body, "B01"))
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s %s: %d %s", tc.method, tc.path, rec.Code, rec.Body)
		}
	}
}

// A configuration whose staging model is generated from a fields block, with
// one path spelled the way a person spells one at midnight.
const mappedConfig = `name: acme
kind: rest
base_url: ${ACME_BASE_URL}
auth:
  kind: header
  header: X-API-KEY
  value: ${ACME_API_KEY}
entities:
  customer:
    path: /api/customers
    records_path: data
    id_field: id
    pagination:
      kind: none
    full: true
    fields:
      customer_id:
        from: id
        type: text
      customer_key:
        from: $id
        type: text
      customer_name:
        from: nmae
        type: text
`

// A path that names nothing is the failure nothing else in the system
// reports: the source answers, the run succeeds, and the generated column is
// null in every row. The dry run is where it has to surface.
func TestADryRunReadsTheDeclaredMappingAgainstWhatCameBack(t *testing.T) {
	erp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"id":"c-1","name":"First","segment":"internal"},{"id":"c-2","name":"Second"}]}`))
	}))
	defer erp.Close()

	a, signer := newTestAPI(t)
	_, secrets := withSource(a, "acme")
	_ = secrets.Set(context.Background(), "ACME_BASE_URL", erp.URL, "root")
	_ = secrets.Set(context.Background(), "ACME_API_KEY", "sk-the-real-thing", "root")

	rec := httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodPost, "/api/console/source/dry-run",
		fmt.Sprintf(`{"body":%q,"entity":"customer"}`, mappedConfig), "*"))
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var result struct {
		OK     bool `json:"ok"`
		Probed int  `json:"probed"`
		Fields []struct {
			Column  string `json:"column"`
			Present int    `json:"present"`
			Absent  int    `json:"absent"`
		} `json:"fields"`
		Keys []struct {
			Path   string `json:"path"`
			Mapped bool   `json:"mapped"`
		} `json:"keys"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !result.OK || result.Probed != 2 {
		t.Fatalf("result %+v — body %s", result, rec.Body)
	}

	byColumn := map[string]int{}
	for _, field := range result.Fields {
		byColumn[field.Column] = field.Absent
	}
	if byColumn["customer_id"] != 0 {
		t.Errorf("customer_id reported missing from records that carry it")
	}
	if byColumn["customer_name"] != 2 {
		t.Errorf("the misspelled path was not reported: %s", rec.Body)
	}

	// The other half of the answer: what came back that nothing reads.
	unread := map[string]bool{}
	for _, key := range result.Keys {
		if !key.Mapped {
			unread[key.Path] = true
		}
	}
	if !unread["name"] || !unread["segment"] {
		t.Errorf("the census does not name what the mapping leaves unread: %s", rec.Body)
	}
}
