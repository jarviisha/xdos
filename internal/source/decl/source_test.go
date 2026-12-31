package decl

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"xdos/internal/source"
)

// serve stands in for the external system. It records what was asked so a
// test can assert on the walk itself, not only on what came back.
type serve struct {
	t       *testing.T
	asked   []string
	handler func(r *http.Request) string
}

func (s *serve) start() *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		s.asked = append(s.asked, fmt.Sprintf("%s?%s", r.URL.Path, q.Encode()))
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, s.handler(r))
	}))
	s.t.Cleanup(srv.Close)
	return srv
}

// build makes a source out of a configuration written inline, with the base
// url pointed at the test server and today's date pinned.
func build(t *testing.T, body, baseURL string, today time.Time) *Source {
	t.Helper()
	cfg, err := Parse([]byte(body))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	cfg.BaseURL = baseURL
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	src, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	src.now = func() time.Time { return today }
	return src
}

// drain walks an entity to the end, the way the framework does.
func drain(t *testing.T, s *Source, entity source.Entity) []source.Record {
	t.Helper()
	var all []source.Record
	cursor := ""
	for step := 0; ; step++ {
		if step > 50 {
			t.Fatal("the walk never ended")
		}
		page, err := s.Fetch(context.Background(), source.FetchRequest{Entity: entity, Cursor: cursor})
		if err != nil {
			t.Fatalf("Fetch: %v", err)
		}
		all = append(all, page.Records...)
		if page.Cursor == "" {
			return all
		}
		if page.Cursor == cursor {
			t.Fatalf("cursor did not advance: %s", cursor)
		}
		cursor = page.Cursor
	}
}

const windowedInvoice = `
name: t
kind: rest
base_url: https://replaced.example
auth:
  kind: header
  header: X-API-KEY
  value: k
entities:
  invoice:
    path: /api/ar-invoices
    query:
      docType: HD
    records_path: data
    id_field: record_id
    pagination:
      kind: page
      page_param: pageIndex
      size_param: pageSize
      first_page: 1
      size: 2
      total_pages_path: totalPages
    window:
      start_param: startTime
      end_param: endTime
      format: dd-MM-yyyy
      chunk: 1month
      not_before: 2026-01-01
`

func TestWindowWalkCoversEveryMonthAndStops(t *testing.T) {
	// January has two pages, February and March one each.
	pages := map[string][]string{
		"01-01-2026": {
			`{"totalPages":2,"data":[{"record_id":"a","n":1},{"record_id":"b","n":2}]}`,
			`{"totalPages":2,"data":[{"record_id":"c","n":3}]}`,
		},
		"01-02-2026": {`{"totalPages":1,"data":[{"record_id":"d","n":4}]}`},
		"01-03-2026": {`{"totalPages":1,"data":[{"record_id":"e","n":5}]}`},
	}
	s := &serve{t: t}
	s.handler = func(r *http.Request) string {
		q := r.URL.Query()
		body, ok := pages[q.Get("startTime")]
		if !ok {
			t.Errorf("asked for a window nobody has: %s", q.Get("startTime"))
			return `{"totalPages":0,"data":[]}`
		}
		page := 1
		fmt.Sscanf(q.Get("pageIndex"), "%d", &page)
		return body[page-1]
	}
	srv := s.start()

	src := build(t, windowedInvoice, srv.URL, time.Date(2026, 3, 15, 0, 0, 0, 0, time.UTC))
	records := drain(t, src, source.Invoice)

	if len(records) != 5 {
		t.Fatalf("collected %d records, want 5", len(records))
	}
	want := []string{
		"/api/ar-invoices?docType=HD&endTime=31-01-2026&pageIndex=1&pageSize=2&startTime=01-01-2026",
		"/api/ar-invoices?docType=HD&endTime=31-01-2026&pageIndex=2&pageSize=2&startTime=01-01-2026",
		"/api/ar-invoices?docType=HD&endTime=28-02-2026&pageIndex=1&pageSize=2&startTime=01-02-2026",
		"/api/ar-invoices?docType=HD&endTime=31-03-2026&pageIndex=1&pageSize=2&startTime=01-03-2026",
	}
	if len(s.asked) != len(want) {
		t.Fatalf("made %d requests, want %d:\n%s", len(s.asked), len(want), strings.Join(s.asked, "\n"))
	}
	for i := range want {
		// Query encoding sorts keys; compare on the parts that matter.
		for _, part := range strings.Split(strings.SplitN(want[i], "?", 2)[1], "&") {
			if !strings.Contains(s.asked[i], part) {
				t.Errorf("request %d is %s, missing %s", i, s.asked[i], part)
			}
		}
	}
	// February ends on the 28th, not on the 31st of a month that has 30 days:
	// the step is a calendar month, not thirty days.
	if !strings.Contains(s.asked[2], "endTime=28-02-2026") {
		t.Errorf("february did not end on the 28th: %s", s.asked[2])
	}
}

