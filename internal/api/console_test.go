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

	"xdos/internal/auth"
	"xdos/internal/console"
)

type fakeCollection struct {
	entities []console.Entity
	counts   map[string]int64
	declared []string
	queued   []console.Request
	records  map[string][]console.Collected
	sizes    console.Storage
	staging  []console.StagingTable
	err      error
}

func (f *fakeCollection) Counts(ctx context.Context, source string) (map[string]int64, error) {
	return f.counts, f.err
}

func (f *fakeCollection) Entities(ctx context.Context, source string, declared []string) ([]console.Entity, error) {
	f.declared = declared
	return f.entities, f.err
}

func (f *fakeCollection) Requests(ctx context.Context, limit int) ([]console.Request, error) {
	return f.queued, f.err
}

func (f *fakeCollection) Runs(ctx context.Context, limit int) ([]console.NamedRun, error) {
	return nil, f.err
}

func (f *fakeCollection) Sample(ctx context.Context, source, entity string, limit int) ([]console.Collected, error) {
	return f.records[entity], f.err
}

func (f *fakeCollection) Sizes(ctx context.Context) (console.Storage, error) {
	return f.sizes, f.err
}

func (f *fakeCollection) StagingColumns(ctx context.Context, schema string) ([]console.StagingTable, error) {
	return f.staging, f.err
}

func (f *fakeCollection) Request(ctx context.Context, entities []string, full bool, by string) (console.Request, error) {
	if f.err != nil {
		return console.Request{}, f.err
	}
	request := console.Request{ID: int64(len(f.queued) + 1), Entities: entities, Full: full, RequestedBy: by}
	f.queued = append(f.queued, request)
	return request, nil
}

// The console configures the deployment, so it is the administrator's page and
// nobody else's. A session scoped to a branch is a reader of the dashboard.
func TestConsoleRefusesASessionThatIsNotAnAdministrator(t *testing.T) {
	a, signer := newTestAPI(t)
	a.collection = &fakeCollection{}
	withSource(a, "acme")

	for _, tc := range []struct{ method, path, body string }{
		{http.MethodGet, "/api/console/overview", ""},
		{http.MethodGet, "/api/console/activity", ""},
		{http.MethodPost, "/api/console/runs", `{"entities":["invoice"]}`},
	} {
		rec := httptest.NewRecorder()
		routes(a).ServeHTTP(rec, adminRequest(t, signer, tc.method, tc.path, tc.body, "B01"))
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s %s: %d %s", tc.method, tc.path, rec.Code, rec.Body)
		}
	}
}

