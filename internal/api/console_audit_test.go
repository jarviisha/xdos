package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"xdos/internal/auth"
)

type fakeAudit struct {
	mu     sync.Mutex
	events []auth.Event
	err    error
}

func (f *fakeAudit) Record(_ context.Context, event auth.Event) {
	f.mu.Lock()
	defer f.mu.Unlock()
	event.ID = int64(len(f.events) + 1)
	f.events = append(f.events, event)
}

func (f *fakeAudit) Recent(_ context.Context, limit int, before int64, action string) ([]auth.Event, error) {
	if f.err != nil {
		return nil, f.err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []auth.Event
	for i := len(f.events) - 1; i >= 0 && len(out) < limit; i-- {
		event := f.events[i]
		if before > 0 && event.ID >= before {
			continue
		}
		if action != "" && event.Action != action {
			continue
		}
		out = append(out, event)
	}
	return out, nil
}

func (f *fakeAudit) recorded() []auth.Event {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]auth.Event(nil), f.events...)
}

func signIn(a *server, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(body))
	req.Header.Set("X-Forwarded-For", "203.0.113.7, 10.0.0.1")
	routes(a).ServeHTTP(rec, req)
	return rec
}

// Hashing a password is deliberately slow, which bounds guessing to a few a
// second. What that leaves is the patient version, run overnight against one
// name, and this is what stops it.
func TestEnoughWrongPasswordsMakeTheNameWait(t *testing.T) {
	a, _ := newTestAPI(t)
	a.users = &fakeCredentials{err: auth.ErrInvalidCredentials}
	a.attempts = auth.NewAttempts()
	log := &fakeAudit{}
	a.audit = log

	var last *httptest.ResponseRecorder
	for i := 0; i < 6; i++ {
		last = signIn(a, `{"user":"root","password":"not it"}`)
	}
	if last.Code != http.StatusTooManyRequests {
		t.Fatalf("the sixth attempt was still answered with %d %s", last.Code, last.Body)
	}
	if last.Header().Get("Retry-After") == "" {
		t.Errorf("no Retry-After on a refusal that is a wait")
	}

	// Another name is unaffected: what is locked is the one being guessed.
	a.users = &fakeCredentials{user: auth.User{ID: "alice", BranchScope: "BM", Role: auth.RoleReader}}
	if rec := signIn(a, `{"user":"alice","password":"correct"}`); rec.Code != http.StatusOK {
		t.Fatalf("a different account cannot sign in: %d %s", rec.Code, rec.Body)
	}

	var refused, locked, in int
	for _, event := range log.recorded() {
		switch event.Action {
		case auth.ActionSignInRefused:
			refused++
			if event.Address != "203.0.113.7" {
				t.Errorf("address %q, want what the edge reported first", event.Address)
			}
		case auth.ActionSignInLocked:
			locked++
		case auth.ActionSignIn:
			in++
		}
	}
	if refused != 5 || in != 1 {
		t.Errorf("recorded %d refusals and %d sign-ins", refused, in)
	}
	// The lock is recorded where it is imposed, once, rather than on every
	// attempt turned away afterwards.
	if locked != 1 {
		t.Errorf("recorded the lock %d times", locked)
	}
}

// The log is read by whoever can already read the console, and by nobody
// else: it says who signed in from where.
func TestTheLogIsAnAdministratorsPage(t *testing.T) {
	a, signer := newTestAPI(t)
	a.accounts = &fakeAccounts{users: []auth.User{{ID: "root", BranchScope: "B01"}}}
	a.audit = &fakeAudit{}

	rec := httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodGet, "/api/console/audit", "", "B01"))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}

// What the console changes leaves a trace with a name on it, including the
// changes that keep no version of their own.
func TestAChangeIsRecordedWithWhoMadeIt(t *testing.T) {
	a, signer := newTestAPI(t)
	log := &fakeAudit{}
	a.audit = log
	a.accounts = &fakeAccounts{users: []auth.User{{ID: "root", BranchScope: "*", Role: auth.RoleAdmin}}}
	a.collection = &fakeCollection{}
	withSource(a, "acme")

	rec := httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodPost, "/api/console/runs", `{"entities":["invoice"]}`, "*"))
	if rec.Code != http.StatusCreated {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}

	events := log.recorded()
	if len(events) != 1 || events[0].Action != auth.ActionRunRequest || events[0].Actor != "root" {
		t.Fatalf("recorded %+v", events)
	}
	if events[0].Target != "invoice" {
		t.Errorf("target %q", events[0].Target)
	}

	rec = httptest.NewRecorder()
	routes(a).ServeHTTP(rec, adminRequest(t, signer, http.MethodGet, "/api/console/audit?action="+auth.ActionRunRequest, "", "*"))
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var read struct {
		Events  []auth.Event `json:"events"`
		Actions []string     `json:"actions"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &read); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(read.Events) != 1 || read.Events[0].Actor != "root" {
		t.Fatalf("read back %+v", read.Events)
	}
	// The page draws its filter from what this build can record, so the two
	// cannot drift apart.
	if len(read.Actions) == 0 {
		t.Errorf("the log says nothing about what it may hold")
	}
}
