package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"xdos/internal/config"
	"xdos/internal/console"
	"xdos/internal/contract"
	"xdos/internal/db"
	"xdos/internal/source/decl"
)

const configUsage = `usage:
  xdos config import --from <dir> [--note <text>]      save a source folder: its configuration and its rules
  xdos config import --config <path> [--note <text>]   save one configuration file
  xdos config export --out <dir>                       write what this deployment runs on back out
  xdos config show                                     print its configuration
  xdos config reseal                                   encrypt the stored values with this deployment's key`

// runConfig moves a deployment's configuration between the database it runs
// from and a file somebody can read, commit or carry to another deployment.
//
// It exists because the configuration stopped being a file. What a checkout
// used to give for free — read it, review it in a change, copy it to the next
// deployment — has to be a command once the thing in force is a row, and a
// deployment whose behaviour cannot be got back out is a deployment nobody
// can support.
func runConfig(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return exitError{code: 2, msg: configUsage}
	}
	switch args[0] {
	case "import":
		return configImport(ctx, args[1:])
	case "export":
		return configExport(ctx, args[1:], false)
	case "show":
		return configExport(ctx, args[1:], true)
	case "reseal":
		return configReseal(ctx, args[1:])
	default:
		return exitError{code: 2, msg: configUsage}
	}
}

func configImport(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("config import", flag.ContinueOnError)
	path := fs.String("config", "", "the configuration file to save")
	from := fs.String("from", "", "a source folder: source.yml and the rules in seeds/")
	note := fs.String("note", "", "why, for the history")
	if err := fs.Parse(args); err != nil {
		return exitError{code: 2, msg: err.Error()}
	}
	if *path == "" && *from == "" {
		return exitError{code: 2, msg: configUsage}
	}
	rulesFrom := ""
	if *from != "" {
		*path = filepath.Join(*from, "source.yml")
		rulesFrom = filepath.Join(*from, "seeds")
	}

	body, err := os.ReadFile(*path)
	if err != nil {
		return exitError{code: 1, msg: err.Error()}
	}
	cfg, err := decl.Parse(body)
	if err != nil {
		return exitError{code: 1, msg: err.Error()}
	}
	if err := cfg.Validate(); err != nil {
		return exitError{code: 1, msg: err.Error()}
	}

	pool, closePool, err := openPool(ctx)
	if err != nil {
		return err
	}
	defer closePool()

	configs := &console.Configs{Pool: pool}
	if fixed, err := DeploymentSource(ctx, configs); err != nil {
		return exitError{code: 1, msg: err.Error()}
	} else if fixed != "" && fixed != cfg.Name {
		return exitError{code: 1, msg: fmt.Sprintf(
			"this deployment collects as %q and every row it has stored says so; a configuration named %q would start a second history nothing reads",
			fixed, cfg.Name)}
	}

	reason := *note
	if reason == "" {
		reason = "imported from " + filepath.ToSlash(*path)
	}
	saved, err := configs.Save(ctx, string(body), "xdos config import", reason, nil)
	if err != nil {
		return exitError{code: 1, msg: err.Error()}
	}
	fmt.Printf("configuration: version %d — %s\n", saved.Version, saved.Note)

	if rulesFrom != "" {
		if err := importRules(ctx, pool, rulesFrom, reason); err != nil {
			return exitError{code: 1, msg: err.Error()}
		}
		for sub, kind := range map[string]string{"models": console.ModelStaging, "macros": console.ModelMacro} {
			if err := importModels(ctx, pool, filepath.Join(*from, sub), kind, reason); err != nil {
				return exitError{code: 1, msg: err.Error()}
			}
		}
	}
	fmt.Println("the next collection and the next build read these")
	return nil
}

// importModels saves every sql file of one kind in a source folder, so that
// the folder can be left behind: the build reads the saved copy from then on.
func importModels(ctx context.Context, pool *pgxpool.Pool, dir, kind, note string) error {
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	store := &console.Models{Pool: pool}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".sql") {
			continue
		}
		body, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return err
		}
		saved, err := store.Save(ctx, kind, strings.TrimSuffix(name, ".sql"), string(body), "xdos config import", note)
		if err != nil {
			return err
		}
		fmt.Printf("%s: version %d — %d bytes\n", filepath.Join(filepath.Base(dir), name), saved.Version, len(body))
	}
	return nil
}

