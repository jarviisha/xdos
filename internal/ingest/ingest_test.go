package ingest

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"xdos/internal/db"
	"xdos/internal/source"
)

// These exercise the guarantees that only exist in the database: that a
// repeated payload refreshes rather than duplicates, that a failed run leaves
// a usable position behind, and that a document returning to an earlier state
// is still the current one. None of them can be checked without a server.
func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("XDOS_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set XDOS_TEST_DATABASE_URL to run storage tests")
	}
	ctx := context.Background()
	pool, err := db.Open(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(pool.Close)
	if err := db.ApplySchema(ctx, pool); err != nil {
		t.Fatalf("schema: %v", err)
	}
	if _, err := pool.Exec(ctx, `truncate raw.records, raw.sync_state, raw.sync_log`); err != nil {
		t.Fatalf("reset: %v", err)
	}
	return pool
}

// scriptedSource replays a fixed sequence of pages and records what it was
// asked for.
type scriptedSource struct {
	pages    []source.FetchPage
	errs     []error
	requests []source.FetchRequest
	calls    int
}

func (s *scriptedSource) Name() string              { return "scripted" }
func (s *scriptedSource) Entities() []source.Entity { return []source.Entity{source.Invoice} }

func (s *scriptedSource) Fetch(ctx context.Context, req source.FetchRequest) (source.FetchPage, error) {
	s.requests = append(s.requests, req)
	i := s.calls
	s.calls++
	if i < len(s.errs) && s.errs[i] != nil {
		return source.FetchPage{}, s.errs[i]
	}
	if i >= len(s.pages) {
		return source.FetchPage{}, errors.New("script exhausted")
	}
	return s.pages[i], nil
}

func record(id, payload string) source.Record {
	return source.Record{ExternalID: id, Payload: json.RawMessage(payload)}
}

func run(t *testing.T, pool *pgxpool.Pool, s source.Source, opts Options) error {
	t.Helper()
	return (&Runner{Pool: pool}).Run(context.Background(), s, opts)
}

func count(t *testing.T, pool *pgxpool.Pool, query string, args ...any) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), query, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return n
}

func TestWalkStoresEveryPageAndFinishes(t *testing.T) {
	pool := testPool(t)
	src := &scriptedSource{pages: []source.FetchPage{
		{Records: []source.Record{record("INV-1", `{"n":1}`), record("INV-2", `{"n":2}`)}, Cursor: "page=2"},
		{Records: []source.Record{record("INV-3", `{"n":3}`)}, Cursor: ""},
	}}

	if err := run(t, pool, src, Options{}); err != nil {
		t.Fatalf("run: %v", err)
	}

	if got := count(t, pool, `select count(*) from raw.records`); got != 3 {
		t.Errorf("stored %d records, want 3", got)
	}
	if len(src.requests) != 2 {
		t.Fatalf("made %d requests, want 2", len(src.requests))
	}
	if src.requests[0].Cursor != "" {
		t.Errorf("first request carried cursor %q, want empty", src.requests[0].Cursor)
	}
	if src.requests[1].Cursor != "page=2" {
		t.Errorf("second request carried cursor %q", src.requests[1].Cursor)
	}

	var cursor *string
	var lastRun *time.Time
	if err := pool.QueryRow(context.Background(),
		`select last_cursor, last_run_at from raw.sync_state where source = 'scripted' and entity = 'invoice'`).
		Scan(&cursor, &lastRun); err != nil {
		t.Fatalf("read watermark: %v", err)
	}
	if cursor == nil || *cursor != "" {
		t.Errorf("stored cursor %v, want the empty cursor the source ended on", cursor)
	}
	if lastRun == nil {
		t.Error("a completed walk did not move the time filter forward")
	}

	var status string
	var records int
	if err := pool.QueryRow(context.Background(),
		`select status, record_count from raw.sync_log order by id desc limit 1`).Scan(&status, &records); err != nil {
		t.Fatalf("read run log: %v", err)
	}
	if status != "ok" || records != 3 {
		t.Errorf("run log says %s/%d, want ok/3", status, records)
	}
}

