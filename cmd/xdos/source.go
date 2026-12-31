package main

import (
	"flag"
	"fmt"
	"sort"
	"strings"

	"xdos/internal/contract"
	"xdos/internal/source/decl"
)

// runSource checks a source before a scheduled run depends on it: validate
// reads its configuration, conform reads its place in the dbt project. Both
// read no secrets and open no connection, so they can run in CI on a machine
// that holds neither — a check that needs production credentials is a check
// nobody runs.
func runSource(args []string) error {
	const use = "usage: xdos source validate --config <path>\n       xdos source conform --source <name> [--root <path>]"
	if len(args) == 0 {
		return exitError{code: 2, msg: use}
	}
	switch args[0] {
	case "validate":
		return runSourceValidate(args[1:])
	case "conform":
		return runSourceConform(args[1:])
	}
	return exitError{code: 2, msg: use}
}

// runSourceConform is the acceptance gate: a source is in the project only if
// it provides every mandatory entity, and what it says it provides is what it
// has models for.
func runSourceConform(args []string) error {
	fs := flag.NewFlagSet("source conform", flag.ContinueOnError)
	name := fs.String("source", "", "source name, looked for in the fixtures and in this deployment's own folder")
	from := fs.String("from", "", "the source folder outright: source.yml, models/staging and seeds; how a deployment checks its own")
	root := fs.String("root", ".", "repository root, for the contract and the project it is checked against")
	if err := fs.Parse(args); err != nil {
		return exitError{code: 2, msg: err.Error()}
	}
	if *name == "" && *from == "" {
		return exitError{code: 2, msg: "usage: xdos source conform --source <name> | --from <dir> [--root <path>]"}
	}
	folder := *from
	if folder == "" {
		folder = contract.SourceFolder(*root, *name)
	}

	checks, err := contract.ConformFolder(*root, folder)
	if err != nil {
		return exitError{code: 1, msg: err.Error()}
	}
	fmt.Printf("xdos source conform --source %s\n\n", *name)
	failed := 0
	for _, c := range checks {
		if c.OK {
			fmt.Printf("  ✓ %s\n", c.Name)
			continue
		}
		failed++
		fmt.Printf("  ✗ %s: %s\n", c.Name, c.Detail)
	}
	fmt.Println()
	if failed > 0 {
		return exitError{code: 1, msg: fmt.Sprintf("%d of %d checks failed: %s is not accepted", failed, len(checks), *name)}
	}
	fmt.Printf("  %d checks passed: %s is accepted\n", len(checks), *name)
	return nil
}

func runSourceValidate(args []string) error {
	fs := flag.NewFlagSet("source validate", flag.ContinueOnError)
	path := fs.String("config", "", "source configuration to check")
	if err := fs.Parse(args); err != nil {
		return exitError{code: 2, msg: err.Error()}
	}
	if *path == "" {
		return exitError{code: 2, msg: "usage: xdos source validate --config <path>"}
	}

	cfg, err := decl.Load(*path)
	if err != nil {
		return exitError{code: 1, msg: err.Error()}
	}

	fmt.Printf("xdos source validate --config %s\n\n", *path)
	if err := cfg.Validate(); err != nil {
		fmt.Printf("  ✗ %v\n", err)
		return exitError{code: 1, msg: "configuration is not usable"}
	}

	// A sql system is named by its driver, never by its dsn: the dsn is
	// the credential, and this output goes into CI logs.
	if cfg.Kind == "sql" {
		fmt.Printf("  ✓ %s (%s) → %s\n", cfg.Name, cfg.Kind, cfg.Driver)
	} else {
		fmt.Printf("  ✓ %s (%s) → %s\n", cfg.Name, cfg.Kind, cfg.BaseURL)
	}

	names := make([]string, 0, len(cfg.Entities))
	for name := range cfg.Entities {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		entity := cfg.Entities[name]
		if cfg.Kind == "sql" {
			fmt.Printf("  ✓ %-12s keyset %s from %v, %d a page, %s\n", name, entity.CursorFields, entity.CursorStart, entity.PageSize, walkOf(entity))
			continue
		}
		fmt.Printf("  ✓ %-9s %-22s %s, %s\n", name, entity.Path, entity.Pagination.Kind, walkOf(entity))
	}

	// Named, never printed with their values: this output goes into CI logs.
	if refs := cfg.EnvRefs(); len(refs) > 0 {
		fmt.Printf("\n  environment must supply: %v\n", refs)
	}

	// Whether records_path and id_field name anything real can only be
	// answered against a recorded response. An entity without one is reported
	// as unverified rather than passed over, because a check nobody notices
	// did not run is worse than no check.
	checked, err := cfg.CheckRecorded(*path)
	if err != nil {
		fmt.Printf("\n  ✗ %v\n", err)
		return exitError{code: 1, msg: "recorded responses do not match the configuration"}
	}
	fmt.Println()
	for _, name := range names {
		if line, ok := matching(checked, name); ok {
			fmt.Printf("  ✓ record paths hold against a recorded response: %s\n", line)
			continue
		}
		fmt.Printf("  - record paths unverified for %s: no %s\n", name, decl.RecordedResponse(*path, name))
	}
	return nil
}

// matching finds the report line for one entity, if it was checked.
func matching(checked []string, name string) (string, bool) {
	for _, line := range checked {
		if strings.HasPrefix(line, name+" ") {
			return line, true
		}
	}
	return "", false
}

// walkOf says how this entity is walked, in the words the configuration uses.
func walkOf(e decl.Entity) string {
	switch {
	case e.Window != nil:
		return "window " + e.Window.StartParam + ".." + e.Window.EndParam
	case e.Incremental != nil:
		return "incremental " + e.Incremental.Param
	default:
		return "full"
	}
}