func TestOverviewDescribesTheDeploymentsSource(t *testing.T) {
	a, signer := newTestAPI(t)
	a.cfg.SourceName = "acme"
	withSource(a, "acme")
	// A configuration of the shape a deployment has, from the package that
	// parses it: a deployment's own file lives where that deployment keeps
	// it, which is not in this repository.
	a.cfg.SourceConfig = "../source/decl/testdata/acme/source.yml"
	collection := &fakeCollection{entities: []console.Entity{{Name: "invoice", Declared: true, Collected: true}}}
	a.collection = collection

	rec := httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodGet, "/api/console/overview", "", "*"))
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var body struct {
		Contract int                `json:"contract"`
		Tenant   string             `json:"tenant"`
		Source   console.SourceInfo `json:"source"`
		Entities []console.Entity   `json:"entities"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Contract != ConsoleContract || body.Tenant != "acme" {
		t.Errorf("contract %d, tenant %q", body.Contract, body.Tenant)
	}
	if body.Source.Name != "acme" || body.Source.Kind != "rest" || body.Source.Problem != "" {
		t.Errorf("source %+v", body.Source)
	}
	// The file says which entities should exist; storage says what arrived.
	// The page needs both, so the file's list is what the store is asked for.
	if len(collection.declared) == 0 || collection.declared[0] == "" {
		t.Errorf("declared %v", collection.declared)
	}
	if len(body.Entities) != 1 || !body.Entities[0].Collected {
		t.Errorf("entities %+v", body.Entities)
	}
}

// Counting reads the whole records table, so it is asked for on its own and
// the answer is reused: a page that is reloaded twice must not scan twice.
func TestCountsAreReadOnceAndReused(t *testing.T) {
	a, signer := newTestAPI(t)
	counting := &countingCollection{fakeCollection: fakeCollection{counts: map[string]int64{"invoice": 7}}}
	a.collection = counting

	for range 3 {
		rec := httptest.NewRecorder()
		routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodGet, "/api/console/counts", "", "*"))
		if rec.Code != http.StatusOK {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		var body map[string]int64
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if body["invoice"] != 7 {
			t.Fatalf("counts %v", body)
		}
	}
	if counting.calls != 1 {
		t.Errorf("counted %d times, want 1", counting.calls)
	}
}

type countingCollection struct {
	fakeCollection
	calls int
}

func (c *countingCollection) Counts(ctx context.Context, source string) (map[string]int64, error) {
	c.calls++
	return c.fakeCollection.Counts(ctx, source)
}

// A name outside the shared vocabulary would be collected into rows nothing
// downstream reads. Refusing at the door is the difference between an error
// now and an empty table tomorrow.
func TestRunRequestRefusesAnEntityOutsideTheVocabulary(t *testing.T) {
	a, signer := newTestAPI(t)
	collection := &fakeCollection{}
	a.collection = collection

	rec := httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodPost, "/api/console/runs", `{"entities":["invoices"]}`, "*"))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if len(collection.queued) != 0 {
		t.Errorf("queued %+v", collection.queued)
	}
}

func TestRunRequestRecordsWhoAskedForIt(t *testing.T) {
	a, signer := newTestAPI(t)
	collection := &fakeCollection{}
	a.collection = collection

	rec := httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodPost, "/api/console/runs", `{"entities":["invoice","ledger.hd"],"full":true}`, "*"))
	if rec.Code != http.StatusCreated {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if len(collection.queued) != 1 {
		t.Fatalf("queued %+v", collection.queued)
	}
	queued := collection.queued[0]
	// The requester comes from the session, never from the body.
	if queued.RequestedBy != "root" || !queued.Full || len(queued.Entities) != 2 {
		t.Errorf("queued %+v", queued)
	}
}

func TestRunRequestReportsOneAlreadyQueued(t *testing.T) {
	a, signer := newTestAPI(t)
	a.collection = &fakeCollection{err: fmt.Errorf("%w as #7", console.ErrAlreadyQueued)}

	rec := httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodPost, "/api/console/runs", `{"entities":["invoice"]}`, "*"))
	if rec.Code != http.StatusConflict {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}

type fakeAccounts struct {
	users   []auth.User
	written []auth.User
	secrets []string
	removed []string
	err     error
}

func (f *fakeAccounts) List(ctx context.Context) ([]auth.User, error) { return f.users, f.err }

func (f *fakeAccounts) Get(ctx context.Context, id string) (auth.User, bool, error) {
	if f.err != nil {
		return auth.User{}, false, f.err
	}
	for _, u := range f.users {
		if u.ID == id {
			return u, true, nil
		}
	}
	return auth.User{}, false, nil
}

func (f *fakeAccounts) Put(ctx context.Context, id, scope, role, password string) error {
	if f.err != nil {
		return f.err
	}
	if role != auth.RoleAdmin && role != auth.RoleReader {
		return fmt.Errorf("role %q is not admin or reader", role)
	}
	f.written = append(f.written, auth.User{ID: id, BranchScope: scope})
	f.secrets = append(f.secrets, password)
	// An account that was written is an account that exists: the store this
	// stands in for would list it, and a test of what happens once one exists
	// would otherwise be testing a fake that forgot.
	f.users = append(f.users, auth.User{ID: id, BranchScope: scope})
	return nil
}

func (f *fakeAccounts) Remove(ctx context.Context, id string) (bool, error) {
	if f.err != nil {
		return false, f.err
	}
	f.removed = append(f.removed, id)
	for _, u := range f.users {
		if u.ID == id {
			return true, nil
		}
	}
	return false, nil
}

func TestAccountsRefuseASessionThatIsNotAnAdministrator(t *testing.T) {
	a, signer := newTestAPI(t)
	// The account exists and sees one branch: what is refused here is the
	// scope, not the account, and the two answers are different.
	a.accounts = &fakeAccounts{users: []auth.User{{ID: "root", BranchScope: "B01"}}}

	for _, tc := range []struct{ method, path, body string }{
		{http.MethodGet, "/api/console/accounts", ""},
		{http.MethodPut, "/api/console/accounts/newcomer", `{"scope":"B01"}`},
		{http.MethodDelete, "/api/console/accounts/newcomer", ""},
	} {
		rec := httptest.NewRecorder()
		routes(a).ServeHTTP(rec, adminRequest(t, signer, tc.method, tc.path, tc.body, "B01"))
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s %s: %d %s", tc.method, tc.path, rec.Code, rec.Body)
		}
	}
}

// A generated password exists in readable form exactly once, in the response
// that made it. One supplied by the operator is not echoed at all.
func TestAnAccountIsCreatedWithAPasswordShownOnce(t *testing.T) {
	a, signer := newTestAPI(t)
	store := &fakeAccounts{users: []auth.User{{ID: "root", BranchScope: "*", Role: auth.RoleAdmin}}}
	a.accounts = store

	rec := httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodPut, "/api/console/accounts/newcomer", `{"scope":"B01,B02","role":"reader"}`, "*"))
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var made struct {
		User     string `json:"user"`
		Scope    string `json:"scope"`
		Role     string `json:"role"`
		Password string `json:"password"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &made); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if made.User != "newcomer" || made.Scope != "B01,B02" || made.Role != "reader" || made.Password == "" {
		t.Fatalf("made %+v", made)
	}
	if len(store.secrets) != 1 || store.secrets[0] != made.Password {
		t.Fatalf("stored %d passwords, and the one shown is not the one stored", len(store.secrets))
	}

	rec = httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodPut, "/api/console/accounts/newcomer", `{"scope":"B01","role":"reader","password":"a-password-of-their-own"}`, "*"))
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), "password") {
		t.Errorf("a supplied password came back: %s", rec.Body)
	}
	if store.secrets[1] != "a-password-of-their-own" {
		t.Errorf("stored %q", store.secrets[1])
	}
}

