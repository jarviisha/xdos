package contract

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Check is one property of a source's place in the project.
type Check struct {
	OK     bool
	Name   string
	Detail string
	// Code names the check in a way that does not change with its wording,
	// for a page that says it in another language; Items are what Detail
	// lists, for the same page to list them after its own words.
	Code  string
	Items []string
}

// Conform reports whether a source can be accepted: it provides every
// mandatory entity, and everything it provides is in the contract. All of it
// is read from files, so it runs before a database exists and in CI.
//
// What a source provides is not declared anywhere — it is read from the
// models it has, generated and hand-written alike, because a model existing
// is the declaration. There is nothing here for a list to disagree with.
func Conform(root, source string) ([]Check, error) {
	return ConformFolder(root, SourceFolder(root, source))
}

// SourceFolder is where a source named on the command line keeps its models
// and its configuration: a deployment's own folder, or the project's fixtures,
// which are the contract written as data rather than a system anybody collects
// from.
func SourceFolder(root, source string) string {
	for _, candidate := range []string{
		filepath.Join(root, "tenants", source),
		filepath.Join(root, "dbt", "fixtures", source),
		filepath.Join(root, "data", "sources", source),
	} {
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	return filepath.Join(root, "tenants", source)
}

// ConformFolder is Conform over a folder named outright — a deployment's own,
// wherever it keeps it, which after a source stops living in the repository is
// the only way to ask this question about a real one.
func ConformFolder(root, folder string) ([]Check, error) {
	rules, err := declaredSeeds(filepath.Join(root, "dbt", "seeds", "_seeds.yml"))
	if err != nil {
		return nil, err
	}
	checks, err := ConformSource(folder, rules)
	if err != nil {
		return nil, err
	}
	project, err := conformProject(filepath.Join(root, "dbt", "dbt_project.yml"))
	if err != nil {
		return nil, err
	}
	return append(checks, project...), nil
}

// conformProject checks the transform project itself: that what a deployment's
// preparation step writes is on the paths dbt reads. It is about the
// repository, not about any deployment, so nothing that asks a deployment
// about itself calls it.
func conformProject(path string) ([]Check, error) {
	body, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var parsed struct {
		ModelPaths []string `yaml:"model-paths"`
		SeedPaths  []string `yaml:"seed-paths"`
	}
	if err := yaml.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("dbt_project.yml: %w", err)
	}
	return []Check{
		{OK: onPath(parsed.ModelPaths, preparedPath), Code: "model-paths", Name: "prepared models are on model-paths", Detail: "dbt_project.yml model-paths needs " + preparedPath},
		{OK: onPath(parsed.SeedPaths, preparedSeeds), Code: "seed-paths", Name: "prepared rules are on seed-paths", Detail: "dbt_project.yml seed-paths needs " + preparedSeeds},
	}, nil
}