func TestReportRowIsIdentifiedByItsWindow(t *testing.T) {
	// A report answers for a span with the same rows every time, differing
	// only in the figures, and the span is nowhere in the payload. With the
	// window in the identity each month's figures are their own record; with
	// the row's key alone they would overwrite each other.
	s := &serve{t: t}
	s.handler = func(r *http.Request) string {
		return `{"totalPages":1,"data":[{"record_id":"item-1","closing":"` + r.URL.Query().Get("startTime")[3:5] + `"}]}`
	}
	srv := s.start()
	body := strings.Replace(windowedInvoice, "id_field: record_id", "id_field: [record_id, \"@window\"]", 1)

	src := build(t, body, srv.URL, time.Date(2026, 3, 15, 0, 0, 0, 0, time.UTC))
	records := drain(t, src, source.Invoice)

	want := []string{"item-1|2026-01-01", "item-1|2026-02-01", "item-1|2026-03-01"}
	if len(records) != len(want) {
		t.Fatalf("collected %d records, want %d", len(records), len(want))
	}
	for i, r := range records {
		if r.ExternalID != want[i] {
			t.Errorf("record %d is %q, want %q", i, r.ExternalID, want[i])
		}
	}
}

func TestEveryRunStartsTheWindowAgain(t *testing.T) {
	// The source cannot say what changed, so a finished walk leaves an empty
	// cursor and the next run reads the whole span again. This is the
	// mechanism, not an accident of it.
	s := &serve{t: t}
	s.handler = func(r *http.Request) string { return `{"totalPages":1,"data":[{"record_id":"a"}]}` }
	srv := s.start()

	src := build(t, windowedInvoice, srv.URL, time.Date(2026, 2, 10, 0, 0, 0, 0, time.UTC))
	first := drain(t, src, source.Invoice)
	asked := len(s.asked)
	second := drain(t, src, source.Invoice)

	if len(first) != len(second) || len(second) == 0 {
		t.Fatalf("second pass collected %d records, first collected %d", len(second), len(first))
	}
	if len(s.asked) != asked*2 {
		t.Errorf("second pass made %d requests, first made %d", len(s.asked)-asked, asked)
	}
	if !strings.Contains(s.asked[asked], "startTime=01-01-2026") {
		t.Errorf("second pass did not start at the beginning: %s", s.asked[asked])
	}
}

func TestPayloadIsKeptExactlyAsItArrived(t *testing.T) {
	// Byte-for-byte, because a hash of these bytes is what tells a changed
	// record from a repeated one. Re-encoding would rewrite every row the
	// first time this code's formatting changed.
	const record = `{"record_id":"  a  ","item_name":"Hµng","nested":{"b":1},"n":1.50}`
	s := &serve{t: t}
	s.handler = func(r *http.Request) string { return `{"totalPages":1,"data":[` + record + `]}` }
	srv := s.start()

	src := build(t, windowedInvoice, srv.URL, time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC))
	records := drain(t, src, source.Invoice)

	if len(records) != 1 {
		t.Fatalf("collected %d records, want 1", len(records))
	}
	if string(records[0].Payload) != record {
		t.Errorf("payload was rewritten:\n got %s\nwant %s", records[0].Payload, record)
	}
	// The key is trimmed even though the payload is not: padding is how the
	// system stores a value, not part of its identity.
	if records[0].ExternalID != "a" {
		t.Errorf("external id = %q, want %q", records[0].ExternalID, "a")
	}
}

