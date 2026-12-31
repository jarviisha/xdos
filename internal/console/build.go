package console

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Build is one run of the transform layer: the step that turns what was
// collected into the tables the cockpit reads. A row is either asked for from
// the console and picked up by the scheduled job, or opened by the build
// itself when the schedule brings one round.
type Build struct {
	ID int64 `json:"id"`
	// RequestedBy is empty for the build nobody asked for: the schedule came
	// round and it was time.
	RequestedBy string     `json:"requestedBy,omitempty"`
	RequestedAt *time.Time `json:"requestedAt"`
	StartedAt   *time.Time `json:"startedAt"`
	FinishedAt  *time.Time `json:"finishedAt"`
	// Status is ok, error, or empty for a build still running or killed
	// before it could report.
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
	Note   string `json:"note,omitempty"`
}

// Waiting is a build asked for that nothing has started yet.
func (b Build) Waiting() bool { return b.StartedAt == nil }

// BuildState is what the console needs to say whether the figures on the
// dashboard were computed from what this deployment currently holds: when the
// last build ran and how it ended, whether one is waiting, and when the
// configuration and the rules it reads were last changed.
//
// The comparison between the last two and the build is the whole point. A
// rule saved after the last build has changed no figure yet, and until this
// was on the page the only way to know that was to ask whoever runs cron.
type BuildState struct {
	Last    *Build `json:"last"`
	Pending *Build `json:"pending"`
	// LastOKAt is when the most recent build that succeeded finished. Read
	// separately from Last, because a failed build does not undo the one
	// before it: the tables are still there, and still as old as this.
	LastOKAt      *time.Time `json:"lastOkAt"`
	RulesSavedAt  *time.Time `json:"rulesSavedAt"`
	ConfigSavedAt *time.Time `json:"configSavedAt"`
	// LastOKFrom is what that build was prepared from, by version, and Saved
	// is what is saved now. Whether the figures are current is whether the
	// two agree, not whether a save is older than the build's end: a rule
	// saved while a build ran is older than its end and was not read by it.
	// Nil for a build that recorded nothing, which the page compares by time.
	LastOKFrom *BuiltFrom `json:"lastOkFrom"`
	Saved      BuiltFrom  `json:"saved"`
}

// BuiltFrom names the inputs of one build: the saved configuration it was
// prepared from, the saved rules by name, and the moment it read the
// collected rows as of. Nil and absent where the build read a file instead.
type BuiltFrom struct {
	ConfigVersion *int64           `json:"configVersion"`
	RuleVersions  map[string]int64 `json:"ruleVersions"`
	ScansAsOf     *time.Time       `json:"scansAsOf,omitempty"`
}

// Builds is the record of transform runs, as the console reads and adds to it
// and as the transform step writes it.
type Builds struct {
	Pool *pgxpool.Pool
}

// buildFields is every column a Build is read from, in the order it is
// scanned. Taken with a table alias where the statement has one: a claim
// joins the row it is about to update against the one it picked, and both
// carry an id.
func buildFields(as string) string {
	return as + `id, coalesce(` + as + `requested_by, ''), ` + as + `requested_at, ` + as + `started_at, ` +
		as + `finished_at, coalesce(` + as + `status, ''), coalesce(` + as + `error_text, ''), ` + as + `note`
}

// Recent returns the most recent builds, newest first, including the ones
// still waiting to be picked up.
func (b *Builds) Recent(ctx context.Context, limit int) ([]Build, error) {
	rows, err := b.Pool.Query(ctx,
		`select `+buildFields("")+`
		   from raw.build_log
		  order by id desc
		  limit $1`, limit)
	if err != nil {
		return nil, fmt.Errorf("read builds: %w", err)
	}
	return collectBuilds(rows)
}

// Request records a build for the scheduled job to pick up. Like a collection
// run, nothing starts here: the api has no way to reach the container runtime
// and is not given one.
func (b *Builds) Request(ctx context.Context, by, note string) (Build, error) {
	var existing int64
	err := b.Pool.QueryRow(ctx,
		`select id from raw.build_log where started_at is null order by requested_at limit 1`).Scan(&existing)
	if err == nil {
		return Build{}, fmt.Errorf("a build is %w as #%d", ErrAlreadyQueued, existing)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return Build{}, fmt.Errorf("check queue: %w", err)
	}

	rows, err := b.Pool.Query(ctx,
		`insert into raw.build_log (requested_by, requested_at, note)
		 values ($1, now(), $2)
		 returning `+buildFields(""), by, note)
	if err != nil {
		return Build{}, fmt.Errorf("queue build: %w", err)
	}
	queued, err := collectBuilds(rows)
	if err != nil {
		return Build{}, err
	}
	return queued[0], nil
}

// Start opens the row a build reports against. It takes the oldest request
// waiting, so that a build the schedule happened to begin answers what
// somebody asked for rather than leaving them waiting for the next one; with
// nothing waiting it opens a row of its own.
//
// onlyRequested is the form the every-minute invocation uses: with nothing
// waiting it returns nil, and the caller exits without building.
func (b *Builds) Start(ctx context.Context, onlyRequested bool) (*Build, error) {
	rows, err := b.Pool.Query(ctx,
		`with next as (
		     select id from raw.build_log
		      where started_at is null
		      order by requested_at
		        for update skip locked
		      limit 1
		 )
		 update raw.build_log l
		    set started_at = now()
		   from next
		  where l.id = next.id
		 returning `+buildFields("l."))
	if err != nil {
		return nil, fmt.Errorf("claim build: %w", err)
	}
	claimed, err := collectBuilds(rows)
	if err != nil {
		return nil, err
	}
	if len(claimed) > 0 {
		return &claimed[0], nil
	}
	if onlyRequested {
		return nil, nil
	}

	rows, err = b.Pool.Query(ctx,
		`insert into raw.build_log (started_at) values (now()) returning `+buildFields(""))
	if err != nil {
		return nil, fmt.Errorf("open build: %w", err)
	}
	opened, err := collectBuilds(rows)
	if err != nil {
		return nil, err
	}
	return &opened[0], nil
}

