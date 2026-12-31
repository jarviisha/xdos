// Command xdos is the single binary a deployment runs: it collects from the
// source system, serves the api, and checks its own configuration.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
)

const usage = `xdos — analytics layer over an external business system

usage:
  xdos etl [--full] [--entity <name>[,<name>...]]
  xdos serve
  xdos user add --user <name> --scope <scope> [--stdin]
  xdos user list
  xdos user rm --user <name>
  xdos source validate --config <path>
  xdos source conform --source <name> [--root <path>]
  xdos dbt gen --config <path> --out <dir> [--check]
  xdos dbt prepare --out <dir> [--config <path>]
  xdos dbt start [--if-requested] [--note <text>]
  xdos dbt finish --id <n> [--exit <status>] [--error <text>]
  xdos config import --config <path> [--note <text>]
  xdos config export --out <dir>
  xdos config show
  xdos rls verify --tenant <name> [--root <path>] [--env] [--db] [--cube]

  etl             collect from the configured source into raw storage
  serve           authenticate users, sign query tokens, report data freshness
  user            manage the accounts that sign in
  source validate check a source configuration before a scheduled run uses it
  source conform  check that a source provides what the cockpit requires, and claims what it has
  dbt gen         generate staging models from a source configuration
  dbt prepare     write one build's inputs from the configuration in force
  dbt start       open the row a transform run reports against, claiming what the console asked for
  dbt finish      record how that run ended
  config          move this deployment's configuration between its database and a file
  rls verify      check the settings that decide who can see which rows
`

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))

	// Signals reach every command: a collection run must be interruptible,
	// and a killed run has to be able to close its own log entry.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx, os.Args[1:]); err != nil {
		var exit exitError
		if errors.As(err, &exit) {
			// A status with nothing to say is a command that found nothing
			// to do. It runs every minute from cron, and a blank line a
			// minute is how a log stops being read.
			if exit.msg != "" {
				fmt.Fprintln(os.Stderr, exit.Error())
			}
			os.Exit(exit.code)
		}
		// Printed plainly rather than through the logger: these messages
		// list every problem at once, and log formatting turns that list
		// into one escaped line.
		fmt.Fprintln(os.Stderr, "xdos: "+err.Error())
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return exitError{code: 2, msg: usage}
	}

	switch args[0] {
	case "etl":
		return runETL(ctx, args[1:])
	case "serve":
		return runServe(ctx, args[1:])
	case "user":
		return runUser(ctx, args[1:])
	case "source":
		return runSource(args[1:])
	case "dbt":
		return runDBT(ctx, args[1:])
	case "config":
		return runConfig(ctx, args[1:])
	case "rls":
		return runRLS(args[1:])
	case "help", "-h", "--help":
		fmt.Print(usage)
		return nil
	default:
		return exitError{code: 2, msg: fmt.Sprintf("unknown command %q\n\n%s", args[0], usage)}
	}
}

// exitError carries an exit code, so callers such as cron and CI can tell a
// misuse from a failed run.
type exitError struct {
	code int
	msg  string
}

func (e exitError) Error() string { return e.msg }
