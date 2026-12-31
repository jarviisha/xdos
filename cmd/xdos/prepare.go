package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"xdos/internal/console"
	"xdos/internal/contract"
	"xdos/internal/dbtgen"
	"xdos/internal/source/decl"
)

// prepared is what one build needs that is not in the project: the models
// generated from the deployment's own configuration, and the variables that
// say what its source provides.
//
// It is written immediately before dbt runs and kept nowhere. A generated
// model that outlived the configuration it came from is the one failure this
// layout cannot produce: there is no copy to go stale.
const (
	preparedModels = "staging"
	preparedSeeds  = "seeds"
	preparedMacros = "macros"
	preparedVars   = "vars.json"
)

// runPrepare turns the configuration this deployment collects on into the
// inputs of a build. It is the step that lets a source be described from the
// console rather than from a checkout: what a person saves there is what the
// next build reads.
//
// The configuration comes from the database, or from the file when nothing
// has been saved — the same fallback the collector uses, so the rows
// collected and the models built can never come from two configurations.
func runPrepare(ctx context.Context, args []string) error {
	const use = "usage: xdos dbt prepare --out <dir> [--config <path>] [--models <dir>] [--build <id>]"
	fs := flag.NewFlagSet("dbt prepare", flag.ContinueOnError)
	out := fs.String("out", "", "directory to write this build's inputs into")
	build := fs.Int64("build", 0, "the build these inputs are for, as `xdos dbt start` printed it; what it reads is recorded against it")
	configPath := fs.String("config", "", "the source's configuration file: the fallback when the deployment has saved none, and where the recorded responses are read from")
	models := fs.String("models", "", "folder of this deployment's own staging models; defaults to models/staging beside the configuration")
	macros := fs.String("macros", "", "folder of this deployment's own macros; defaults to macros beside the configuration")
	seeds := fs.String("seeds", "", "the project's seed declaration, which says what columns each rule has and in what order; found beside the project by default")
	if err := fs.Parse(args); err != nil {
		return exitError{code: 2, msg: err.Error()}
	}
	if *out == "" {
		return exitError{code: 2, msg: use}
	}

	body, origin, configVersion, err := configBody(ctx, *configPath, true)
	if errors.Is(err, errNoConfiguration) {
		// The fixtures are the contract written as data: they describe no
		// system, so there is nothing to prepare and the project's own
		// variables are theirs. Saying so and stopping is the whole answer.
		fmt.Println("xdos dbt prepare: no source configuration; the project's own variables apply")
		return nil
	}
	if err != nil {
		return exitError{code: 1, msg: "xdos dbt prepare: " + err.Error()}
	}
	cfg, err := decl.Parse(body)
	if err != nil {
		return exitError{code: 1, msg: "xdos dbt prepare: " + origin + ": " + err.Error()}
	}
	if err := cfg.Validate(); err != nil {
		return exitError{code: 1, msg: "xdos dbt prepare: " + origin + ": " + err.Error()}
	}

	written := *models
	if written == "" {
		written = filepath.Join(filepath.Dir(*configPath), "models", "staging")
	}

	fmt.Printf("xdos dbt prepare --out %s\n  from %s\n\n", *out, origin)

	// The sql this deployment saved from its console: a saved model wins
	// over a generated one and over the folder's file of the same name, as
	// a saved rule wins over a shipped one — it is the one somebody changed.
	saved, err := savedModels(ctx)
	if err != nil {
		return exitError{code: 1, msg: "xdos dbt prepare: " + err.Error()}
	}

	// The generated models. The generator defers to a hand-written model of
	// the same name, so what it writes is what nobody wrote; and it runs
	// before anything else because what a source provides is read partly from
	// its output, and a model that failed to generate must not be counted as
	// provided.
	samples, closeSamples, err := recordsFor(ctx, cfg, *configPath)
	if err != nil {
		return exitError{code: 1, msg: "xdos dbt prepare: " + err.Error()}
	}
	defer closeSamples()

	plan, err := dbtgen.PlanWith(cfg, origin, samples)
	if err != nil {
		return exitError{code: 1, msg: "xdos dbt prepare: " + err.Error()}
	}
	plan = withoutSaved(plan, saved)
	actions, err := dbtgen.Write(filepath.Join(*out, preparedModels), written, plan, false)
	if err != nil {
		return exitError{code: 1, msg: "xdos dbt prepare: " + err.Error()}
	}
	for _, a := range actions {
		fmt.Printf("  ✓ %-28s %s\n", a.File, a.Kind)
	}
	if len(actions) == 0 {
		fmt.Println("  - no entity declares fields; every staging model is hand-written")
	}

	// The deployment's own sql after, never before: the sweep that clears out
	// models generated for entities that no longer declare fields refuses to
	// touch a file it did not write, and a hand-written model copied in first
	// would look like exactly that.
	copied, err := copySQL(written, filepath.Join(*out, preparedModels), savedNames(saved, console.ModelStaging))
	if err != nil {
		return exitError{code: 1, msg: "xdos dbt prepare: " + err.Error()}
	}
	for _, name := range copied {
		fmt.Printf("  ✓ %-28s hand-written\n", name)
	}
	savedStaging, err := writeSaved(saved, console.ModelStaging, filepath.Join(*out, preparedModels))
	if err != nil {
		return exitError{code: 1, msg: "xdos dbt prepare: " + err.Error()}
	}
	for _, line := range savedStaging {
		fmt.Printf("  ✓ %s\n", line)
	}

	macroDir := *macros
	if macroDir == "" {
		macroDir = filepath.Join(filepath.Dir(*configPath), "macros")
	}
	macrosCopied, err := copySQL(macroDir, filepath.Join(*out, preparedMacros), savedNames(saved, console.ModelMacro))
	if err != nil {
		return exitError{code: 1, msg: "xdos dbt prepare: " + err.Error()}
	}
	for _, name := range macrosCopied {
		fmt.Printf("  ✓ %-28s macro\n", name)
	}
	savedMacros, err := writeSaved(saved, console.ModelMacro, filepath.Join(*out, preparedMacros))
	if err != nil {
		return exitError{code: 1, msg: "xdos dbt prepare: " + err.Error()}
	}
	for _, line := range savedMacros {
		fmt.Printf("  ✓ %s\n", line)
	}

	ruleVersions, err := prepareRules(ctx, *out, *seeds, filepath.Join(filepath.Dir(*configPath), "seeds"))
	if err != nil {
		return exitError{code: 1, msg: "xdos dbt prepare: " + err.Error()}
	}

	provides, err := providedBy(cfg, written, plan, saved)
	if err != nil {
		return exitError{code: 1, msg: "xdos dbt prepare: " + err.Error()}
	}
	derives := cfg.Derives
	if derives == nil {
		derives = []string{}
	}

	vars := map[string]any{
		// The source name travels with the rest: it is read from the
		// configuration that is in force, so the rows a build reads and the
		// rows a run wrote are named by one thing.
		"source":   cfg.Name,
		"provides": map[string][]string{cfg.Name: provides},
		"derives":  map[string][]string{cfg.Name: derives},
	}

	// The moment the build reads the collected rows as of, recorded with
	// the versions it was prepared from. Every staging model takes the scans
	// complete by then and none that finished later, so a walk ending
	// halfway through the build is read by all of its models or by none.
	// The database's clock, because the run log's timestamps are its.
	asOf, err := pinScans(ctx, *build, console.BuiltFrom{ConfigVersion: configVersion, RuleVersions: ruleVersions})
	if err != nil {
		return exitError{code: 1, msg: "xdos dbt prepare: " + err.Error()}
	}
	if !asOf.IsZero() {
		vars["scans_as_of"] = asOf.UTC().Format(time.RFC3339Nano)
		fmt.Printf("  ✓ %-28s scans complete by %s\n", "scans", asOf.UTC().Format(time.RFC3339))
	}
	encoded, err := json.Marshal(vars)
	if err != nil {
		return exitError{code: 1, msg: "xdos dbt prepare: " + err.Error()}
	}
	if err := os.MkdirAll(*out, 0o755); err != nil {
		return exitError{code: 1, msg: "xdos dbt prepare: " + err.Error()}
	}
	if err := os.WriteFile(filepath.Join(*out, preparedVars), encoded, 0o644); err != nil {
		return exitError{code: 1, msg: "xdos dbt prepare: " + err.Error()}
	}

	fmt.Printf("\n  %s provides %d entities: %v\n", cfg.Name, len(provides), provides)
	if len(derives) > 0 {
		fmt.Printf("  derived from its ledger: %v\n", derives)
	}
	if missing := contract.Unmet(provides, derives); len(missing) > 0 {
		// Not a refusal: a deployment being brought up has every right to
		// build what it has so far. It is said out loud because the tiles
		// those entities feed will be absent, and an absence nobody
		// announced reads as a bug in the cockpit.
		fmt.Printf("\n  incomplete: %v — the tiles reading them will be absent\n", missing)
	}
	return nil
}