// importRules saves every rule file in a folder. They are the deployment's
// business rules — which accounts are revenue, which customers are inside the
// group — and until they are here they are files in a checkout that only a
// release can change.
func importRules(ctx context.Context, pool *pgxpool.Pool, dir, note string) error {
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	store := &console.Rules{Pool: pool}
	for _, entry := range entries {
		name := entry.Name()
		// Every csv, not only the cfg_ rules: an opening balance a system
		// keeps but does not serve is a file the deployment hands over too,
		// and it has exactly the same problem — it can only be changed by
		// editing a checkout.
		if entry.IsDir() || !strings.HasSuffix(name, ".csv") {
			continue
		}
		file, err := os.Open(filepath.Join(dir, name))
		if err != nil {
			return err
		}
		rows, err := console.ReadCSV(file)
		file.Close()
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		rule := strings.TrimSuffix(name, ".csv")
		saved, err := store.Save(ctx, rule, rows, "xdos config import", note)
		if err != nil {
			return err
		}
		fmt.Printf("rule %-24s version %d, %d rows\n", saved.Name, saved.Version, len(rows))
	}
	return nil
}

func configExport(ctx context.Context, args []string, toStdout bool) error {
	fs := flag.NewFlagSet("config export", flag.ContinueOnError)
	out := fs.String("out", "", "directory to write the configuration into")
	declaration := fs.String("seeds", "", "the project's seed declaration, for the column order of each rule; found beside the project by default")
	if err := fs.Parse(args); err != nil {
		return exitError{code: 2, msg: err.Error()}
	}
	if !toStdout && *out == "" {
		return exitError{code: 2, msg: configUsage}
	}

	pool, closePool, err := openPool(ctx)
	if err != nil {
		return err
	}
	defer closePool()

	current, err := (&console.Configs{Pool: pool}).Current(ctx)
	if err != nil {
		return exitError{code: 1, msg: err.Error()}
	}
	if current == nil {
		return exitError{code: 1, msg: "this deployment has saved no configuration; it runs on its file"}
	}

	if toStdout {
		fmt.Printf("# version %d, saved by %s at %s\n", current.Version, current.SavedBy, current.SavedAt.Format("2006-01-02 15:04"))
		if current.Note != "" {
			fmt.Printf("# %s\n", current.Note)
		}
		fmt.Print(current.Body)
		return nil
	}

	if err := os.MkdirAll(*out, 0o755); err != nil {
		return exitError{code: 1, msg: err.Error()}
	}
	path := filepath.Join(*out, "source.yml")
	if err := os.WriteFile(path, []byte(current.Body), 0o644); err != nil {
		return exitError{code: 1, msg: err.Error()}
	}
	fmt.Printf("%s — version %d, saved by %s\n", path, current.Version, current.SavedBy)

	rules, err := (&console.Rules{Pool: pool}).Current(ctx)
	if err != nil {
		return exitError{code: 1, msg: err.Error()}
	}
	if len(rules) > 0 {
		seeds := filepath.Join(*out, "seeds")
		if err := os.MkdirAll(seeds, 0o755); err != nil {
			return exitError{code: 1, msg: err.Error()}
		}
		found, err := contract.FindSeeds(*declaration)
		if err != nil {
			return exitError{code: 1, msg: err.Error()}
		}
		columns, err := contract.SeedColumns(found)
		if err != nil {
			return exitError{code: 1, msg: err.Error()}
		}
		for _, name := range sortedRules(rules) {
			rule := rules[name]
			file, err := os.Create(filepath.Join(seeds, name+".csv"))
			if err != nil {
				return exitError{code: 1, msg: err.Error()}
			}
			err = rule.WriteCSV(file, columns[name])
			file.Close()
			if err != nil {
				return exitError{code: 1, msg: err.Error()}
			}
			fmt.Printf("%s — version %d, %d rows\n", filepath.Join(seeds, name+".csv"), rule.Version, len(rule.Rows))
		}
	}
	// The sql saved from the console, as the files the next deployment is
	// brought up from. A withdrawn name is not a file.
	models, err := (&console.Models{Pool: pool}).Current(ctx)
	if err != nil {
		return exitError{code: 1, msg: err.Error()}
	}
	for _, key := range sortedFiles(func() map[string]bool {
		keys := map[string]bool{}
		for k := range models {
			keys[k] = true
		}
		return keys
	}()) {
		m := models[key]
		if m.Withdrawn {
			continue
		}
		sub := "models"
		if m.Kind == console.ModelMacro {
			sub = "macros"
		}
		if err := os.MkdirAll(filepath.Join(*out, sub), 0o755); err != nil {
			return exitError{code: 1, msg: err.Error()}
		}
		path := filepath.Join(*out, sub, m.FileName())
		if err := os.WriteFile(path, []byte(m.Body), 0o644); err != nil {
			return exitError{code: 1, msg: err.Error()}
		}
		fmt.Printf("%s — version %d, saved by %s\n", path, m.Version, m.SavedBy)
	}
	// Secrets are named in the body and stored apart from it, and none of
	// them leaves the database. An export is a configuration, not a
	// deployment: whoever imports it supplies the values again.
	fmt.Println("secrets are not exported; the names in the file are what the next deployment has to be given")
	return nil
}