// ConformSource is everything that can be asked of a source folder alone:
// what it provides, whether that meets the cockpit's requirements, and
// whether the rules it ships are ones the transform layer reads. A running
// deployment asks this about itself, where no repository is at hand.
func ConformSource(folder string, rules []string) ([]Check, error) {
	var checks []Check
	add := func(ok bool, code, name, prefix string, items []string) {
		checks = append(checks, Check{OK: ok, Name: name, Detail: join(items, prefix), Code: code, Items: items})
	}

	declaration, err := readSource(filepath.Join(folder, "source.yml"))
	if err != nil {
		return nil, err
	}
	models, err := sourceModels(folder)
	if err != nil {
		return nil, err
	}

	provided := map[string]bool{}
	for entity := range models {
		provided[entity] = true
	}
	for _, entity := range declaration.staging() {
		provided[entity] = true
	}
	provides := make([]string, 0, len(provided))
	for entity := range provided {
		provides = append(provides, entity)
	}
	sort.Strings(provides)

	derives := map[string]bool{}
	for _, f := range declaration.Derives {
		derives[f] = true
	}

	var none []string
	if len(provides) == 0 {
		none = []string{"no stg_ model and no declared fields: nothing of this source would reach the cockpit"}
	}
	add(len(provides) > 0, "models", "the source has staging models", "", none)

	var unknown []string
	for _, e := range provides {
		if !Known(e) {
			unknown = append(unknown, e)
		}
	}
	sort.Strings(unknown)
	add(len(unknown) == 0, "contract", "everything provided is a contract entity", "not in the contract: ", unknown)

	var underived []string
	for _, f := range declaration.Derives {
		if !derivable(f) {
			underived = append(underived, f)
		}
	}
	add(len(underived) == 0, "derives", "every derivation named is one core can make", "not a family core derives: ", underived)

	var missing []string
	for _, r := range Mandatory {
		if !r.Satisfied(provided, derives) {
			missing = append(missing, r.String())
		}
	}
	add(len(missing) == 0, "mandatory", "the mandatory entities are provided ("+MandatoryList()+")", "not provided: ", missing)

	// The business rules every core model reads are the deployment's own, as
	// files here or as rows in its database. A file with no declaration loads
	// untyped and untested; one the project declares and nowhere has is
	// refused by the preparation step, which is the only place that can see
	// both.
	shipped, err := seedFiles(filepath.Join(folder, "seeds"))
	if err != nil {
		return nil, err
	}
	var missingSeeds, undeclared []string
	ruleSet := map[string]bool{}
	for _, name := range rules {
		ruleSet[name] = true
		if !shipped[name] {
			missingSeeds = append(missingSeeds, name)
		}
	}
	for name := range shipped {
		if strings.HasPrefix(name, "cfg_") && !ruleSet[name] {
			undeclared = append(undeclared, name)
		}
	}
	sort.Strings(undeclared)
	sort.Strings(missingSeeds)
	// A rule the folder does not ship is not a fault here: a deployment can
	// hold its rules in its own database instead, where its people can change
	// them, and this check reads files on a machine that has no deployment.
	// What must still hold is the other direction — a file nobody declared
	// seeds an untyped table nothing reads — and that the deployment itself
	// has every rule, which the preparation step refuses to build without.
	add(true, "rules", "the rules this folder does not ship come from the deployment's database",
		"not in the folder, so they must be saved in the deployment: ", missingSeeds)
	add(len(undeclared) == 0, "seeds", "every cfg_ seed in the folder is declared", "shipped but not in _seeds.yml: ", undeclared)

	return checks, nil
}

// DeclaredSeeds lists the rules the transform layer reads, in the order it
// declares them.
func DeclaredSeeds(path string) ([]string, error) { return declaredSeeds(path) }

// declaredSeeds lists the seeds the project's seeds file declares, in the
// order it declares them.
func declaredSeeds(path string) ([]string, error) {
	body, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Seeds []struct {
			Name string `yaml:"name"`
		} `yaml:"seeds"`
	}
	if err := yaml.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("_seeds.yml: %w", err)
	}
	var names []string
	for _, s := range parsed.Seeds {
		names = append(names, s.Name)
	}
	return names, nil
}

// seedFiles lists the csv files in a source's seeds folder by name. A
// folder that does not exist ships nothing.
func seedFiles(dir string) (map[string]bool, error) {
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

// The entries dbt_project.yml carries so that what the preparation step wrote
// for this build joins the project. Spelled exactly: a variant that renders to
// the same thing is not one this check knows.
const (
	preparedPath  = "../generated"
	preparedSeeds = "../generated/seeds"
)

func onPath(paths []string, want string) bool {
	for _, p := range paths {
		if p == want {
			return true
		}
	}
	return false
}

// stagingModels lists the entities a source folder has models for, written
// by hand or generated.
// sourceModels is every staging entity a source folder has a model for,
// whichever of the two shapes it keeps them in: models/ for a deployment's own
// folder, where a flat list is all it needs, and models/staging/ for one laid
// out as the repository laid them out.
func sourceModels(folder string) (map[string]bool, error) {
	out := map[string]bool{}
	for _, dir := range []string{
		filepath.Join(folder, "models"),
		filepath.Join(folder, "models", "staging"),
	} {
		found, err := stagingModels(dir)
		if err != nil {
			return nil, err
		}
		for entity := range found {
			out[entity] = true
		}
	}
	return out, nil
}

// StagingModels is the staging entities a folder of hand-written models
// covers, by the name of the model file. It is what a source provides that no
// configuration declares: a model somebody wrote is the declaration.
func StagingModels(dir string) (map[string]bool, error) { return stagingModels(dir) }

func stagingModels(dir string) (map[string]bool, error) {
	out := map[string]bool{}
	for _, sub := range []string{dir, filepath.Join(dir, "generated")} {
		entries, err := os.ReadDir(sub)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			name := e.Name()
			if e.IsDir() || !strings.HasPrefix(name, "stg_") || !strings.HasSuffix(name, ".sql") {
				continue
			}
			out[strings.TrimSuffix(strings.TrimPrefix(name, "stg_"), ".sql")] = true
		}
	}
	return out, nil
}