// pinScans is the moment this build reads the collected rows as of, recorded
// against the build with what it was prepared from when there is one. Zero
// where there is no database: the fixtures carry their rows inline and read
// no scan.
func pinScans(ctx context.Context, build int64, from console.BuiltFrom) (time.Time, error) {
	pool, closePool, err := openPoolIfNamed(ctx)
	if err != nil {
		return time.Time{}, err
	}
	defer closePool()
	if pool == nil {
		if build > 0 {
			return time.Time{}, fmt.Errorf("build %d named, but no database to record it in", build)
		}
		return time.Time{}, nil
	}
	builds := &console.Builds{Pool: pool}
	if build > 0 {
		return builds.Pin(ctx, build, from)
	}
	return builds.Now(ctx)
}

// providedBy is every staging entity this source has a model for: the ones
// generated from its declared fields, and the ones somebody wrote by hand.
// Nothing here is declared twice — a model existing is the declaration — so
// adding an entity to a deployment is adding a model, never also a line in a
// project file.
func providedBy(cfg *decl.Config, written string, plan []dbtgen.Model, saved map[string]console.Model) ([]string, error) {
	provided := map[string]bool{}
	for _, m := range plan {
		provided[m.Entity] = true
	}
	for _, m := range saved {
		if m.Kind != console.ModelStaging || m.Withdrawn {
			continue
		}
		entity := strings.TrimPrefix(m.Name, "stg_")
		if !contract.Known(entity) {
			return nil, fmt.Errorf("a saved model is named %q, which is not a staging entity", m.Name)
		}
		provided[entity] = true
	}
	handWritten, err := contract.StagingModels(written)
	if err != nil {
		return nil, err
	}
	for entity := range handWritten {
		if !contract.Known(entity) {
			return nil, fmt.Errorf("%s has a model for %q, which is not a staging entity", written, entity)
		}
		provided[entity] = true
	}

	out := make([]string, 0, len(provided))
	for entity := range provided {
		out = append(out, entity)
	}
	sort.Strings(out)
	return out, nil
}

