package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"xdos/internal/alert"
	"xdos/internal/config"
	"xdos/internal/console"
	"xdos/internal/db"
	"xdos/internal/ingest"
	"xdos/internal/source"
	"xdos/internal/source/decl"
)

// maxClaimsPerInvocation bounds one claiming invocation. An operator who asks
// for four entities gets all four from the next scheduled call rather than one
// a minute; a queue being fed faster than it drains still ends this process,
// so the next call starts from a clean slate and a stuck run has an exit code.
const maxClaimsPerInvocation = 10

func runETL(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("etl", flag.ContinueOnError)
	full := fs.Bool("full", false, "walk the source from the beginning, ignoring the stored position")
	entities := fs.String("entity", "", "comma-separated entities to collect; default is everything the source supplies")
	claim := fs.Bool("claim", false, "run what the console has asked for, if anything, instead of a scheduled walk")
	if err := fs.Parse(args); err != nil {
		return exitError{code: 2, msg: err.Error()}
	}
	// A claiming run takes what to collect from the request it claims.
	// Accepting both would mean silently ignoring one of them, and the one
	// ignored would be the operator's.
	if *claim && (*full || strings.TrimSpace(*entities) != "") {
		return exitError{code: 2, msg: "--claim takes what to collect from the request; do not pass --full or --entity with it"}
	}

	selected, err := parseEntities(*entities)
	if err != nil {
		return exitError{code: 2, msg: err.Error()}
	}

	cfg, err := config.LoadETL()
	if err != nil {
		return err
	}

	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	if err := db.ApplySchema(ctx, pool); err != nil {
		return err
	}

	// Where a failure is reported, if this deployment asked to be told. The
	// console shows the same failure, but only to somebody who opens it.
	notify := &alert.Notifier{URL: cfg.AlertWebhook, Deployment: cfg.Tenant}

	if *claim {
		return runClaimed(ctx, cfg, pool, notify)
	}

	src, err := openSource(ctx, cfg, pool)
	if err != nil {
		reportFailure(ctx, notify, "the scheduled run", err)
		return err
	}
	defer closeSource(src)

	err = walk(ctx, src, pool, ingest.Options{Entities: selected, Full: *full})
	reportFailure(ctx, notify, "the scheduled run", err)
	return err
}

// runClaimed performs the runs an operator asked for through the console, and
// records how each ended against the request that asked for it. Finding
// nothing to do is the ordinary outcome: this is called on a schedule, and
// most calls find an empty queue.
//
// A request that fails does not stop the ones behind it — one entity's
// endpoint being down is no reason to skip the rest — but every failure is
// returned, so the invocation still exits non-zero for whatever watches it.
func runClaimed(ctx context.Context, cfg config.ETL, pool *pgxpool.Pool, notify *alert.Notifier) error {
	store := &console.Store{Pool: pool}

	var src source.Source
	defer func() {
		if src != nil {
			closeSource(src)
		}
	}()

	var failures []error
	for claimed := 0; claimed < maxClaimsPerInvocation; claimed++ {
		request, err := store.Claim(ctx)
		if err != nil {
			return errors.Join(append(failures, err)...)
		}
		if request == nil {
			if claimed == 0 {
				// Debug, not info: this runs on a schedule measured in
				// minutes and finds nothing almost every time. At info it
				// would bury the lines that matter under its own.
				slog.Debug("no run requested")
			}
			break
		}
		slog.Info("run claimed", "id", request.ID, "by", request.RequestedBy,
			"entities", request.Entities, "full", request.Full)

		runErr := serveRequest(ctx, cfg, pool, &src, *request)
		reportFailure(ctx, notify, fmt.Sprintf("request %d, asked for by %s", request.ID, request.RequestedBy), runErr)
		// Recorded even when the run was cancelled: a request left with no
		// outcome reads as one that never reported back, and an operator
		// looking at the page needs to see the reason instead.
		if err := store.Finish(context.WithoutCancel(ctx), request.ID, runErr); err != nil {
			slog.Error("recording run outcome", "id", request.ID, "error", err)
		}
		if runErr != nil {
			slog.Error("requested run failed", "id", request.ID, "error", runErr)
			failures = append(failures, fmt.Errorf("request %d: %w", request.ID, runErr))
		}
		if ctx.Err() != nil {
			break
		}
	}
	return errors.Join(failures...)
}

// serveRequest walks what one request asked for, opening the source on the
// first request that needs it: an invocation that finds an empty queue must
// not dial the source system at all.
func serveRequest(ctx context.Context, cfg config.ETL, pool *pgxpool.Pool, src *source.Source, request console.Request) error {
	selected, err := parseEntities(strings.Join(request.Entities, ","))
	if err != nil {
		return err
	}
	if *src == nil {
		opened, err := openSource(ctx, cfg, pool)
		if err != nil {
			return err
		}
		*src = opened
	}
	return walk(ctx, *src, pool, ingest.Options{Entities: selected, Full: request.Full})
}

