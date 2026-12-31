package console

import (
	"context"
	"errors"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"xdos/internal/db"
)

// What the console promises only holds in the database: that a request is
// claimed once however many runs are started, that an identical one cannot be
// queued twice, and that an entity nobody declared still shows up with its
// rows. None of it can be checked without a server.
func testStore(t *testing.T) *Store {
	t.Helper()
	dsn := os.Getenv("XDOS_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set XDOS_TEST_DATABASE_URL to run console storage tests")
	}
	ctx := context.Background()

	pool, err := db.Open(ctx, ownDatabase(t, ctx, dsn))
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(pool.Close)
	if err := db.ApplySchema(ctx, pool); err != nil {
		t.Fatalf("schema: %v", err)
	}
	if _, err := pool.Exec(ctx, `truncate raw.records, raw.sync_state, raw.sync_log, raw.run_request`); err != nil {
		t.Fatalf("reset: %v", err)
	}
	return &Store{Pool: pool}
}

// ownDatabase returns a connection string to a database only these tests use.
// Go runs the packages of one build at the same time, and the collector's
// storage tests truncate the same tables against the same server: sharing one
// database makes each suite pass alone and fail together, which is the worst
// way to learn about it. A server that will not create one is used as given.
func ownDatabase(t *testing.T, ctx context.Context, dsn string) string {
	t.Helper()
	u, err := url.Parse(dsn)
	if err != nil || u.Scheme == "" {
		return dsn
	}
	name := strings.TrimPrefix(u.Path, "/")
	if name == "" || strings.HasSuffix(name, "_console") {
		return dsn
	}

	admin, err := db.Open(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer admin.Close()
	own := name + "_console"
	if _, err := admin.Exec(ctx, `create database `+pgx.Identifier{own}.Sanitize()); err != nil {
		// Already there is the ordinary case after the first run; anything
		// else means this server will not give the tests one of their own.
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "42P04" {
			t.Logf("using %s: %v", name, err)
			return dsn
		}
	}
	mine := *u
	mine.Path = "/" + own
	return mine.String()
}

func TestARequestIsClaimedOnce(t *testing.T) {
	store := testStore(t)
	ctx := context.Background()

	queued, err := store.Request(ctx, []string{"invoice"}, true, "root")
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if queued.ID == 0 || queued.ClaimedAt != nil || queued.Status != "" {
		t.Fatalf("queued %+v", queued)
	}

	claimed, err := store.Claim(ctx)
	if err != nil {
		t.Fatalf("Claim: %v", err)
	}
	if claimed == nil || claimed.ID != queued.ID {
		t.Fatalf("claimed %+v, want %d", claimed, queued.ID)
	}
	if claimed.ClaimedAt == nil || !claimed.Full || len(claimed.Entities) != 1 {
		t.Fatalf("claimed %+v", claimed)
	}

	// The second invocation of a schedule that overlaps the first must find
	// nothing, or the source is walked twice for one request.
	again, err := store.Claim(ctx)
	if err != nil {
		t.Fatalf("second Claim: %v", err)
	}
	if again != nil {
		t.Fatalf("claimed %+v twice", again)
	}

	if err := store.Finish(ctx, claimed.ID, errors.New("endpoint refused")); err != nil {
		t.Fatalf("Finish: %v", err)
	}
	recent, err := store.Requests(ctx, 10)
	if err != nil {
		t.Fatalf("Requests: %v", err)
	}
	if len(recent) != 1 || recent[0].Status != "error" || recent[0].Error != "endpoint refused" {
		t.Fatalf("requests %+v", recent)
	}
	if recent[0].FinishedAt == nil {
		t.Fatalf("a finished request left no finishing time")
	}
}

func TestAnIdenticalRequestIsRefusedWhileItWaits(t *testing.T) {
	store := testStore(t)
	ctx := context.Background()

	if _, err := store.Request(ctx, []string{"invoice"}, false, "root"); err != nil {
		t.Fatalf("Request: %v", err)
	}
	if _, err := store.Request(ctx, []string{"invoice"}, false, "someone-else"); !errors.Is(err, ErrAlreadyQueued) {
		t.Fatalf("second Request: %v, want ErrAlreadyQueued", err)
	}
	// A different walk of the same entity is a different run, and a full walk
	// asked for while an incremental one waits is usually the point.
	if _, err := store.Request(ctx, []string{"invoice"}, true, "root"); err != nil {
		t.Fatalf("full Request: %v", err)
	}
	// Once claimed, the same request can be asked for again: it is no longer
	// waiting, and the operator is asking for a second walk.
	if _, err := store.Claim(ctx); err != nil {
		t.Fatalf("Claim: %v", err)
	}
	if _, err := store.Request(ctx, []string{"invoice"}, false, "root"); err != nil {
		t.Fatalf("Request after claim: %v", err)
	}
}

func TestEntitiesShowWhatWasDeclaredAndWhatArrived(t *testing.T) {
	store := testStore(t)
	ctx := context.Background()

	started := time.Now().Add(-time.Minute)
	if _, err := store.Pool.Exec(ctx,
		`insert into raw.records (source, entity, external_id, payload, payload_hash)
		 values ('acme', 'invoice', 'a', '{}', 'h1'), ('acme', 'invoice', 'b', '{}', 'h2'),
		        ('acme', 'retired', 'c', '{}', 'h3'), ('other', 'invoice', 'd', '{}', 'h4')`); err != nil {
		t.Fatalf("seed records: %v", err)
	}
	if _, err := store.Pool.Exec(ctx,
		`insert into raw.sync_state (source, entity, last_cursor, last_run_at)
		 values ('acme', 'invoice', '2026-09-01', $1)`, started); err != nil {
		t.Fatalf("seed watermark: %v", err)
	}
	if _, err := store.Pool.Exec(ctx,
		`insert into raw.sync_log (entity, started_at, finished_at, record_count, status)
		 values ('invoice', $1, $1, 1, 'error'), ('invoice', $2, $2, 2, 'ok'),
		        ('retired', $1, $1, 1, 'ok')`,
		started.Add(-time.Hour), started); err != nil {
		t.Fatalf("seed log: %v", err)
	}

	entities, err := store.Entities(ctx, "acme", []string{"invoice", "customer"})
	if err != nil {
		t.Fatalf("Entities: %v", err)
	}
	byName := map[string]Entity{}
	for _, e := range entities {
		byName[e.Name] = e
	}

	invoice := byName["invoice"]
	if !invoice.Declared || !invoice.Collected {
		t.Errorf("invoice %+v", invoice)
	}
	if invoice.LastCursor != "2026-09-01" || invoice.LastRunAt == nil {
		t.Errorf("invoice watermark %+v", invoice)
	}
	// The latest run, not the first one found.
	if invoice.Last == nil || invoice.Last.Status != "ok" {
		t.Errorf("invoice last run %+v", invoice.Last)
	}

	// Declared and never collected is the state that ends as an empty table
	// downstream, so it has to be visible rather than absent.
	customer := byName["customer"]
	if !customer.Declared || customer.Collected {
		t.Errorf("customer %+v", customer)
	}

	// A name the configuration no longer declares, but which has been walked,
	// is still part of what this deployment holds.
	retired := byName["retired"]
	if retired.Declared || !retired.Collected {
		t.Errorf("retired %+v", retired)
	}

	// The counts are their own question, and count only this source's rows:
	// two invoices here, not the three that include another deployment's.
	counts, err := store.Counts(ctx, "acme")
	if err != nil {
		t.Fatalf("Counts: %v", err)
	}
	if counts["invoice"] != 2 || counts["retired"] != 1 {
		t.Errorf("counts %v", counts)
	}
	if _, ok := counts["customer"]; ok {
		t.Errorf("counts invented a row for an entity with none: %v", counts)
	}

	if _, ok := byName["invoice.ln"]; ok {
		t.Errorf("entities invented a part nothing collected")
	}
	if len(entities) != 3 {
		t.Errorf("entities %d, want 3: %+v", len(entities), entities)
	}
}

func TestRunsAreNewestFirst(t *testing.T) {
	store := testStore(t)
	ctx := context.Background()
	now := time.Now()
	if _, err := store.Pool.Exec(ctx,
		`insert into raw.sync_log (entity, started_at, finished_at, record_count, status)
		 values ('invoice', $1, $1, 1, 'ok'), ('customer', $2, $2, 2, 'ok')`,
		now.Add(-time.Hour), now); err != nil {
		t.Fatalf("seed log: %v", err)
	}
	runs, err := store.Runs(ctx, 10)
	if err != nil {
		t.Fatalf("Runs: %v", err)
	}
	if len(runs) != 2 || runs[0].Entity != "customer" {
		t.Fatalf("runs %+v", runs)
	}
}

func TestEveryConfigurationSaveIsKept(t *testing.T) {
	store := testStore(t)
	ctx := context.Background()
	configs := &Configs{Pool: store.Pool}
	if _, err := store.Pool.Exec(ctx, `truncate raw.source_config, raw.source_secret`); err != nil {
		t.Fatalf("reset: %v", err)
	}

	// Nothing saved is not an error: the deployment is still on its file.
	current, err := configs.Current(ctx)
	if err != nil || current != nil {
		t.Fatalf("Current: %+v %v", current, err)
	}

	first, err := configs.Save(ctx, "name: acme\n", "root", "first", nil)
	if err != nil {
		t.Fatalf("Save: %v", err)
	}
	second, err := configs.Save(ctx, "name: acme\nkind: rest\n", "root", "second", nil)
	if err != nil {
		t.Fatalf("Save: %v", err)
	}
	if second.Version <= first.Version {
		t.Fatalf("versions %d then %d", first.Version, second.Version)
	}

	// A save over the first version, now that the second exists, is refused
	// and says which version is current; over the second it goes through.
	var stale StaleError
	if _, err := configs.Save(ctx, "name: acme\nkind: sql\n", "root", "late", &first.Version); !errors.As(err, &stale) || stale.Current != second.Version {
		t.Fatalf("a stale save answered %v", err)
	}
	third, err := configs.Save(ctx, "name: acme\nkind: sql\n", "root", "third", &second.Version)
	if err != nil {
		t.Fatalf("Save over the current version: %v", err)
	}
	if third.Version <= second.Version {
		t.Fatalf("versions %d then %d", second.Version, third.Version)
	}
	// And going back to what it was, so the rest of the test reads the
	// version it expects.
	if _, err := store.Pool.Exec(ctx, `delete from raw.source_config where version = $1`, third.Version); err != nil {
		t.Fatalf("reset: %v", err)
	}

	current, err = configs.Current(ctx)
	if err != nil {
		t.Fatalf("Current: %v", err)
	}
	if current == nil || current.Version != second.Version || current.Body != "name: acme\nkind: rest\n" {
		t.Fatalf("current %+v", current)
	}

	// The one before is still there, which is the whole reason for the table.
	back, err := configs.Get(ctx, first.Version)
	if err != nil || back == nil || back.Body != "name: acme\n" {
		t.Fatalf("Get: %+v %v", back, err)
	}
	history, err := configs.History(ctx, 10)
	if err != nil {
		t.Fatalf("History: %v", err)
	}
	if len(history) != 2 || history[0].Version != second.Version || history[0].Body != "" {
		t.Fatalf("history %+v", history)
	}
}

func TestASecretIsWrittenReadByTheCollectorAndRemovable(t *testing.T) {
	store := testStore(t)
	ctx := context.Background()
	secrets := &Secrets{Pool: store.Pool}
	if _, err := store.Pool.Exec(ctx, `truncate raw.source_secret`); err != nil {
		t.Fatalf("reset: %v", err)
	}

	if err := secrets.Set(ctx, "ACME_API_KEY", "first-value", "root"); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if err := secrets.Set(ctx, "ACME_API_KEY", "second-value", "someone-else"); err != nil {
		t.Fatalf("Set again: %v", err)
	}

	values, err := secrets.Lookup(ctx)
	if err != nil {
		t.Fatalf("Lookup: %v", err)
	}
	if values["ACME_API_KEY"] != "second-value" {
		t.Fatalf("lookup %v", values)
	}

	names, err := secrets.Names(ctx)
	if err != nil {
		t.Fatalf("Names: %v", err)
	}
	if len(names) != 1 || names[0].Name != "ACME_API_KEY" || names[0].UpdatedBy != "someone-else" {
		t.Fatalf("names %+v", names)
	}

	// An empty value is refused rather than stored: a run would fail on a
	// credential nobody can see is missing.
	if err := secrets.Set(ctx, "ACME_API_KEY", "", "root"); err == nil {
		t.Errorf("an empty value was accepted")
	}

	removed, err := secrets.Delete(ctx, "ACME_API_KEY")
	if err != nil || !removed {
		t.Fatalf("Delete: %v %v", removed, err)
	}
	if removed, _ := secrets.Delete(ctx, "ACME_API_KEY"); removed {
		t.Errorf("removed twice")
	}
}

// A deployment with a key keeps no readable credential in its own database,
// and one that is given a key later can seal what it already holds without
// anybody retyping it.
func TestSecretsAreSealedAndCanBeSealedLater(t *testing.T) {
	pool := testStore(t).Pool
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `truncate raw.source_secret`); err != nil {
		t.Fatalf("reset: %v", err)
	}

	plain, err := NewSealer(nil)
	if err != nil {
		t.Fatalf("NewSealer: %v", err)
	}
	before := &Secrets{Pool: pool, Sealer: plain}
	if err := before.Set(ctx, "ACME_API_KEY", "written-before-the-key", "root"); err != nil {
		t.Fatalf("Set: %v", err)
	}

	sealer, err := NewSealer([]byte("this deployment's key"))
	if err != nil {
		t.Fatalf("NewSealer: %v", err)
	}
	secrets := &Secrets{Pool: pool, Sealer: sealer}
	if err := secrets.Set(ctx, "ACME_PASSWORD", "written-after", "root"); err != nil {
		t.Fatalf("Set: %v", err)
	}

	// Both are readable by the collector, whichever way they were written.
	values, err := secrets.Lookup(ctx)
	if err != nil {
		t.Fatalf("Lookup: %v", err)
	}
	if values["ACME_API_KEY"] != "written-before-the-key" || values["ACME_PASSWORD"] != "written-after" {
		t.Fatalf("looked up %v", values)
	}

	// What is in the table is what a backup would carry.
	var stored string
	if err := pool.QueryRow(ctx, `select value from raw.source_secret where name = 'ACME_PASSWORD'`).Scan(&stored); err != nil {
		t.Fatalf("read back: %v", err)
	}
	if strings.Contains(stored, "written-after") {
		t.Errorf("the table holds the value in readable form: %q", stored)
	}

	names, err := secrets.Names(ctx)
	if err != nil {
		t.Fatalf("Names: %v", err)
	}
	for _, secret := range names {
		want := secret.Name == "ACME_PASSWORD"
		if secret.Sealed != want {
			t.Errorf("%s sealed=%v, want %v", secret.Name, secret.Sealed, want)
		}
	}

	changed, err := secrets.Reseal(ctx, "xdos config reseal")
	if err != nil || changed != 1 {
		t.Fatalf("Reseal: %d %v", changed, err)
	}
	values, err = secrets.Lookup(ctx)
	if err != nil || values["ACME_API_KEY"] != "written-before-the-key" {
		t.Fatalf("after resealing: %v %v", values, err)
	}
	names, _ = secrets.Names(ctx)
	for _, secret := range names {
		if !secret.Sealed {
			t.Errorf("%s is still stored as it was given", secret.Name)
		}
	}
}