// Locking every administrator out is undone with a shell on the host, and the
// person who did it is looking at a browser.
func TestTheLastAdministratorCannotBeRemovedOrDemoted(t *testing.T) {
	a, signer := newTestAPI(t)
	store := &fakeAccounts{users: []auth.User{{ID: "root", BranchScope: "*", Role: auth.RoleAdmin}, {ID: "reader", BranchScope: "B01", Role: auth.RoleReader}}}
	a.accounts = store

	// Itself, even with another administrator, is refused: the page would go
	// blank under the person using it.
	rec := httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodDelete, "/api/console/accounts/root", "", "*"))
	if rec.Code != http.StatusConflict {
		t.Errorf("removing itself: %d %s", rec.Code, rec.Body)
	}

	// And the last administrator, whoever asks.
	rec = httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodPut, "/api/console/accounts/root", `{"scope":"*","role":"reader"}`, "*"))
	if rec.Code != http.StatusConflict {
		t.Errorf("demoting the last administrator: %d %s", rec.Code, rec.Body)
	}
	if len(store.written) != 0 || len(store.removed) != 0 {
		t.Errorf("the store was touched: %+v %v", store.written, store.removed)
	}

	// Its scope is another matter: the last administrator may be confined
	// to one unit and still administer.
	rec = httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodPut, "/api/console/accounts/root", `{"scope":"B01","role":"admin"}`, "*"))
	if rec.Code != http.StatusOK {
		t.Errorf("narrowing the last administrator's scope: %d %s", rec.Code, rec.Body)
	}

	// With a second administrator, both are allowed.
	store.users = append(store.users, auth.User{ID: "other", BranchScope: "*", Role: auth.RoleAdmin})
	rec = httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodPut, "/api/console/accounts/root", `{"scope":"*","role":"reader"}`, "*"))
	if rec.Code != http.StatusOK {
		t.Errorf("demoting with a second administrator: %d %s", rec.Code, rec.Body)
	}
	rec = httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodDelete, "/api/console/accounts/other", "", "*"))
	if rec.Code != http.StatusNoContent {
		t.Errorf("removing another administrator: %d %s", rec.Code, rec.Body)
	}
}

func TestRemovingAnAccountThatIsNotThereSaysSo(t *testing.T) {
	a, signer := newTestAPI(t)
	a.accounts = &fakeAccounts{users: []auth.User{{ID: "root", BranchScope: "*", Role: auth.RoleAdmin}}}

	rec := httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodDelete, "/api/console/accounts/ghost", "", "*"))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}

// A session is a signed cookie, so on its own it outlives whatever is done to
// the account behind it. Removing an account has to close the door on the
// next request, not twelve hours later, because the way back was a shell on
// the host.
func TestARemovedAccountLosesItsSessionAtOnce(t *testing.T) {
	a, signer := newTestAPI(t)
	store := &fakeAccounts{users: []auth.User{{ID: "root", BranchScope: "*", Role: auth.RoleAdmin}}}
	a.accounts = store
	a.collection = &fakeCollection{}
	withSource(a, "acme")

	rec := httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodGet, "/api/console/activity", "", "*"))
	if rec.Code != http.StatusOK {
		t.Fatalf("while the account exists: %d %s", rec.Code, rec.Body)
	}

	store.users = nil

	rec = httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodGet, "/api/console/activity", "", "*"))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("the same cookie still works: %d %s", rec.Code, rec.Body)
	}
}

