package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"strconv"

	"xdos/internal/alert"
	"xdos/internal/config"
	"xdos/internal/console"
)

// nothingWaiting is the exit status of `xdos dbt start --if-requested` when
// no build has been asked for. A status of its own, because the caller is a
// shell script run every minute: it has to tell "nothing to do" from "this
// failed" without reading the output.
const nothingWaiting = 3

// runBuildStart opens the row a build reports against, and prints its id for
// the script that will report. It takes the oldest request waiting, so a
// build the schedule happened to begin answers what somebody asked for.
//
// A machine with no database is the fixtures and CI: there is no deployment
// to record a build for, so it prints nothing and succeeds. The script then
// has no id and skips the report, which is the whole of the handling.
func runBuildStart(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("dbt start", flag.ContinueOnError)
	ifRequested := fs.Bool("if-requested", false,
		fmt.Sprintf("build only what the console asked for; exit %d when nothing is waiting", nothingWaiting))
	note := fs.String("note", "", "what this build is for, kept with it")
	if err := fs.Parse(args); err != nil {
		return exitError{code: 2, msg: err.Error()}
	}

	pool, closePool, err := openPoolIfNamed(ctx)
	if err != nil {
		return exitError{code: 1, msg: "xdos dbt start: " + err.Error()}
	}
	defer closePool()
	if pool == nil {
		if *ifRequested {
			// Nothing can have been asked for where nothing can be saved.
			return exitError{code: nothingWaiting}
		}
		return nil
	}

	builds := &console.Builds{Pool: pool}
	build, err := builds.Start(ctx, *ifRequested)
	if err != nil {
		return exitError{code: 1, msg: "xdos dbt start: " + err.Error()}
	}
	if build == nil {
		// Nothing waiting is what most invocations of this form find, and it
		// runs every minute: saying so would be a line a minute in a log
		// somebody has to keep reading.
		return exitError{code: nothingWaiting}
	}
	if *note != "" && build.Note == "" {
		build.Note = *note
	}
	fmt.Println(build.ID)
	return nil
}

// runBuildFinish records how a build ended. The exit status of dbt is what it
// is given: the output of a failed build is thousands of lines and belongs in
// the log the operator already has, while what this table answers is whether
// the figures on the dashboard came from a build that worked.
func runBuildFinish(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("dbt finish", flag.ContinueOnError)
	id := fs.Int64("id", 0, "the build, as `xdos dbt start` printed it")
	exit := fs.Int("exit", 0, "the exit status of the build")
	text := fs.String("error", "", "what went wrong, when there is more to say than the status")
	if err := fs.Parse(args); err != nil {
		return exitError{code: 2, msg: err.Error()}
	}
	if *id <= 0 {
		return exitError{code: 2, msg: "usage: xdos dbt finish --id <n> [--exit <status>] [--error <text>]"}
	}

	pool, closePool, err := openPoolIfNamed(ctx)
	if err != nil {
		return exitError{code: 1, msg: "xdos dbt finish: " + err.Error()}
	}
	defer closePool()
	if pool == nil {
		return nil
	}
	cfg, err := config.LoadETL()
	if err != nil {
		return err
	}

	var buildErr error
	switch {
	case *text != "":
		buildErr = errors.New(*text)
	case *exit != 0:
		buildErr = errors.New("the build exited with status " + strconv.Itoa(*exit))
	}
	if err := (&console.Builds{Pool: pool}).Finish(ctx, *id, buildErr); err != nil {
		return exitError{code: 1, msg: "xdos dbt finish: " + err.Error()}
	}

	// A build that failed is the one an operator has to hear about without
	// opening a page: nothing on the dashboard changes, and nothing says why.
	if buildErr != nil {
		notify := &alert.Notifier{URL: cfg.AlertWebhook, Deployment: cfg.Tenant}
		if err := notify.Failed(ctx, "build", fmt.Sprintf("build %d", *id), buildErr.Error()); err != nil {
			slog.Error("reporting a failed build", "error", err)
		}
	}
	return nil
}