func TestRepeatedPayloadRefreshesInsteadOfDuplicating(t *testing.T) {
	pool := testPool(t)
	page := source.FetchPage{Records: []source.Record{record("INV-1", `{"status":"POSTED"}`)}}

	if err := run(t, pool, &scriptedSource{pages: []source.FetchPage{page}}, Options{}); err != nil {
		t.Fatalf("first run: %v", err)
	}
	var firstSeen, fetched time.Time
	if err := pool.QueryRow(context.Background(),
		`select first_seen_at, fetched_at from raw.records`).Scan(&firstSeen, &fetched); err != nil {
		t.Fatalf("read row: %v", err)
	}

	if err := run(t, pool, &scriptedSource{pages: []source.FetchPage{page}}, Options{}); err != nil {
		t.Fatalf("second run: %v", err)
	}

	if got := count(t, pool, `select count(*) from raw.records`); got != 1 {
		t.Fatalf("stored %d rows for one unchanged record, want 1", got)
	}
	var firstSeenAgain, fetchedAgain time.Time
	if err := pool.QueryRow(context.Background(),
		`select first_seen_at, fetched_at from raw.records`).Scan(&firstSeenAgain, &fetchedAgain); err != nil {
		t.Fatalf("read row: %v", err)
	}
	if !firstSeenAgain.Equal(firstSeen) {
		t.Errorf("first_seen_at moved from %s to %s", firstSeen, firstSeenAgain)
	}
	if !fetchedAgain.After(fetched) {
		t.Errorf("fetched_at did not move: %s then %s", fetched, fetchedAgain)
	}
}

// A document that returns to a state it already had produces a payload
// identical to one already stored. If a repeated payload were ignored, the
// most recently fetched row would be the intermediate state and the document
// would drop out of the results while the source still reports it.
func TestReturnToAnEarlierStateStaysCurrent(t *testing.T) {
	pool := testPool(t)
	posted := source.FetchPage{Records: []source.Record{record("INV-1", `{"status":"POSTED"}`)}}
	draft := source.FetchPage{Records: []source.Record{record("INV-1", `{"status":"DRAFT"}`)}}

	for _, page := range []source.FetchPage{posted, draft, posted} {
		if err := run(t, pool, &scriptedSource{pages: []source.FetchPage{page}}, Options{}); err != nil {
			t.Fatalf("run: %v", err)
		}
	}

	if got := count(t, pool, `select count(*) from raw.records`); got != 2 {
		t.Errorf("stored %d rows for two distinct payloads, want 2", got)
	}
	var latest string
	if err := pool.QueryRow(context.Background(),
		`select payload->>'status' from raw.records order by fetched_at desc limit 1`).Scan(&latest); err != nil {
		t.Fatalf("read latest: %v", err)
	}
	if latest != "POSTED" {
		t.Errorf("the newest row is %s, want POSTED: the document is back in that state", latest)
	}
}

func TestFailedWalkKeepsItsPositionButNotItsWatermark(t *testing.T) {
	pool := testPool(t)
	src := &scriptedSource{
		pages: []source.FetchPage{{Records: []source.Record{record("INV-1", `{"n":1}`)}, Cursor: "page=2"}},
		errs:  []error{nil, errors.New("source unavailable")},
	}

	if err := run(t, pool, src, Options{}); err == nil {
		t.Fatal("a failed walk reported success")
	}

	if got := count(t, pool, `select count(*) from raw.records`); got != 1 {
		t.Errorf("stored %d records, want the one page that succeeded", got)
	}

	var cursor *string
	var lastRun *time.Time
	if err := pool.QueryRow(context.Background(),
		`select last_cursor, last_run_at from raw.sync_state where source = 'scripted' and entity = 'invoice'`).
		Scan(&cursor, &lastRun); err != nil {
		t.Fatalf("read watermark: %v", err)
	}
	if cursor == nil || *cursor != "page=2" {
		t.Errorf("stored cursor %v, want the position the next run resumes from", cursor)
	}
	if lastRun != nil {
		t.Error("a failed walk moved the time filter forward, so the next run would skip whatever changed meanwhile")
	}

	var status, text string
	if err := pool.QueryRow(context.Background(),
		`select status, coalesce(error_text, '') from raw.sync_log order by id desc limit 1`).Scan(&status, &text); err != nil {
		t.Fatalf("read run log: %v", err)
	}
	if status != "error" || text == "" {
		t.Errorf("run log says %s/%q, want the failure recorded", status, text)
	}
}

