package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/jackc/pgx/v5/pgconn"

	"xdos/internal/config"
	"xdos/internal/console"
	"xdos/internal/db"
	"xdos/internal/dbtgen"
	"xdos/internal/source/decl"
)

// runDBT generates the staging models a source configuration declares in
// full. It reads the configuration and the recorded responses beside it, and
// nothing else: no seed, no environment — so it runs first in a pipeline and
// in CI on a machine that holds no secret.
//
// With --stored it reads instead the configuration this deployment has saved
// for itself, which is the one the collector runs on. That is the only reader
// here that needs a database, and it is how a mapping changed from the
// console reaches the model that is built.
func runDBT(ctx context.Context, args []string) error {
	if len(args) > 0 {
		switch args[0] {
		case "prepare":
			return runPrepare(ctx, args[1:])
		case "start":
			return runBuildStart(ctx, args[1:])
		case "finish":
			return runBuildFinish(ctx, args[1:])
		}
	}
	const use = "usage: xdos dbt gen --config <path> --out <dir> [--stored] [--check]\n       xdos dbt prepare --out <dir> [--config <path>]"
	fs := flag.NewFlagSet("dbt gen", flag.ContinueOnError)
	configPath := fs.String("config", "", "source configuration to generate from, and the folder the recorded responses are read from")
	out := fs.String("out", "", "directory to write generated models into")
	check := fs.Bool("check", false, "write nothing; fail if the directory differs from what would be generated")
	stored := fs.Bool("stored", false, "generate from the configuration saved in this deployment's database, falling back to the file when none is saved")
	if len(args) == 0 || args[0] != "gen" {
		return exitError{code: 2, msg: use}
	}
	if err := fs.Parse(args[1:]); err != nil {
		return exitError{code: 2, msg: err.Error()}
	}
	if *configPath == "" || *out == "" {
		return exitError{code: 2, msg: use}
	}
	if *stored && *check {
		return exitError{code: 2, msg: "xdos dbt gen: --check compares the repository with its own configuration file, and has nothing to say about a saved one"}
	}

	body, origin, _, err := configBody(ctx, *configPath, *stored)
	if err != nil {
		return exitError{code: 1, msg: "xdos dbt gen: " + err.Error()}
	}
	cfg, err := decl.Parse(body)
	if err != nil {
		return exitError{code: 1, msg: "xdos dbt gen: " + err.Error()}
	}
	if err := cfg.Validate(); err != nil {
		return exitError{code: 1, msg: "xdos dbt gen: " + err.Error()}
	}

	models, err := dbtgen.PlanFrom(cfg, *configPath, origin)
	if err != nil {
		return exitError{code: 1, msg: "xdos dbt gen: " + err.Error()}
	}

	// The hand-written models are the source's own, beside its configuration,
	// wherever the generated ones are being put.
	written := filepath.Join(filepath.Dir(*configPath), "models", "staging")

	actions, err := dbtgen.Write(*out, written, models, *check)
	if err != nil {
		return exitError{code: 1, msg: "xdos dbt gen: " + err.Error()}
	}

	fmt.Printf("xdos dbt gen --out %s\n  from %s\n\n", *out, origin)
	differs := 0
	for _, a := range actions {
		switch a.Kind {
		case "kept":
			fmt.Printf("  - %-28s hand-written model kept, nothing generated\n", a.File)
		case "unchanged":
			fmt.Printf("  ✓ %-28s unchanged\n", a.File)
		case "written", "removed":
			differs++
			if *check {
				fmt.Printf("  ✗ %-28s would be %s\n", a.File, a.Kind)
			} else {
				fmt.Printf("  ✓ %-28s %s\n", a.File, a.Kind)
			}
		}
	}
	if len(actions) == 0 {
		fmt.Println("  - no entity declares fields; nothing to generate")
	}
	if *check && differs > 0 {
		return exitError{code: 1, msg: fmt.Sprintf("xdos dbt gen: %d generated file(s) differ from the configuration; run without --check and commit", differs)}
	}
	return nil
}

// errNoConfiguration is the answer when this machine names neither a database
// to read a saved configuration from nor a file to fall back to. It is a
// condition rather than a fault: it is what the fixtures look like.
var errNoConfiguration = errors.New("no configuration: neither a database nor a file names one")

// neverCollected reports the error a database without the storage schema
// gives back: the table the configuration lives in is not there yet.
func neverCollected(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "42P01"
}

// configBody is the configuration to generate from, what the generated
// header names as its origin, and the saved version it is — nil for a file.
//
// A deployment that has saved nothing runs on its file, and so does the
// generator: the fallback here is the collector's own, so the model that is
// built and the rows that are collected can never come from two different
// configurations.
func configBody(ctx context.Context, path string, stored bool) (body []byte, origin string, version *int64, err error) {
	// No database named at all is the machine that has none: CI, and a
	// developer building the fixtures. A database named and unreachable is
	// not the same thing and is not treated as one — falling back there would
	// build yesterday's file while somebody believes they are building what
	// they saved.
	if !stored || (os.Getenv(config.DatabaseURL) == "" && path != "") {
		read, err := os.ReadFile(path)
		return read, filepath.ToSlash(path), nil, err
	}
	if path == "" && os.Getenv(config.DatabaseURL) == "" {
		return nil, "", nil, errNoConfiguration
	}

	cfg, err := config.LoadDatabase()
	if err != nil {
		return nil, "", nil, err
	}
	pool, err := db.Open(ctx, cfg.URL)
	if err != nil {
		return nil, "", nil, err
	}
	defer pool.Close()

	saved, err := (&console.Configs{Pool: pool}).Current(ctx)
	if neverCollected(err) {
		// A database the collector has never run against has no storage
		// schema at all, so it can hold no saved configuration. That is not
		// a fault to report: it is what a scratch database looks like, and
		// what the fixtures build on.
		saved, err = nil, nil
	}
	if err != nil {
		return nil, "", nil, err
	}
	if saved == nil && path == "" {
		return nil, "", nil, errNoConfiguration
	}
	if saved == nil {
		read, err := os.ReadFile(path)
		return read, filepath.ToSlash(path), nil, err
	}
	return []byte(saved.Body), fmt.Sprintf("the configuration saved in this deployment, version %d", saved.Version), &saved.Version, nil
}