// walk performs one run and reports how long it took, whichever way it ended.
func walk(ctx context.Context, src source.Source, pool *pgxpool.Pool, opts ingest.Options) error {
	started := time.Now()
	slog.Info("run started", "source", src.Name(), "full", opts.Full)

	runner := &ingest.Runner{Pool: pool, Log: slog.Default()}
	if err := runner.Run(ctx, src, opts); err != nil {
		return fmt.Errorf("run failed after %s: %w", time.Since(started).Round(time.Millisecond), err)
	}

	slog.Info("run finished", "source", src.Name(), "took", time.Since(started).Round(time.Millisecond))
	return nil
}

func closeSource(src source.Source) {
	if err := source.Close(src); err != nil {
		slog.Warn("closing source", "source", src.Name(), "error", err)
	}
}

// openSource builds the source this deployment collects from. The paths meet
// here rather than inside the source package: the interpreter is built on that
// package, so the package cannot reach back into it without a cycle.
//
// A configuration saved from the console is what the deployment runs on; the
// file named by the environment is the fallback, and the starting point before
// anything has been saved. Which one was used is logged, because a run that
// took the wrong one would still collect, and would collect the wrong thing
// without saying so.
func openSource(ctx context.Context, cfg config.ETL, pool *pgxpool.Pool) (source.Source, error) {
	configs := &console.Configs{Pool: pool}
	stored, err := configs.Current(ctx)
	if err != nil {
		return nil, err
	}
	if stored == nil && cfg.SourceConfig == "" {
		if cfg.SourceName == "" {
			return nil, errors.New(
				"this deployment has no source configuration: open the console and describe the system to collect from, or import one with xdos config import")
		}
		return source.Open(cfg.SourceName)
	}

	var declared *decl.Config
	var origin string
	if stored != nil {
		origin = fmt.Sprintf("saved configuration, version %d", stored.Version)
		declared, err = decl.Parse([]byte(stored.Body))
	} else {
		origin = cfg.SourceConfig
		declared, err = decl.Load(cfg.SourceConfig)
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", origin, err)
	}
	slog.Info("source configuration", "from", origin)

	// A stored value stands in for an environment variable of the same name,
	// so a deployment can be given a credential from the console without a
	// shell on the host. The environment is still read for anything the
	// console has not been given.
	sealer, err := console.NewSealer(cfg.SecretKey, cfg.SecretKeyOld)
	if err != nil {
		return nil, err
	}
	secrets, err := (&console.Secrets{Pool: pool, Sealer: sealer}).Lookup(ctx)
	if err != nil {
		return nil, err
	}
	getenv := func(name string) string {
		if value, ok := secrets[name]; ok {
			return value
		}
		return os.Getenv(name)
	}

	if err := declared.Resolve(getenv); err != nil {
		return nil, fmt.Errorf("%s: %w", origin, err)
	}
	if err := declared.Validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", origin, err)
	}
	// The name is stored on every row this run writes, and it is fixed by the
	// first configuration this deployment ever saved. A later one naming
	// another system would split one history across two names, and nothing
	// downstream would report it.
	collectsAs, err := DeploymentSource(ctx, configs)
	if err != nil {
		return nil, err
	}
	if collectsAs == "" {
		collectsAs = cfg.SourceName
	}
	if collectsAs != "" && declared.Name != collectsAs {
		return nil, fmt.Errorf("%s describes source %q but this deployment collects as %q",
			origin, declared.Name, collectsAs)
	}
	return decl.Open(declared)
}

func parseEntities(list string) ([]source.Entity, error) {
	if strings.TrimSpace(list) == "" {
		return nil, nil
	}
	var out []source.Entity
	for _, name := range strings.Split(list, ",") {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		entity, err := source.ParseEntity(name)
		if err != nil {
			return nil, err
		}
		out = append(out, entity)
	}
	return out, nil
}

// reportFailure tells whoever this deployment said to tell. A run that worked
// says nothing: an alert that arrives when everything is fine is an alert
// nobody reads when it is not.
//
// Failing to send is logged and no more. The run has already happened, and a
// deployment whose webhook is down should not also have a failed run it did
// not have.
func reportFailure(ctx context.Context, notify *alert.Notifier, subject string, runErr error) {
	if runErr == nil || !notify.Configured() {
		return
	}
	if err := notify.Failed(ctx, "collection", subject, runErr.Error()); err != nil {
		slog.Error("reporting a failed run", "error", err)
	}
}