func TestShortPageEndsTheWindowWhateverTheEnvelopeClaims(t *testing.T) {
	s := &serve{t: t}
	s.handler = func(r *http.Request) string {
		// The envelope says there are nine pages; the page holds one record
		// where two fit. The page that came back wins.
		return `{"totalPages":9,"data":[{"record_id":"a"}]}`
	}
	srv := s.start()

	src := build(t, windowedInvoice, srv.URL, time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC))
	records := drain(t, src, source.Invoice)
	if len(records) != 1 || len(s.asked) != 1 {
		t.Errorf("collected %d records in %d requests, want 1 in 1", len(records), len(s.asked))
	}
}

const catalogue = `
name: t
kind: rest
base_url: https://replaced.example
entities:
  customer:
    path: /api/Customers
    records_path: result.items
    id_field: id
    full: true
    pagination:
      kind: offset
      offset_param: skip
      size_param: take
      size: 2
      total_path: result.total
`

func TestOffsetWalkCountsRecordsNotPages(t *testing.T) {
	s := &serve{t: t}
	s.handler = func(r *http.Request) string {
		switch r.URL.Query().Get("skip") {
		case "0":
			return `{"result":{"total":3,"items":[{"id":1},{"id":2}]}}`
		case "2":
			return `{"result":{"total":3,"items":[{"id":3}]}}`
		}
		t.Errorf("asked for an offset nobody has: %s", r.URL.Query().Get("skip"))
		return `{"result":{"total":3,"items":[]}}`
	}
	srv := s.start()

	src := build(t, catalogue, srv.URL, time.Now())
	records := drain(t, src, source.Customer)
	if len(records) != 3 {
		t.Fatalf("collected %d records, want 3", len(records))
	}
	// Numeric identifiers are accepted: an id is an id whether it was
	// written with quotes or without.
	if records[0].ExternalID != "1" {
		t.Errorf("external id = %q, want %q", records[0].ExternalID, "1")
	}
	if len(s.asked) != 2 {
		t.Errorf("made %d requests, want 2: %v", len(s.asked), s.asked)
	}
}

const cursored = `
name: t
kind: rest
base_url: https://replaced.example
entities:
  item:
    path: /items
    records_path: data
    id_field: id
    full: true
    pagination:
      kind: cursor
      param: cursor
      next_path: meta.next
`

func TestCursorWalkFollowsTheSystemsOwnToken(t *testing.T) {
	s := &serve{t: t}
	s.handler = func(r *http.Request) string {
		switch r.URL.Query().Get("cursor") {
		case "":
			return `{"meta":{"next":"aWQ9Mg"},"data":[{"id":"x"}]}`
		case "aWQ9Mg":
			return `{"meta":{},"data":[{"id":"y"}]}`
		}
		t.Errorf("asked with a token nobody issued: %s", r.URL.Query().Get("cursor"))
		return `{"data":[]}`
	}
	srv := s.start()

	src := build(t, cursored, srv.URL, time.Now())
	records := drain(t, src, source.Item)
	if len(records) != 2 {
		t.Fatalf("collected %d records, want 2", len(records))
	}
}

func TestRecordsPathThatIsNotThereIsNamed(t *testing.T) {
	s := &serve{t: t}
	s.handler = func(r *http.Request) string { return `{"rows":[{"id":"a"}]}` }
	srv := s.start()

	src := build(t, catalogue, srv.URL, time.Now())
	_, err := src.Fetch(context.Background(), source.FetchRequest{Entity: source.Customer})
	if err == nil {
		t.Fatal("a response with no records at the configured path was accepted")
	}
	if !strings.Contains(err.Error(), "result") {
		t.Errorf("error does not name the path that failed: %v", err)
	}
}

