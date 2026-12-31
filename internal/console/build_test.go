package console

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"xdos/internal/db"
)

// A build is asked for by one machine and run by another, so what matters is
// what the database enforces between them: one request at a time, claimed
// once however many builds start, and a build nobody asked for recorded all
// the same. None of it holds without a server.
func testBuilds(t *testing.T) *Builds {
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
	if _, err := pool.Exec(ctx, `truncate raw.build_log`); err != nil {
		t.Fatalf("reset: %v", err)
	}
	return &Builds{Pool: pool}
}

func TestAskedForBuildIsClaimedOnce(t *testing.T) {
	builds := testBuilds(t)
	ctx := context.Background()

	asked, err := builds.Request(ctx, "operator", "changed the revenue accounts")
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if !asked.Waiting() || asked.RequestedBy != "operator" {
		t.Fatalf("queued %+v", asked)
	}

	// A second ask while the first waits would build twice over the same
	// rows, the second reading what the first has just written.
	if _, err := builds.Request(ctx, "somebody else", ""); !errors.Is(err, ErrAlreadyQueued) {
		t.Fatalf("second request: %v", err)
	}

	claimed, err := builds.Start(ctx, true)
	if err != nil || claimed == nil {
		t.Fatalf("start: %v %+v", err, claimed)
	}
	if claimed.ID != asked.ID || claimed.StartedAt == nil {
		t.Fatalf("claimed %+v", claimed)
	}

	// The every-minute invocation, with nothing left waiting: it builds
	// nothing rather than building on its own initiative.
	next, err := builds.Start(ctx, true)
	if err != nil || next != nil {
		t.Fatalf("second claim: %v %+v", err, next)
	}

	if err := builds.Finish(ctx, claimed.ID, nil); err != nil {
		t.Fatalf("finish: %v", err)
	}
	state, err := builds.State(ctx)
	if err != nil {
		t.Fatalf("state: %v", err)
	}
	if state.Last == nil || state.Last.Status != "ok" || state.LastOKAt == nil {
		t.Fatalf("state %+v", state)
	}
	if state.Pending != nil {
		t.Fatalf("still pending: %+v", state.Pending)
	}
}

// The moment a build reads the collected rows as of is kept with the build,
// and comes from the database's clock, which wrote the run log it is
// compared with.
func TestPinningABuildRecordsWhatItReadsAsOf(t *testing.T) {
	builds := testBuilds(t)
	ctx := context.Background()

	build, err := builds.Start(ctx, false)
	if err != nil || build == nil {
		t.Fatalf("start: %v", err)
	}
	version := int64(3)
	asOf, err := builds.Pin(ctx, build.ID, BuiltFrom{ConfigVersion: &version, RuleVersions: map[string]int64{"cfg_account_map": 5}})
	if err != nil {
		t.Fatalf("pin: %v", err)
	}
	var stored *time.Time
	if err := builds.Pool.QueryRow(ctx,
		`select scans_as_of from raw.build_log where id = $1`, build.ID).Scan(&stored); err != nil {
		t.Fatalf("read: %v", err)
	}
	if stored == nil || !stored.Equal(asOf) {
		t.Fatalf("stored %v, pinned %v", stored, asOf)
	}
	if build.StartedAt == nil || asOf.Before(*build.StartedAt) {
		t.Fatalf("pinned to %v, before the build started at %v", asOf, build.StartedAt)
	}
	if _, err := builds.Pin(ctx, build.ID+1000, BuiltFrom{}); err == nil {
		t.Fatal("pinned a build that does not exist")
	}

	// Once the build succeeds, what it was prepared from is what the state
	// compares with what is saved now.
	if err := builds.Finish(ctx, build.ID, nil); err != nil {
		t.Fatalf("finish: %v", err)
	}
	state, err := builds.State(ctx)
	if err != nil {
		t.Fatalf("state: %v", err)
	}
	if state.LastOKFrom == nil || state.LastOKFrom.ConfigVersion == nil || *state.LastOKFrom.ConfigVersion != 3 ||
		state.LastOKFrom.RuleVersions["cfg_account_map"] != 5 || state.LastOKFrom.ScansAsOf == nil {
		t.Fatalf("built from %+v", state.LastOKFrom)
	}
	var savedConfig *int64
	var savedRules int
	if err := builds.Pool.QueryRow(ctx,
		`select (select max(version) from raw.source_config), (select count(distinct rule) from raw.source_rule)`).
		Scan(&savedConfig, &savedRules); err != nil {
		t.Fatalf("read what is saved: %v", err)
	}
	if (savedConfig == nil) != (state.Saved.ConfigVersion == nil) ||
		(savedConfig != nil && *savedConfig != *state.Saved.ConfigVersion) || len(state.Saved.RuleVersions) != savedRules {
		t.Fatalf("saved %+v, database has config %v and %d rules", state.Saved, savedConfig, savedRules)
	}
}

// A build from before its inputs were recorded says nothing about them, and
// the page compares by time as it did before.
func TestABuildThatRecordedNoInputsLeavesThemUnsaid(t *testing.T) {
	builds := testBuilds(t)
	ctx := context.Background()
	build, err := builds.Start(ctx, false)
	if err != nil || build == nil {
		t.Fatalf("start: %v", err)
	}
	if err := builds.Finish(ctx, build.ID, nil); err != nil {
		t.Fatalf("finish: %v", err)
	}
	state, err := builds.State(ctx)
	if err != nil {
		t.Fatalf("state: %v", err)
	}
	if state.LastOKFrom != nil {
		t.Fatalf("built from %+v, but the build recorded nothing", state.LastOKFrom)
	}
}

func TestScheduledBuildRecordsItselfAndKeepsTheLastGoodOne(t *testing.T) {
	builds := testBuilds(t)
	ctx := context.Background()

	good, err := builds.Start(ctx, false)
	if err != nil || good == nil {
		t.Fatalf("start: %v", err)
	}
	if good.RequestedBy != "" || good.RequestedAt != nil {
		t.Fatalf("nobody asked for this one: %+v", good)
	}
	if err := builds.Finish(ctx, good.ID, nil); err != nil {
		t.Fatalf("finish: %v", err)
	}

	bad, err := builds.Start(ctx, false)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if err := builds.Finish(ctx, bad.ID, errors.New("the build exited with status 1")); err != nil {
		t.Fatalf("finish: %v", err)
	}

	state, err := builds.State(ctx)
	if err != nil {
		t.Fatalf("state: %v", err)
	}
	// A failed build does not undo the one before it: the tables are still
	// there, and still as old as the last one that worked.
	if state.Last == nil || state.Last.ID != bad.ID || state.Last.Status != "error" {
		t.Fatalf("last %+v", state.Last)
	}
	if state.LastOKAt == nil || good.StartedAt == nil || state.LastOKAt.Before(*good.StartedAt) {
		t.Fatalf("last ok %+v", state.LastOKAt)
	}

	recent, err := builds.Recent(ctx, 10)
	if err != nil || len(recent) != 2 || recent[0].ID != bad.ID {
		t.Fatalf("recent %v %+v", err, recent)
	}
}