// prepareRules writes every rule this deployment has saved as the csv dbt
// seeds, and returns which version of each it wrote. A rule nobody has saved
// is not written, and the source's own file supplies it — so a deployment
// moves rule by rule out of its checkout, and one half-moved is not one
// half-broken.
//
// The columns come from the project's declaration rather than from the saved
// rows: their order is the project's to say, and a column the project does
// not declare is one no model reads.
func prepareRules(ctx context.Context, out, declaration, shipped string) (map[string]int64, error) {
	declaration, err := contract.FindSeeds(declaration)
	if err != nil {
		return nil, err
	}
	columns, err := contract.SeedColumns(declaration)
	if err != nil {
		return nil, err
	}

	pool, closePool, err := openPoolIfNamed(ctx)
	if err != nil {
		return nil, err
	}
	defer closePool()

	saved := map[string]console.Rule{}
	if pool != nil {
		if saved, err = (&console.Rules{Pool: pool}).Current(ctx); err != nil {
			return nil, err
		}
	}
	versions := make(map[string]int64, len(saved))
	for name, rule := range saved {
		versions[name] = rule.Version
	}

	dir := filepath.Join(out, preparedSeeds)

	// A rule the deployment has not saved still comes from the folder it was
	// installed from, copied here like its hand-written models — so a
	// deployment moves rule by rule into its own database and one half-moved
	// is not one half-broken. A saved rule wins: it is the one somebody
	// changed.
	fromFolder, err := seedFilesIn(shipped)
	if err != nil {
		return nil, err
	}
	for _, name := range sortedFiles(fromFolder) {
		if _, taken := saved[name]; taken {
			continue
		}
		body, err := os.ReadFile(filepath.Join(shipped, name+".csv"))
		if err != nil {
			return nil, err
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(filepath.Join(dir, name+".csv"), body, 0o644); err != nil {
			return nil, err
		}
		fmt.Printf("  ✓ %-28s from the folder this deployment was installed from\n", name+".csv")
	}

	// Every rule the project declares has to come from somewhere. One that
	// comes from neither is a core model failing on a ref halfway through a
	// build, or worse a classification that quietly matches nothing.
	var absent []string
	for name := range columns {
		if _, have := saved[name]; !have && !fromFolder[name] {
			absent = append(absent, name)
		}
	}
	sort.Strings(absent)
	if len(absent) > 0 {
		return nil, fmt.Errorf("no rules for %s: the project reads them, this deployment has not saved them, and %s does not ship them",
			strings.Join(absent, ", "), shipped)
	}
	if len(saved) == 0 {
		return versions, nil
	}

	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	for _, name := range sortedRules(saved) {
		rule := saved[name]
		// A rule the project declares is written in the order it declares;
		// one it does not — an opening balance a system keeps but does not
		// serve — keeps the order it was saved in. Both are the deployment's
		// data, and neither is this step's to judge.
		declared := columns[name]
		file, err := os.Create(filepath.Join(dir, name+".csv"))
		if err != nil {
			return nil, err
		}
		if err := rule.WriteCSV(file, declared); err != nil {
			file.Close()
			return nil, err
		}
		if err := file.Close(); err != nil {
			return nil, err
		}
		fmt.Printf("  ✓ %-28s %d rows, version %d\n", name+".csv", len(rule.Rows), rule.Version)
	}
	return versions, nil
}

func sortedRules(rules map[string]console.Rule) []string {
	out := make([]string, 0, len(rules))
	for name := range rules {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// seedFilesIn is the rules a source's folder ships, by name.
func seedFilesIn(dir string) (map[string]bool, error) {
	out := map[string]bool{}
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".csv") {
			out[strings.TrimSuffix(e.Name(), ".csv")] = true
		}
	}
	return out, nil
}

// savedModels is the sql this deployment saved from its console, or nothing
// where there is no database: the fixtures carry their models in the
// project.
func savedModels(ctx context.Context) (map[string]console.Model, error) {
	pool, closePool, err := openPoolIfNamed(ctx)
	if err != nil {
		return nil, err
	}
	defer closePool()
	if pool == nil {
		return nil, nil
	}
	saved, err := (&console.Models{Pool: pool}).Current(ctx)
	if neverCollected(err) {
		return nil, nil
	}
	return saved, err
}

// withoutSaved drops from the plan every entity a saved model stands for: the
// generated model would otherwise be written and then read beside the saved
// one, and dbt refuses two models of one name.
func withoutSaved(plan []dbtgen.Model, saved map[string]console.Model) []dbtgen.Model {
	names := savedNames(saved, console.ModelStaging)
	kept := plan[:0]
	for _, m := range plan {
		if !names["stg_"+m.Entity+".sql"] {
			kept = append(kept, m)
		}
	}
	return kept
}

// savedNames is the file names a saved, not withdrawn, model of this kind
// would be written as.
func savedNames(saved map[string]console.Model, kind string) map[string]bool {
	out := map[string]bool{}
	for _, m := range saved {
		if m.Kind == kind && !m.Withdrawn {
			out[m.FileName()] = true
		}
	}
	return out
}

// writeSaved writes every saved model of one kind where the build reads it,
// and says which version each was.
func writeSaved(saved map[string]console.Model, kind, to string) ([]string, error) {
	var out []string
	for _, key := range sortedFiles(func() map[string]bool {
		keys := map[string]bool{}
		for k, m := range saved {
			if m.Kind == kind && !m.Withdrawn {
				keys[k] = true
			}
		}
		return keys
	}()) {
		m := saved[key]
		if err := os.MkdirAll(to, 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(filepath.Join(to, m.FileName()), []byte(m.Body), 0o644); err != nil {
			return nil, err
		}
		out = append(out, fmt.Sprintf("%-28s saved in this deployment, version %d", m.FileName(), m.Version))
	}
	return out, nil
}

// copySQL puts a deployment's own sql — its staging models, its macros —
// where this build reads them. They are copied rather than read in place so
// that the project has one folder of a deployment's models however many
// places a deployment keeps them, and so that the folder they came from can
// be mounted read-only. A name the deployment has saved is skipped: the
// saved one is written instead.
func copySQL(from, to string, skip map[string]bool) ([]string, error) {
	entries, err := os.ReadDir(from)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var copied []string
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".sql") || skip[name] {
			continue
		}
		body, err := os.ReadFile(filepath.Join(from, name))
		if err != nil {
			return nil, err
		}
		if err := os.MkdirAll(to, 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(filepath.Join(to, name), body, 0o644); err != nil {
			return nil, err
		}
		copied = append(copied, name)
	}
	sort.Strings(copied)
	return copied, nil
}

// sampleRecords is how many collected rows a mapping is read against. Enough
// that an optional field appears in at least one of them, few enough that the
// query is an index read on a table that only grows.
const sampleRecords = 50

// recordsFor is where a declared mapping is proved: the response saved beside
// the configuration, and failing that the rows this deployment has already
// collected. The second is the better evidence and the one a deployment
// configured from the console has — it never recorded a response, because it
// was never given a folder to record one in.
func recordsFor(ctx context.Context, cfg *decl.Config, configPath string) (dbtgen.Samples, func(), error) {
	pool, closePool, err := openPoolIfNamed(ctx)
	if err != nil {
		return nil, nil, err
	}
	store := &console.Store{Pool: pool}

	return func(entity string) ([]json.RawMessage, string, error) {
		if configPath != "" {
			records, found, err := cfg.RecordedRecords(configPath, entity)
			if err != nil {
				return nil, "", err
			}
			if found {
				return records, decl.RecordedResponse(configPath, entity), nil
			}
		}
		if pool == nil {
			return nil, "", nil
		}
		collected, err := store.Sample(ctx, cfg.Name, entity, sampleRecords)
		if err != nil {
			return nil, "", err
		}
		records := make([]json.RawMessage, 0, len(collected))
		for _, record := range collected {
			records = append(records, record.Payload)
		}
		return records, "the rows this deployment has collected", nil
	}, closePool, nil
}

func sortedFiles(files map[string]bool) []string {
	out := make([]string, 0, len(files))
	for name := range files {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}