// DeploymentSource is the name this deployment collects under: the one the
// first saved configuration gave it. Empty means nothing has been saved, and
// the name is still open.
func DeploymentSource(ctx context.Context, configs *console.Configs) (string, error) {
	first, err := configs.Oldest(ctx)
	if err != nil || first == nil {
		return "", err
	}
	cfg, err := decl.Parse([]byte(first.Body))
	if err != nil {
		// The first version failing to parse is not this command's problem
		// to report, and treating it as "no name" would let a second one
		// through under another name. Say what is wrong and stop.
		return "", fmt.Errorf("the first saved configuration (version %d) does not parse: %w", first.Version, err)
	}
	return cfg.Name, nil
}

func openPool(ctx context.Context) (*pgxpool.Pool, func(), error) {
	cfg, err := config.LoadDatabase()
	if err != nil {
		return nil, nil, err
	}
	pool, err := db.Open(ctx, cfg.URL)
	if err != nil {
		return nil, nil, err
	}
	if err := db.ApplySchema(ctx, pool); err != nil {
		pool.Close()
		return nil, nil, err
	}
	return pool, pool.Close, nil
}

// openPoolIfNamed opens the deployment's database, or answers that there is
// none to open. A machine with no database named is CI and the fixtures: they
// have no deployment, so there is nothing of a deployment's to read.
func openPoolIfNamed(ctx context.Context) (*pgxpool.Pool, func(), error) {
	if os.Getenv(config.DatabaseURL) == "" {
		return nil, func() {}, nil
	}
	return openPool(ctx)
}

// configReseal writes every stored value back through this deployment's key.
// It is what a deployment runs once, after being given a key: the values it
// already holds were written in readable form, and nobody should have to type
// a customer's credentials again to change that.
func configReseal(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("config reseal", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		return exitError{code: 2, msg: err.Error()}
	}

	cfg, err := config.LoadETL()
	if err != nil {
		return err
	}
	sealer, err := console.NewSealer(cfg.SecretKey, cfg.SecretKeyOld)
	if err != nil {
		return exitError{code: 1, msg: err.Error()}
	}
	if !sealer.Sealing() {
		return exitError{code: 1, msg: "xdos config reseal: set " + config.SecretKey + " first; without it there is no key to seal values with"}
	}

	pool, closePool, err := openPool(ctx)
	if err != nil {
		return err
	}
	defer closePool()

	changed, err := (&console.Secrets{Pool: pool, Sealer: sealer}).Reseal(ctx, "xdos config reseal")
	if err != nil {
		return exitError{code: 1, msg: "xdos config reseal: " + err.Error()}
	}
	switch changed {
	case 0:
		fmt.Println("every stored value was already sealed")
	case 1:
		fmt.Println("sealed 1 value")
	default:
		fmt.Printf("sealed %d values\n", changed)
	}
	return nil
}