// A column name spelled wrong in a hand-written staging model produces a
// column of nulls: the source answers, the build succeeds, and the tile
// downstream is empty with nothing anywhere saying why. This is the only
// thing that reports it.
func TestAColumnThatHoldsNothingIsReported(t *testing.T) {
	store := testStore(t)
	ctx := context.Background()
	for _, statement := range []string{
		`create schema if not exists stg`,
		`drop table if exists stg.stg_probe`,
		`drop table if exists stg.stg_empty_table`,
		`drop table if exists stg.not_staging`,
		`create table stg.stg_probe (id text, filled text, mistyped text, number numeric)`,
		`insert into stg.stg_probe values ('1', 'here', null, 5), ('2', 'here too', null, null)`,
		`create table stg.stg_empty_table (id text, whatever text)`,
		`create table stg.not_staging (id text, nothing text)`,
	} {
		if _, err := store.Pool.Exec(ctx, statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	t.Cleanup(func() {
		_, _ = store.Pool.Exec(context.Background(), `drop schema stg cascade`)
	})

	tables, err := store.StagingColumns(ctx, "stg")
	if err != nil {
		t.Fatalf("StagingColumns: %v", err)
	}
	found := map[string]StagingTable{}
	for _, table := range tables {
		found[table.Name] = table
	}
	// Only the staging models, not whatever else shares the schema.
	if _, has := found["not_staging"]; has {
		t.Errorf("a table that is not a staging model was read: %v", found)
	}

	probe := found["stg_probe"]
	if probe.Rows != 2 {
		t.Fatalf("rows %d", probe.Rows)
	}
	if strings.Join(probe.Empty, ",") != "mistyped" {
		t.Errorf("empty columns %v, want the one that is null in every row", probe.Empty)
	}

	// A table with no rows says nothing about its columns: everything in it
	// is empty, and reporting all of them would bury the one that matters.
	if empty := found["stg_empty_table"]; len(empty.Empty) != 0 || empty.Rows != 0 {
		t.Errorf("an empty table reported %+v", empty)
	}
}