func TestResumeContinuesFromTheStoredPosition(t *testing.T) {
	pool := testPool(t)
	first := &scriptedSource{
		pages: []source.FetchPage{{Records: []source.Record{record("INV-1", `{"n":1}`)}, Cursor: "page=2"}},
		errs:  []error{nil, errors.New("source unavailable")},
	}
	if err := run(t, pool, first, Options{}); err == nil {
		t.Fatal("a failed walk reported success")
	}

	second := &scriptedSource{pages: []source.FetchPage{{Records: []source.Record{record("INV-2", `{"n":2}`)}}}}
	if err := run(t, pool, second, Options{}); err != nil {
		t.Fatalf("resumed run: %v", err)
	}
	if second.requests[0].Cursor != "page=2" {
		t.Errorf("resumed from cursor %q, want page=2", second.requests[0].Cursor)
	}
	if !second.requests[0].Since.IsZero() {
		t.Errorf("resumed with a time filter of %s, but no walk has completed yet", second.requests[0].Since)
	}
}

func TestFullIgnoresThePreviousPosition(t *testing.T) {
	pool := testPool(t)
	first := &scriptedSource{pages: []source.FetchPage{{Records: []source.Record{record("INV-1", `{"n":1}`)}, Cursor: "page=2"}, {}}}
	if err := run(t, pool, first, Options{}); err != nil {
		t.Fatalf("first run: %v", err)
	}

	second := &scriptedSource{pages: []source.FetchPage{{}}}
	if err := run(t, pool, second, Options{Full: true}); err != nil {
		t.Fatalf("full run: %v", err)
	}
	if second.requests[0].Cursor != "" {
		t.Errorf("a full walk started from cursor %q", second.requests[0].Cursor)
	}
	if !second.requests[0].Since.IsZero() {
		t.Errorf("a full walk carried a time filter of %s", second.requests[0].Since)
	}
}

func TestCompletedWalkPassesItsTimeToTheNextRun(t *testing.T) {
	pool := testPool(t)
	if err := run(t, pool, &scriptedSource{pages: []source.FetchPage{{}}}, Options{}); err != nil {
		t.Fatalf("first run: %v", err)
	}
	second := &scriptedSource{pages: []source.FetchPage{{}}}
	if err := run(t, pool, second, Options{}); err != nil {
		t.Fatalf("second run: %v", err)
	}
	if second.requests[0].Since.IsZero() {
		t.Error("the second run received no time filter after the first completed")
	}
}

// The transform layer keeps the rows fetched since the start of the last
// complete walk. A run that resumes a failed walk's cursor is the second half
// of that walk, and is logged from the walk's start: logged from its own, the
// pages the first attempt collected would fall behind the mark and vanish from
// staging until the next whole walk.
func TestAResumedWalkIsLoggedFromTheStartOfTheWalk(t *testing.T) {
	pool := testPool(t)
	first := &scriptedSource{
		pages: []source.FetchPage{{Records: []source.Record{record("INV-1", `{"n":1}`)}, Cursor: "page=2"}},
		errs:  []error{nil, errors.New("source unavailable")},
	}
	if err := run(t, pool, first, Options{}); err == nil {
		t.Fatal("a failed walk reported success")
	}
	var walkStart *time.Time
	if err := pool.QueryRow(context.Background(),
		`select walk_started_at from raw.sync_state where entity = 'invoice'`).Scan(&walkStart); err != nil {
		t.Fatalf("read state: %v", err)
	}
	if walkStart == nil {
		t.Fatal("a walk in progress has no recorded start")
	}

	second := &scriptedSource{pages: []source.FetchPage{{Records: []source.Record{record("INV-2", `{"n":2}`)}}}}
	if err := run(t, pool, second, Options{}); err != nil {
		t.Fatalf("resumed run: %v", err)
	}

	var loggedStart time.Time
	if err := pool.QueryRow(context.Background(),
		`select started_at from raw.sync_log where status = 'ok'`).Scan(&loggedStart); err != nil {
		t.Fatalf("read the completed run: %v", err)
	}
	if !loggedStart.Equal(*walkStart) {
		t.Errorf("the completed run is logged from %s, want the walk's start %s", loggedStart, *walkStart)
	}
	if got := count(t, pool,
		`select count(*) from raw.records where fetched_at >= $1`, loggedStart); got != 2 {
		t.Errorf("%d records fetched since the logged start, want both pages", got)
	}
	if got := count(t, pool,
		`select count(*) from raw.sync_state where walk_started_at is not null`); got != 0 {
		t.Error("a finished walk still records a start")
	}
}