// Pin fixes the reading of the collected rows a build works from. The
// moment comes from the database's own clock, because it is compared with
// the run log's timestamps, which that clock wrote. Every model of the build
// reads the scans complete by then and none that finished later, and the
// moment is kept with the build so that what it read can be said afterwards.
//
// What the build was prepared from is written with it: the console compares
// these versions with what is saved to say whether the figures are current.
func (b *Builds) Pin(ctx context.Context, id int64, from BuiltFrom) (time.Time, error) {
	rules := from.RuleVersions
	if rules == nil {
		rules = map[string]int64{}
	}
	var asOf time.Time
	err := b.Pool.QueryRow(ctx,
		`update raw.build_log
		    set scans_as_of = now(), config_version = $2, rule_versions = $3
		  where id = $1
		 returning scans_as_of`, id, from.ConfigVersion, rules).Scan(&asOf)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, fmt.Errorf("build %d: no such build", id)
	}
	if err != nil {
		return time.Time{}, fmt.Errorf("pin build %d: %w", id, err)
	}
	return asOf, nil
}

// Now is the database's clock, for a build that has no row to pin and still
// reads one set of scans throughout.
func (b *Builds) Now(ctx context.Context) (time.Time, error) {
	var now time.Time
	if err := b.Pool.QueryRow(ctx, `select now()`).Scan(&now); err != nil {
		return time.Time{}, fmt.Errorf("read the clock: %w", err)
	}
	return now, nil
}

// Finish records how a build ended. One that dies without getting here keeps
// a null status, which reads as never reported back — the same thing a killed
// collection leaves behind.
func (b *Builds) Finish(ctx context.Context, id int64, buildErr error) error {
	status, text := "ok", ""
	if buildErr != nil {
		status, text = "error", buildErr.Error()
	}
	if _, err := b.Pool.Exec(ctx,
		`update raw.build_log
		    set finished_at = now(), status = $2, error_text = nullif($3, '')
		  where id = $1`, id, status, text); err != nil {
		return fmt.Errorf("finish build: %w", err)
	}
	return nil
}

// State reads what the page says about how current the figures are.
func (b *Builds) State(ctx context.Context) (BuildState, error) {
	var state BuildState

	rows, err := b.Pool.Query(ctx,
		`select `+buildFields("")+`
		   from raw.build_log
		  where started_at is not null
		  order by started_at desc
		  limit 1`)
	if err != nil {
		return state, fmt.Errorf("read the last build: %w", err)
	}
	last, err := collectBuilds(rows)
	if err != nil {
		return state, err
	}
	if len(last) > 0 {
		state.Last = &last[0]
	}

	rows, err = b.Pool.Query(ctx,
		`select `+buildFields("")+`
		   from raw.build_log
		  where started_at is null
		  order by requested_at
		  limit 1`)
	if err != nil {
		return state, fmt.Errorf("read the waiting build: %w", err)
	}
	pending, err := collectBuilds(rows)
	if err != nil {
		return state, err
	}
	if len(pending) > 0 {
		state.Pending = &pending[0]
	}

	// One query for the three times the band compares, because each is a
	// single indexed read and three round trips on a page load is two more
	// than this deserves.
	if err := b.Pool.QueryRow(ctx,
		`select (select max(finished_at) from raw.build_log where status = 'ok'),
		        (select max(saved_at) from raw.source_rule),
		        (select max(saved_at) from raw.source_config)`).
		Scan(&state.LastOKAt, &state.RulesSavedAt, &state.ConfigSavedAt); err != nil {
		return state, fmt.Errorf("read what the last build was built from: %w", err)
	}

	// What the last good build read, and what is saved now. The build's
	// row says nothing for one that ran before this was recorded, and the
	// page then falls back to comparing times.
	var recorded bool
	var from BuiltFrom
	if err := b.Pool.QueryRow(ctx,
		`select rule_versions is not null, config_version, coalesce(rule_versions, '{}'), scans_as_of
		   from raw.build_log
		  where status = 'ok'
		  order by finished_at desc
		  limit 1`).Scan(&recorded, &from.ConfigVersion, &from.RuleVersions, &from.ScansAsOf); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return state, fmt.Errorf("read what the last build was built from: %w", err)
	}
	if recorded {
		state.LastOKFrom = &from
	}
	if err := b.Pool.QueryRow(ctx,
		`select (select max(version) from raw.source_config),
		        (select coalesce(jsonb_object_agg(rule, version), '{}')
		           from (select distinct on (rule) rule, version
		                   from raw.source_rule
		                  order by rule, version desc) current)`).
		Scan(&state.Saved.ConfigVersion, &state.Saved.RuleVersions); err != nil {
		return state, fmt.Errorf("read what is saved: %w", err)
	}
	return state, nil
}

func collectBuilds(rows pgx.Rows) ([]Build, error) {
	defer rows.Close()
	var out []Build
	for rows.Next() {
		var b Build
		if err := rows.Scan(&b.ID, &b.RequestedBy, &b.RequestedAt, &b.StartedAt,
			&b.FinishedAt, &b.Status, &b.Error, &b.Note); err != nil {
			return nil, fmt.Errorf("read build: %w", err)
		}
		out = append(out, b)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read build: %w", err)
	}
	return out, nil
}
