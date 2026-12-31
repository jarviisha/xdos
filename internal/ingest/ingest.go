// Package ingest walks a source page by page and writes what it returns. It
// never looks inside a payload: parsing, mapping and cleaning belong to the
// transform layer, and a collector that understood payloads would have to be
// changed every time a source changed its mind.
package ingest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"xdos/internal/source"
)

// DefaultMaxPages stops a walk that will not end. A source whose cursor keeps
// changing but never empties would otherwise run until the disk fills.
const DefaultMaxPages = 10_000

// Runner performs one ETL run.
type Runner struct {
	Pool     *pgxpool.Pool
	Log      *slog.Logger
	MaxPages int
}

// Options selects what a run covers.
type Options struct {
	// Entities restricts the run. Empty means everything the source supplies.
	Entities []source.Entity

	// Full ignores the stored cursor and the time filter and walks the source
	// from the beginning. Writes stay idempotent, but every row it touches is
	// rewritten, so this costs write bandwidth and vacuum pressure.
	Full bool
}

// Run walks each entity in turn. One entity failing does not cancel the
// others: a run that collected three entities out of four is worth keeping,
// and the error is returned so the exit code still reports failure.
func (r *Runner) Run(ctx context.Context, s source.Source, opts Options) error {
	entities, err := r.resolve(s, opts.Entities)
	if err != nil {
		return err
	}

	var errs []error
	for _, entity := range entities {
		count, err := r.runEntity(ctx, s, entity, opts.Full)
		if err != nil {
			errs = append(errs, fmt.Errorf("entity %s: %w", entity, err))
			r.log().Error("entity failed", "source", s.Name(), "entity", entity, "records", count, "error", err)
			if ctx.Err() != nil {
				break
			}
			continue
		}
		r.log().Info("entity done", "source", s.Name(), "entity", entity, "records", count)
	}
	return errors.Join(errs...)
}

// resolve turns the requested entity list into the one this source can serve,
// refusing anything it cannot rather than silently collecting less than asked.
func (r *Runner) resolve(s source.Source, requested []source.Entity) ([]source.Entity, error) {
	available := s.Entities()
	if len(requested) == 0 {
		return available, nil
	}
	supplies := make(map[source.Entity]bool, len(available))
	for _, e := range available {
		supplies[e] = true
	}
	for _, e := range requested {
		if !supplies[e] {
			return nil, fmt.Errorf("source %s does not supply entity %s, it supplies %v", s.Name(), e, available)
		}
	}
	return requested, nil
}

// runEntity walks one entity and records the outcome in the run log, whether
// it succeeded or not.
func (r *Runner) runEntity(ctx context.Context, s source.Source, entity source.Entity, full bool) (int, error) {
	pos, err := r.readState(ctx, s.Name(), entity)
	if err != nil {
		return 0, err
	}
	if full {
		pos = position{}
	}

	// A walk that stopped halfway resumes from its cursor, and the run log
	// row it opens carries the moment the walk began rather than the moment
	// this attempt did. The transform layer keeps only rows fetched since the
	// start of the last complete walk, so a resumed run logged from its own
	// start would drop every page the earlier attempt collected — they are in
	// storage, but behind the mark.
	//
	// A cursor stored with no start belongs to a walk begun by a build of
	// this program that did not record one. Its start cannot be recovered,
	// so the walk begins again: repeating pages costs bandwidth, skipping
	// them costs rows.
	startedAt := time.Now()
	switch {
	case pos.cursor == "":
		pos.walkStartedAt = time.Time{}
	case pos.walkStartedAt.IsZero():
		r.log().Warn("stored cursor has no walk start, starting the walk over",
			"source", s.Name(), "entity", entity, "cursor", pos.cursor)
		pos.cursor = ""
	default:
		startedAt = pos.walkStartedAt
	}

	logID, err := r.startLog(ctx, entity, startedAt)
	if err != nil {
		return 0, err
	}
	if pos.walkStartedAt.IsZero() {
		pos.walkStartedAt = startedAt
		if err := r.beginWalk(ctx, s.Name(), entity, startedAt); err != nil {
			return 0, err
		}
	}
	count, walkErr := r.walk(ctx, s, entity, pos)
	// The run log is the record of what happened, including cancellation, so
	// it is written even when the context that drove the walk is already gone.
	if err := r.finishLog(context.WithoutCancel(ctx), logID, count, walkErr); err != nil {
		return count, errors.Join(walkErr, err)
	}
	return count, walkErr
}

func (r *Runner) walk(ctx context.Context, s source.Source, entity source.Entity, pos position) (int, error) {
	cursor, since := pos.cursor, pos.since

	maxPages := r.MaxPages
	if maxPages <= 0 {
		maxPages = DefaultMaxPages
	}

	total := 0
	for page := 1; ; page++ {
		if page > maxPages {
			return total, fmt.Errorf("stopped after %d pages: the cursor keeps changing but the walk never ends", maxPages)
		}

		fetched, err := s.Fetch(ctx, source.FetchRequest{Entity: entity, Cursor: cursor, Since: since})
		if err != nil {
			return total, fmt.Errorf("fetch page %d: %w", page, err)
		}

		// The cursor is stored in the same transaction as the records it
		// follows, so a crash can only ever repeat work, never skip it.
		if err := r.writePage(ctx, s.Name(), entity, fetched); err != nil {
			return total, fmt.Errorf("write page %d: %w", page, err)
		}
		total += len(fetched.Records)

		if fetched.Cursor == "" {
			break
		}
		if fetched.Cursor == cursor {
			return total, fmt.Errorf("page %d returned the cursor it was given, the walk cannot advance", page)
		}
		cursor = fetched.Cursor
	}

	// Only a completed walk moves the time filter forward. A walk that died
	// halfway resumes from its cursor with the previous run's filter, so
	// nothing changed in between is missed.
	if err := r.markComplete(ctx, s.Name(), entity, pos.walkStartedAt); err != nil {
		return total, err
	}
	return total, nil
}