// A cursor left by a build of this program that recorded no walk start cannot
// be resumed as part of anything: the walk begins again, which repeats pages
// rather than dropping them.
func TestACursorWithNoWalkStartStartsOver(t *testing.T) {
	pool := testPool(t)
	if _, err := pool.Exec(context.Background(),
		`insert into raw.sync_state (source, entity, last_cursor) values ('scripted', 'invoice', 'page=2')`); err != nil {
		t.Fatalf("seed state: %v", err)
	}
	src := &scriptedSource{pages: []source.FetchPage{{Records: []source.Record{record("INV-1", `{"n":1}`)}}}}
	if err := run(t, pool, src, Options{}); err != nil {
		t.Fatalf("run: %v", err)
	}
	if src.requests[0].Cursor != "" {
		t.Errorf("resumed from cursor %q whose walk has no start", src.requests[0].Cursor)
	}
}

// The filter the next run carries is when the completed walk began, not when
// it ended: a record changed while the walk was reading may have been read
// before the change.
func TestTheTimeFilterIsTheStartOfTheCompletedWalk(t *testing.T) {
	pool := testPool(t)
	first := &scriptedSource{pages: []source.FetchPage{{Records: []source.Record{record("INV-1", `{"n":1}`)}}}}
	if err := run(t, pool, first, Options{}); err != nil {
		t.Fatalf("first run: %v", err)
	}
	var loggedStart time.Time
	if err := pool.QueryRow(context.Background(),
		`select started_at from raw.sync_log where status = 'ok'`).Scan(&loggedStart); err != nil {
		t.Fatalf("read the completed run: %v", err)
	}
	second := &scriptedSource{pages: []source.FetchPage{{}}}
	if err := run(t, pool, second, Options{}); err != nil {
		t.Fatalf("second run: %v", err)
	}
	if !second.requests[0].Since.Equal(loggedStart) {
		t.Errorf("time filter %s, want the completed walk's start %s", second.requests[0].Since, loggedStart)
	}
}

func TestCursorThatDoesNotAdvanceIsRefused(t *testing.T) {
	pool := testPool(t)
	src := &scriptedSource{pages: []source.FetchPage{
		{Records: []source.Record{record("INV-1", `{"n":1}`)}, Cursor: "page=2"},
		{Records: []source.Record{record("INV-2", `{"n":2}`)}, Cursor: "page=2"},
	}}

	err := run(t, pool, src, Options{})
	if err == nil {
		t.Fatal("a walk that cannot advance reported success")
	}
	if got := src.calls; got != 2 {
		t.Errorf("made %d requests before stopping, want 2", got)
	}
}

func TestPageStopsBeforeWritingAnythingUnusable(t *testing.T) {
	pool := testPool(t)
	src := &scriptedSource{pages: []source.FetchPage{{Records: []source.Record{
		record("INV-1", `{"n":1}`),
		record("", `{"n":2}`),
	}}}}

	if err := run(t, pool, src, Options{}); err == nil {
		t.Fatal("a record with no external id was accepted")
	}
	if got := count(t, pool, `select count(*) from raw.records`); got != 0 {
		t.Errorf("stored %d records from a page that was refused, want 0", got)
	}
}

func TestUnsupportedEntityIsRefused(t *testing.T) {
	pool := testPool(t)
	src := &scriptedSource{pages: []source.FetchPage{{}}}
	if err := run(t, pool, src, Options{Entities: []source.Entity{source.Purchase}}); err == nil {
		t.Fatal("collected an entity the source does not supply")
	}
	if got := count(t, pool, `select count(*) from raw.sync_log`); got != 0 {
		t.Errorf("opened %d run log entries for a request that was refused", got)
	}
}