func TestRecordWithNoIdentityIsRefused(t *testing.T) {
	s := &serve{t: t}
	s.handler = func(r *http.Request) string { return `{"result":{"total":1,"items":[{"name":"x"}]}}` }
	srv := s.start()

	src := build(t, catalogue, srv.URL, time.Now())
	_, err := src.Fetch(context.Background(), source.FetchRequest{Entity: source.Customer})
	if err == nil {
		t.Fatal("a record with no external id was accepted; downstream it would multiply rows")
	}
}

// ledgerView is the shape of a system that has no single identifying field:
// an identity column that repeats, and one row per posting of a line.
const ledgerView = `
name: t
kind: rest
base_url: https://replaced.example
auth:
  kind: header
  header: X-API-KEY
  value: k
entities:
  invoice:
    path: /api/journal-entries
    records_path: data
    id_field: [doc, line, slot]
    pagination:
      kind: page
      page_param: pageIndex
      size_param: pageSize
      first_page: 1
      size: 2
      total_pages_path: totalPages
    window:
      start_param: startTime
      end_param: endTime
      format: dd-MM-yyyy
      chunk: 1month
      not_before: 2026-01-01
`

func TestCompositeIdentityIsJoinedFromEveryPart(t *testing.T) {
	s := &serve{t: t}
	s.handler = func(r *http.Request) string {
		// Two postings of one line: same row_no, same doc and line,
		// different slot. Keyed on anything less than all three they are
		// one record and the second overwrites the first.
		return `{"totalPages":1,"data":[
			{"row_no":7,"doc":"1000000001","line":"001 ","slot":"1N","account":"632"},
			{"row_no":7,"doc":"1000000001","line":"001 ","slot":"2N","account":"131"}]}`
	}
	srv := s.start()

	src := build(t, ledgerView, srv.URL, time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC))
	page, err := src.Fetch(context.Background(), source.FetchRequest{Entity: source.Invoice})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	got := []string{}
	for _, r := range page.Records {
		got = append(got, r.ExternalID)
	}
	want := "1000000001|001|1N,1000000001|001|2N"
	if strings.Join(got, ",") != want {
		t.Errorf("external ids = %v, want %s", got, want)
	}
}