// writePage stores one page and its cursor atomically.
func (r *Runner) writePage(ctx context.Context, sourceName string, entity source.Entity, page source.FetchPage) error {
	for i, rec := range page.Records {
		if rec.ExternalID == "" {
			return fmt.Errorf("record %d has no external id: deduplication keys on it, so this row would multiply downstream", i)
		}
		if len(rec.Payload) == 0 {
			return fmt.Errorf("record %s has an empty payload", rec.ExternalID)
		}
	}

	tx, err := r.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if len(page.Records) > 0 {
		batch := &pgx.Batch{}
		for _, rec := range page.Records {
			// The hash is over the bytes as they arrived, so a source must
			// serialise the same record the same way every time. One that
			// reorders keys between runs writes a new row on every pass.
			sum := sha256.Sum256(rec.Payload)
			batch.Queue(`insert into raw.records
			                 (source, entity, external_id, payload, payload_hash)
			             values ($1, $2, $3, $4, $5)
			             on conflict (source, entity, external_id, payload_hash)
			             do update set fetched_at = now()`,
				sourceName, string(entity), rec.ExternalID, []byte(rec.Payload), hex.EncodeToString(sum[:]))
		}
		results := tx.SendBatch(ctx, batch)
		for i := range page.Records {
			if _, err := results.Exec(); err != nil {
				_ = results.Close()
				return fmt.Errorf("record %s: %w", page.Records[i].ExternalID, err)
			}
		}
		if err := results.Close(); err != nil {
			return err
		}
	}

	if _, err := tx.Exec(ctx,
		`insert into raw.sync_state (source, entity, last_cursor)
		 values ($1, $2, $3)
		 on conflict (source, entity) do update set last_cursor = excluded.last_cursor`,
		sourceName, string(entity), page.Cursor); err != nil {
		return err
	}

	return tx.Commit(ctx)
}

// position is where an entity's walk stands: the cursor to continue from,
// the time filter the source is asked with, and when the walk that the
// cursor belongs to began — zero when no walk is in progress.
type position struct {
	cursor        string
	since         time.Time
	walkStartedAt time.Time
}

func (r *Runner) readState(ctx context.Context, sourceName string, entity source.Entity) (position, error) {
	var storedCursor *string
	var lastRun, walkStarted *time.Time
	err := r.Pool.QueryRow(ctx,
		`select last_cursor, last_run_at, walk_started_at
		   from raw.sync_state where source = $1 and entity = $2`,
		sourceName, string(entity)).Scan(&storedCursor, &lastRun, &walkStarted)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return position{}, nil
	case err != nil:
		return position{}, fmt.Errorf("read watermark: %w", err)
	}
	var pos position
	if storedCursor != nil {
		pos.cursor = *storedCursor
	}
	if lastRun != nil {
		pos.since = *lastRun
	}
	if walkStarted != nil {
		pos.walkStartedAt = *walkStarted
	}
	return pos, nil
}

// beginWalk records when a walk started from the beginning, so that an
// attempt resuming its cursor later can be logged from the same moment.
func (r *Runner) beginWalk(ctx context.Context, sourceName string, entity source.Entity, startedAt time.Time) error {
	_, err := r.Pool.Exec(ctx,
		`insert into raw.sync_state (source, entity, last_cursor, walk_started_at)
		 values ($1, $2, '', $3)
		 on conflict (source, entity) do update
		    set last_cursor = excluded.last_cursor, walk_started_at = excluded.walk_started_at`,
		sourceName, string(entity), startedAt)
	if err != nil {
		return fmt.Errorf("write walk start: %w", err)
	}
	return nil
}

// markComplete closes the walk. The time filter the next run carries is the
// moment this walk began, not the moment it ended: a record changed while
// the walk was in progress may have been read before the change, and a
// filter set at the end would never ask for it again.
func (r *Runner) markComplete(ctx context.Context, sourceName string, entity source.Entity, walkStartedAt time.Time) error {
	_, err := r.Pool.Exec(ctx,
		`insert into raw.sync_state (source, entity, last_run_at)
		 values ($1, $2, $3)
		 on conflict (source, entity) do update
		    set last_run_at = excluded.last_run_at, walk_started_at = null`,
		sourceName, string(entity), walkStartedAt)
	if err != nil {
		return fmt.Errorf("write watermark: %w", err)
	}
	return nil
}

func (r *Runner) startLog(ctx context.Context, entity source.Entity, startedAt time.Time) (int64, error) {
	var id int64
	err := r.Pool.QueryRow(ctx,
		`insert into raw.sync_log (entity, started_at) values ($1, $2) returning id`,
		string(entity), startedAt).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("open run log: %w", err)
	}
	return id, nil
}

func (r *Runner) finishLog(ctx context.Context, id int64, count int, runErr error) error {
	status, text := "ok", ""
	if runErr != nil {
		status, text = "error", runErr.Error()
	}
	_, err := r.Pool.Exec(ctx,
		`update raw.sync_log
		    set finished_at = now(), record_count = $2, status = $3, error_text = nullif($4, '')
		  where id = $1`,
		id, count, status, text)
	if err != nil {
		return fmt.Errorf("close run log: %w", err)
	}
	return nil
}

func (r *Runner) log() *slog.Logger {
	if r.Log != nil {
		return r.Log
	}
	return slog.Default()
}