func join(items []string, prefix string) string {
	if len(items) == 0 {
		return ""
	}
	return prefix + strings.Join(items, ", ")
}

// sourceDeclaration is the part of a source's configuration this check reads:
// which staging entities its declared fields produce, and which families it
// says its ledger can stand in for. It is parsed here rather than through the
// configuration package because this check must not depend on a source being
// openable — it runs on a machine with no credentials and no network.
type sourceDeclaration struct {
	Derives  []string `yaml:"derives"`
	Entities map[string]struct {
		Staging string         `yaml:"staging"`
		Fields  map[string]any `yaml:"fields"`
	} `yaml:"entities"`
}

// staging is the entities the declared fields produce. An entity with no
// fields block produces nothing here: its model is hand-written, and the file
// is what says so.
func (d sourceDeclaration) staging() []string {
	var out []string
	for name, entity := range d.Entities {
		if len(entity.Fields) == 0 {
			continue
		}
		if entity.Staging != "" {
			out = append(out, entity.Staging)
			continue
		}
		base, _, _ := strings.Cut(name, ".")
		out = append(out, base)
	}
	return out
}

// readSource reads a source's configuration for what this check needs. A
// source implemented in Go has no file, and declares nothing this way.
func readSource(path string) (sourceDeclaration, error) {
	var d sourceDeclaration
	body, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return d, nil
	}
	if err != nil {
		return d, err
	}
	if err := yaml.Unmarshal(body, &d); err != nil {
		return d, fmt.Errorf("%s: %w", path, err)
	}
	return d, nil
}

// derivable reports whether core knows how to derive a family from a ledger.
// The list is core's, and it is spelled here rather than imported from the
// configuration package so that this check keeps reading files and nothing
// else.
func derivable(family string) bool {
	switch family {
	case "receivables", "payables", "purchases", "stock":
		return true
	}
	return false
}

// Source is what a deployment's folder and configuration say about itself:
// which staging entities it has a model for and where that model comes from,
// and which families its ledger may stand in for. It is the same reading
// Conform does, exposed for a deployment that wants to show it rather than
// only be judged by it.
type Source struct {
	// Entities with a model written by hand in the folder.
	Models []string
	// Entities whose model is generated from a declared mapping.
	Fields []string
	// Families the configuration says the ledger may stand in for.
	Derives []string
}

// Provides is every entity the source has a model for, either way.
func (s Source) Provides() []string {
	seen := map[string]bool{}
	var out []string
	for _, group := range [][]string{s.Models, s.Fields} {
		for _, entity := range group {
			if !seen[entity] {
				seen[entity] = true
				out = append(out, entity)
			}
		}
	}
	sort.Strings(out)
	return out
}

// ReadSource reads a source folder the way a build does.
func ReadSource(folder string) (Source, error) {
	declaration, err := readSource(filepath.Join(folder, "source.yml"))
	if err != nil {
		return Source{}, err
	}
	models, err := sourceModels(folder)
	if err != nil {
		return Source{}, err
	}
	out := Source{Derives: declaration.Derives}
	for entity := range models {
		out.Models = append(out.Models, entity)
	}
	out.Fields = append(out.Fields, declaration.staging()...)
	sort.Strings(out.Models)
	sort.Strings(out.Fields)
	return out, nil
}
