// Package console reads what an operator needs to see about collection, and
// records the runs they ask for. It answers questions about storage only —
// what has been collected, when, and what failed — and never reaches a source
// system itself: starting a walk is the scheduled job's work, and this package
// only leaves a request behind for it.
package console

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Store is the collection history, as the console reads and adds to it.
type Store struct {
	Pool *pgxpool.Pool
}

// Entity is one kind of record, as storage knows it: how much has arrived,
// how far the walk got, and how the last one ended.
type Entity struct {
	Name string `json:"name"`
	// Declared is false for an entity that has rows but is no longer named by
	// the source's configuration — a rename that left its history behind.
	Declared bool `json:"declared"`
	// Collected is false for an entity the configuration declares and nothing
	// has ever been collected for. An empty table downstream starts here.
	Collected  bool       `json:"collected"`
	LastCursor string     `json:"lastCursor,omitempty"`
	LastRunAt  *time.Time `json:"lastRunAt"`
	Last       *Run       `json:"last"`
}

// Run is one walk of one entity, as the collector logged it.
type Run struct {
	StartedAt  time.Time  `json:"startedAt"`
	FinishedAt *time.Time `json:"finishedAt"`
	Records    *int       `json:"records"`
	// Status is ok, error, or empty for a run that never reported back.
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
}

// Request is a run an operator asked for.
type Request struct {
	ID          int64      `json:"id"`
	Entities    []string   `json:"entities"`
	Full        bool       `json:"full"`
	RequestedBy string     `json:"requestedBy"`
	RequestedAt time.Time  `json:"requestedAt"`
	ClaimedAt   *time.Time `json:"claimedAt"`
	FinishedAt  *time.Time `json:"finishedAt"`
	Status      string     `json:"status"`
	Error       string     `json:"error,omitempty"`
}

// ErrAlreadyQueued is returned when the same run is already waiting. Two
// identical walks help nobody: the second would start behind the first and
// collect what the first has just written.
var ErrAlreadyQueued = errors.New("already queued")

// Entities merges what the configuration declares with what storage holds.
// Declared names come first and in the order given, so the page reads like the
// configuration file; anything storage holds under another name follows,
// because a collection running under a name nobody declares is worth seeing.
//
// Nothing here counts rows. What has been collected is read from the
// watermark, which the collector writes for every entity it walks, so this
// answers in milliseconds however large the records table has grown; the
// counts are their own request, because they are the one part that has to
// read the whole table.
func (s *Store) Entities(ctx context.Context, source string, declared []string) ([]Entity, error) {
	type state struct {
		cursor string
		runAt  *time.Time
	}
	states := map[string]state{}
	rows, err := s.Pool.Query(ctx,
		`select entity, coalesce(last_cursor, ''), last_run_at from raw.sync_state where source = $1`, source)
	if err != nil {
		return nil, fmt.Errorf("read watermark: %w", err)
	}
	for rows.Next() {
		var name string
		var st state
		if err := rows.Scan(&name, &st.cursor, &st.runAt); err != nil {
			return nil, fmt.Errorf("read watermark: %w", err)
		}
		states[name] = st
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read watermark: %w", err)
	}

	last, err := s.lastRuns(ctx)
	if err != nil {
		return nil, err
	}

	seen := map[string]bool{}
	var out []Entity
	add := func(name string, isDeclared bool) {
		if seen[name] {
			return
		}
		seen[name] = true
		st, hasState := states[name]
		_, hasRun := last[name]
		e := Entity{
			Name:       name,
			Declared:   isDeclared,
			Collected:  hasState || hasRun,
			LastCursor: st.cursor,
			LastRunAt:  st.runAt,
		}
		if run, ok := last[name]; ok {
			e.Last = run
		}
		out = append(out, e)
	}
	for _, name := range declared {
		add(name, true)
	}
	for name := range states {
		add(name, false)
	}
	for name := range last {
		add(name, false)
	}
	return out, nil
}

// Counts is how many rows each entity holds. It reads the whole records
// table — there is no index that answers "how many of each" on a table this
// shape — so it is asked for on its own, after the page is already up, and
// the answer is reused for a while rather than recomputed per reader.
func (s *Store) Counts(ctx context.Context, source string) (map[string]int64, error) {
	rows, err := s.Pool.Query(ctx,
		`select entity, count(*) from raw.records where source = $1 group by entity`, source)
	if err != nil {
		return nil, fmt.Errorf("count records: %w", err)
	}
	defer rows.Close()
	counts := map[string]int64{}
	for rows.Next() {
		var name string
		var count int64
		if err := rows.Scan(&name, &count); err != nil {
			return nil, fmt.Errorf("count records: %w", err)
		}
		counts[name] = count
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("count records: %w", err)
	}
	return counts, nil
}