// A password is changed to end whoever holds the old one. The cookie is
// signed, not stored, so the only way to tell a session from before the change
// is the moment it was issued, which the cookie now carries.
func TestAPasswordChangeEndsSessionsIssuedBeforeIt(t *testing.T) {
	a, signer := newTestAPI(t)
	changedAt := time.Now()
	a.accounts = &fakeAccounts{users: []auth.User{{ID: "root", BranchScope: "*", Role: auth.RoleAdmin, UpdatedAt: changedAt}}}
	a.collection = &fakeCollection{}
	withSource(a, "acme")

	for _, tc := range []struct {
		name     string
		issuedAt time.Time
		want     int
	}{
		{"issued before the change", changedAt.Add(-time.Hour), http.StatusUnauthorized},
		{"issued in the same second", changedAt, http.StatusOK},
		{"issued after the change", changedAt.Add(time.Minute), http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			value, err := signer.Issue(auth.Session{
				UserID: "root", BranchScope: "*", Role: auth.RoleAdmin, ExpiresAt: changedAt.Add(time.Hour), IssuedAt: tc.issuedAt,
			})
			if err != nil {
				t.Fatalf("Issue: %v", err)
			}
			req := httptest.NewRequest(http.MethodGet, "/api/console/activity", nil)
			req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: value})
			rec := httptest.NewRecorder()
			routes(a).ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Fatalf("%d %s, want %d", rec.Code, rec.Body, tc.want)
			}
		})
	}
}

// Narrowing an account is the same promise in the other direction: the scope
// a query is filtered by, and the role a page is opened with, are the ones
// stored now, not the ones signed into a cookie this morning.
func TestANarrowedAccountSeesLessOnItsNextRequest(t *testing.T) {
	a, signer := newTestAPI(t)
	a.accounts = &fakeAccounts{users: []auth.User{{ID: "root", BranchScope: "B01", Role: auth.RoleReader}}}

	// The console is the administrator's page, and this session is no longer
	// one however it was signed.
	rec := httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodGet, "/api/console/accounts", "", "*"))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("a cookie signed for every unit still administers: %d %s", rec.Code, rec.Body)
	}

	// And the token the browser queries with carries the stored scope, so the
	// semantic layer filters by it too.
	rec = httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodPost, "/api/token", "", "*"))
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var issued struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &issued); err != nil {
		t.Fatalf("decode: %v", err)
	}
	claims := tokenClaims(t, issued.Token)
	if claims.BranchScope != "B01" {
		t.Errorf("token scope %q, want the account's own", claims.BranchScope)
	}
}

// What an account may do and what it may see are two things. An account that
// sees every unit is not thereby an administrator, and an administrator
// confined to one unit still is — with figures of that unit alone.
func TestTheRoleAndNotTheScopeOpensTheConsole(t *testing.T) {
	a, signer := newTestAPI(t)
	store := &fakeAccounts{users: []auth.User{{ID: "root", BranchScope: "*", Role: auth.RoleReader}}}
	a.accounts = store

	rec := httptest.NewRecorder()
	routes(a).ServeHTTP(rec, roleRequest(t, signer, http.MethodGet, "/api/console/accounts", "", "*", auth.RoleReader))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("a reader of every unit administers: %d %s", rec.Code, rec.Body)
	}

	store.users = []auth.User{{ID: "root", BranchScope: "B01", Role: auth.RoleAdmin}}
	rec = httptest.NewRecorder()
	routes(a).ServeHTTP(rec, roleRequest(t, signer, http.MethodGet, "/api/console/accounts", "", "B01", auth.RoleAdmin))
	if rec.Code != http.StatusOK {
		t.Fatalf("an administrator of one unit is refused: %d %s", rec.Code, rec.Body)
	}

	rec = httptest.NewRecorder()
	routes(a).ServeHTTP(rec, roleRequest(t, signer, http.MethodPost, "/api/token", "", "B01", auth.RoleAdmin))
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var issued struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &issued); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if claims := tokenClaims(t, issued.Token); claims.BranchScope != "B01" {
		t.Errorf("an administrator's token carries scope %q, want its own unit", claims.BranchScope)
	}

	// A role the store does not know is refused before anything is written.
	rec = httptest.NewRecorder()
	routes(a).ServeHTTP(rec, roleRequest(t, signer, http.MethodPut, "/api/console/accounts/x", `{"scope":"B01","role":"owner"}`, "B01", auth.RoleAdmin))
	if rec.Code == http.StatusOK {
		t.Fatalf("an unknown role was accepted: %d %s", rec.Code, rec.Body)
	}
}