func TestCompositeIdentityWithAMissingPartIsRefused(t *testing.T) {
	for name, body := range map[string]string{
		"blank slot":        `{"totalPages":1,"data":[{"doc":"1","line":"001","slot":"  "}]}`,
		"absent slot":       `{"totalPages":1,"data":[{"doc":"1","line":"001"}]}`,
		"separator in part": `{"totalPages":1,"data":[{"doc":"1|001","line":"1N","slot":"x"}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			s := &serve{t: t}
			s.handler = func(r *http.Request) string { return body }
			srv := s.start()
			src := build(t, ledgerView, srv.URL, time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC))
			_, err := src.Fetch(context.Background(), source.FetchRequest{Entity: source.Invoice})
			if err == nil {
				t.Fatal("a record with a partial identity was accepted; downstream it would overwrite its neighbours")
			}
		})
	}
}

func TestCompositeKeyConformance(t *testing.T) {
	s := &serve{t: t}
	s.handler = func(r *http.Request) string {
		q := r.URL.Query()
		month := strings.SplitN(q.Get("startTime"), "-", 2)[1]
		page := q.Get("pageIndex")
		// The same document sequence on both rows; only the slot differs.
		return fmt.Sprintf(`{"totalPages":2,"data":[
			{"doc":"%s-%s","line":"001","slot":"1N"},
			{"doc":"%s-%s","line":"001","slot":"2N"}]}`, month, page, month, page)
	}
	srv := s.start()

	src := build(t, ledgerView, srv.URL, time.Date(2026, 2, 10, 0, 0, 0, 0, time.UTC))
	source.TestConformance(t, src)
}

func TestUnknownEntityIsRefused(t *testing.T) {
	src := build(t, catalogue, "https://erp.example", time.Now())
	_, err := src.Fetch(context.Background(), source.FetchRequest{Entity: source.Invoice})
	if err == nil {
		t.Fatal("fetched an entity the configuration does not describe")
	}
}

func TestDescribedButUnbuiltAuthFailsAtConstruction(t *testing.T) {
	cfg, err := Parse([]byte(`
name: t
kind: rest
base_url: https://erp.example
auth:
  kind: oauth2_client_credentials
  token_url: https://id.example/token
  client_id: a
  client_secret: b
  token_path: access_token
entities:
  item:
    path: /items
    records_path: data
    id_field: id
    full: true
    pagination:
      kind: none
`))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("the configuration itself is valid: %v", err)
	}
	if _, err := New(cfg); err == nil {
		t.Fatal("built a source whose credential nothing knows how to send")
	}
}

func TestUnresolvedReferenceNeverReachesTheWire(t *testing.T) {
	cfg, err := Parse([]byte("name: t\nkind: rest\nbase_url: ${NOT_SET}\nentities:\n  item:\n    path: /i\n    records_path: d\n    id_field: id\n    full: true\n    pagination:\n      kind: none\n"))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if _, err := New(cfg); err == nil {
		t.Fatal("built a source that would request ${NOT_SET}")
	}
}

func TestAuthorizerSendsWhatWasDeclared(t *testing.T) {
	var got http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Clone()
		fmt.Fprint(w, `{"data":[{"id":"a"}]}`)
	}))
	t.Cleanup(srv.Close)

	src := build(t, strings.Replace(cursored, "    pagination:\n      kind: cursor\n      param: cursor\n      next_path: meta.next\n",
		"    pagination:\n      kind: none\n", 1)+"auth:\n  kind: header\n  header: X-API-KEY\n  value: shhh\n", srv.URL, time.Now())
	if _, err := src.Fetch(context.Background(), source.FetchRequest{Entity: source.Item}); err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if got.Get("X-API-KEY") != "shhh" {
		t.Errorf("credential not sent: %v", got)
	}
}

func TestStoredCursorThatCannotBeReadStopsTheWalk(t *testing.T) {
	src := build(t, catalogue, "https://erp.example", time.Now())
	_, err := src.Fetch(context.Background(), source.FetchRequest{Entity: source.Customer, Cursor: "not json"})
	if err == nil {
		t.Fatal("an unreadable cursor was ignored, which would silently restart the walk")
	}
}

// The interpreter is a Source like any other, so it runs the same suite every
// hand-written implementation runs. The suite is where the four mistakes that
// corrupt data silently are caught, and nothing about being configured rather
// than coded exempts it from them.
func TestConformance(t *testing.T) {
	s := &serve{t: t}
	s.handler = func(r *http.Request) string {
		q := r.URL.Query()
		// Distinct ids per window and page: a source that repeated ids across
		// pages would be the failure the suite exists to catch.
		month := strings.SplitN(q.Get("startTime"), "-", 2)[1]
		page := q.Get("pageIndex")
		return fmt.Sprintf(`{"totalPages":2,"data":[{"record_id":"%s-%s-a"},{"record_id":"%s-%s-b"}]}`,
			month, page, month, page)
	}
	srv := s.start()

	src := build(t, windowedInvoice, srv.URL, time.Date(2026, 2, 10, 0, 0, 0, 0, time.UTC))
	source.TestConformance(t, src)
}

func TestConformsToTheContract(t *testing.T) {
	src := build(t, windowedInvoice, "https://erp.example", time.Now())
	var _ source.Source = src
	if src.Name() != "t" {
		t.Errorf("Name() = %q", src.Name())
	}
	if got := src.Entities(); len(got) != 1 || got[0] != source.Invoice {
		t.Errorf("Entities() = %v", got)
	}
	// The payload must serialise identically between runs or every row is
	// rewritten on every pass; json.RawMessage keeps the original bytes.
	var raw json.RawMessage = []byte(`{"b":1,"a":2}`)
	if string(raw) != `{"b":1,"a":2}` {
		t.Error("raw json did not survive")
	}
}