// lastRuns reads the most recent logged walk of each entity. The log is not
// keyed by source: a deployment collects from one system, and a row written
// before a source was renamed still describes this one.
func (s *Store) lastRuns(ctx context.Context) (map[string]*Run, error) {
	rows, err := s.Pool.Query(ctx,
		`select distinct on (entity)
		        entity, started_at, finished_at, record_count, coalesce(status, ''), coalesce(error_text, '')
		   from raw.sync_log
		  order by entity, started_at desc`)
	if err != nil {
		return nil, fmt.Errorf("read run log: %w", err)
	}
	out := map[string]*Run{}
	for rows.Next() {
		var name string
		var run Run
		if err := rows.Scan(&name, &run.StartedAt, &run.FinishedAt, &run.Records, &run.Status, &run.Error); err != nil {
			return nil, fmt.Errorf("read run log: %w", err)
		}
		out[name] = &run
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read run log: %w", err)
	}
	return out, nil
}

// Runs returns the most recent logged walks, newest first, for the activity
// list the console shows under the entities.
func (s *Store) Runs(ctx context.Context, limit int) ([]NamedRun, error) {
	rows, err := s.Pool.Query(ctx,
		`select entity, started_at, finished_at, record_count, coalesce(status, ''), coalesce(error_text, '')
		   from raw.sync_log
		  order by started_at desc
		  limit $1`, limit)
	if err != nil {
		return nil, fmt.Errorf("read run log: %w", err)
	}
	var out []NamedRun
	for rows.Next() {
		var r NamedRun
		if err := rows.Scan(&r.Entity, &r.StartedAt, &r.FinishedAt, &r.Records, &r.Status, &r.Error); err != nil {
			return nil, fmt.Errorf("read run log: %w", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read run log: %w", err)
	}
	return out, nil
}

// NamedRun is a logged walk with the entity it walked.
type NamedRun struct {
	Entity string `json:"entity"`
	Run
}

// Requests returns the most recent asked-for runs, newest first.
func (s *Store) Requests(ctx context.Context, limit int) ([]Request, error) {
	rows, err := s.Pool.Query(ctx,
		`select id, entities, full_walk, requested_by, requested_at,
		        claimed_at, finished_at, coalesce(status, ''), coalesce(error_text, '')
		   from raw.run_request
		  order by requested_at desc
		  limit $1`, limit)
	if err != nil {
		return nil, fmt.Errorf("read run requests: %w", err)
	}
	return collectRequests(rows)
}

// Request records a run for the scheduled job to pick up. An empty entity
// list means everything the source supplies, which is what an unattended run
// does.
func (s *Store) Request(ctx context.Context, entities []string, full bool, by string) (Request, error) {
	if entities == nil {
		entities = []string{}
	}

	var existing int64
	err := s.Pool.QueryRow(ctx,
		`select id from raw.run_request
		  where claimed_at is null and full_walk = $1 and entities = $2
		  limit 1`, full, entities).Scan(&existing)
	if err == nil {
		return Request{}, fmt.Errorf("an identical run is %w as #%d", ErrAlreadyQueued, existing)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return Request{}, fmt.Errorf("check queue: %w", err)
	}

	rows, err := s.Pool.Query(ctx,
		`insert into raw.run_request (entities, full_walk, requested_by)
		 values ($1, $2, $3)
		 returning id, entities, full_walk, requested_by, requested_at,
		           claimed_at, finished_at, coalesce(status, ''), coalesce(error_text, '')`,
		entities, full, by)
	if err != nil {
		return Request{}, fmt.Errorf("queue run: %w", err)
	}
	queued, err := collectRequests(rows)
	if err != nil {
		return Request{}, err
	}
	return queued[0], nil
}

// Claim takes the oldest waiting request and marks it started. A nil request
// with no error means nothing was waiting, which is what most scheduled
// invocations find.
//
// Skipping locked rows keeps two invocations that overlap from taking the same
// request: the second finds nothing rather than walking the source twice.
func (s *Store) Claim(ctx context.Context) (*Request, error) {
	rows, err := s.Pool.Query(ctx,
		`with next as (
		     select id from raw.run_request
		      where claimed_at is null
		      order by requested_at
		        for update skip locked
		      limit 1
		 )
		 update raw.run_request r
		    set claimed_at = now()
		   from next
		  where r.id = next.id
		 returning r.id, r.entities, r.full_walk, r.requested_by, r.requested_at,
		           r.claimed_at, r.finished_at, coalesce(r.status, ''), coalesce(r.error_text, '')`)
	if err != nil {
		return nil, fmt.Errorf("claim run: %w", err)
	}
	claimed, err := collectRequests(rows)
	if err != nil {
		return nil, err
	}
	if len(claimed) == 0 {
		return nil, nil
	}
	return &claimed[0], nil
}

// Finish records how a claimed request ended. A request whose run died without
// getting here keeps a null status, which reads as "never reported back" —
// the same thing a killed walk leaves in the run log.
func (s *Store) Finish(ctx context.Context, id int64, runErr error) error {
	status, text := "ok", ""
	if runErr != nil {
		status, text = "error", runErr.Error()
	}
	if _, err := s.Pool.Exec(ctx,
		`update raw.run_request
		    set finished_at = now(), status = $2, error_text = nullif($3, '')
		  where id = $1`, id, status, text); err != nil {
		return fmt.Errorf("finish run: %w", err)
	}
	return nil
}

func collectRequests(rows pgx.Rows) ([]Request, error) {
	defer rows.Close()
	var out []Request
	for rows.Next() {
		var r Request
		if err := rows.Scan(&r.ID, &r.Entities, &r.Full, &r.RequestedBy, &r.RequestedAt,
			&r.ClaimedAt, &r.FinishedAt, &r.Status, &r.Error); err != nil {
			return nil, fmt.Errorf("read run request: %w", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read run request: %w", err)
	}
	return out, nil
}

// Collected is one stored row as the console reads it back: the key the
// collector stored it under and the payload as it arrived. The key travels
// with the payload because a mapping may name it — a record with a composite
// key has no field that holds it — and a reading without it reports the key
// as missing from every record, which is the one thing it never is.
type Collected struct {
	ExternalID string
	Payload    json.RawMessage
}

// Sample returns a few recently collected records of one entity, key and
// payload. It is what a mapping is read against when a deployment has no
// saved response beside its configuration: the rows the model will actually
// unpack, rather than a copy of some of them that somebody remembered to
// record.
func (s *Store) Sample(ctx context.Context, source, entity string, limit int) ([]Collected, error) {
	rows, err := s.Pool.Query(ctx,
		`select external_id, payload from raw.records
		  where source = $1 and entity = $2
		  order by fetched_at desc
		  limit $3`, source, entity, limit)
	if err != nil {
		return nil, fmt.Errorf("read records of %s: %w", entity, err)
	}
	defer rows.Close()
	var out []Collected
	for rows.Next() {
		var record Collected
		var payload []byte
		if err := rows.Scan(&record.ExternalID, &payload); err != nil {
			return nil, fmt.Errorf("read records of %s: %w", entity, err)
		}
		record.Payload = json.RawMessage(payload)
		out = append(out, record)
	}
	return out, rows.Err()
}

// Storage is how much room this deployment's own tables take. The collected
// rows are the part that only grows — nothing deletes from them, by design —
// so an operator asking how long the disk will last is asking about this.
type Storage struct {
	Database int64 `json:"database"`
	Records  int64 `json:"records"`
	// Core and Staging are what the transform layer builds and rebuilds.
	Core    int64 `json:"core"`
	Staging int64 `json:"staging"`
	// Log is the run log, the requests, the builds and the audit trail
	// together: the bookkeeping, which is worth telling apart from the data.
	Log int64 `json:"log"`
}

// Nothing here says when the oldest collected row arrived. The index on the
// records table is by entity first, so asking the table as a whole means
// reading it, and what that would cost is the size this very call reports.

// Sizes reads what the catalogue already knows. Nothing here counts rows:
// every figure is one the server keeps, so this answers immediately however
// large the records table has grown.
func (s *Store) Sizes(ctx context.Context) (Storage, error) {
	var out Storage
	if err := s.Pool.QueryRow(ctx,
		`select pg_database_size(current_database()),
		        coalesce(pg_total_relation_size(to_regclass('raw.records')), 0),
		        coalesce((select sum(pg_total_relation_size(c.oid))
		                    from pg_class c join pg_namespace n on n.oid = c.relnamespace
		                   where n.nspname = 'core' and c.relkind in ('r', 'm')), 0),
		        coalesce((select sum(pg_total_relation_size(c.oid))
		                    from pg_class c join pg_namespace n on n.oid = c.relnamespace
		                   where n.nspname like 'stg%' and c.relkind in ('r', 'm')), 0),
		        coalesce(pg_total_relation_size(to_regclass('raw.sync_log')), 0)
		          + coalesce(pg_total_relation_size(to_regclass('raw.run_request')), 0)
		          + coalesce(pg_total_relation_size(to_regclass('raw.build_log')), 0)
		          + coalesce(pg_total_relation_size(to_regclass('auth.audit_log')), 0)`).
		Scan(&out.Database, &out.Records, &out.Core, &out.Staging, &out.Log); err != nil {
		return out, fmt.Errorf("read sizes: %w", err)
	}
	return out, nil
}

// StagingTable is one built staging table and what is empty in it.
type StagingTable struct {
	Name string `json:"name"`
	Rows int64  `json:"rows"`
	// Empty is the columns that are null in every row. A column can be
	// empty for two reasons and the page says both: the source has no such
	// field, or the path that reads it is spelled wrong. Nothing else in the
	// system can tell those apart, and nothing else reports either: a
	// mistyped path in a hand-written model produces a column of nulls, the
	// build succeeds, and the tile downstream is empty.
	Empty []string `json:"empty"`
}

// StagingColumns reads every staging table and reports the columns that hold
// nothing at all.
//
// One pass per table: a count of the rows and a count of the non-nulls in
// each column, which the server does in a single scan. It reads the whole of
// the staging layer, so it is asked for rather than shown — the page has a
// button, and nothing calls this on a page load.
func (s *Store) StagingColumns(ctx context.Context, schema string) ([]StagingTable, error) {
	rows, err := s.Pool.Query(ctx,
		`select c.table_name, c.column_name
		   from information_schema.columns c
		   join information_schema.tables t
		     on t.table_schema = c.table_schema and t.table_name = c.table_name
		  where c.table_schema = $1 and t.table_type = 'BASE TABLE'
		    and c.table_name like 'stg\_%'
		  order by c.table_name, c.ordinal_position`, schema)
	if err != nil {
		return nil, fmt.Errorf("read the staging layer: %w", err)
	}
	columns := map[string][]string{}
	var order []string
	for rows.Next() {
		var table, column string
		if err := rows.Scan(&table, &column); err != nil {
			rows.Close()
			return nil, fmt.Errorf("read the staging layer: %w", err)
		}
		if _, seen := columns[table]; !seen {
			order = append(order, table)
		}
		columns[table] = append(columns[table], column)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the staging layer: %w", err)
	}

	out := make([]StagingTable, 0, len(order))
	for _, table := range order {
		counted, total, err := s.countNonNulls(ctx, schema, table, columns[table])
		if err != nil {
			return nil, err
		}
		found := StagingTable{Name: table, Rows: total, Empty: []string{}}
		if total > 0 {
			for i, column := range columns[table] {
				if counted[i] == 0 {
					found.Empty = append(found.Empty, column)
				}
			}
		}
		out = append(out, found)
	}
	return out, nil
}

// countNonNulls counts the rows of one table and the values in each of its
// columns. Identifiers come from the catalogue and are quoted on the way
// into the statement: nothing a person typed reaches it.
func (s *Store) countNonNulls(ctx context.Context, schema, table string, columns []string) ([]int64, int64, error) {
	if len(columns) == 0 {
		return nil, 0, nil
	}
	query := "select count(*)"
	for _, column := range columns {
		query += ", count(" + pgx.Identifier{column}.Sanitize() + ")"
	}
	query += " from " + pgx.Identifier{schema, table}.Sanitize()

	values := make([]int64, len(columns))
	into := make([]any, 0, len(columns)+1)
	var total int64
	into = append(into, &total)
	for i := range values {
		into = append(into, &values[i])
	}
	if err := s.Pool.QueryRow(ctx, query).Scan(into...); err != nil {
		return nil, 0, fmt.Errorf("count %s.%s: %w", schema, table, err)
	}
	return values, total, nil
}
