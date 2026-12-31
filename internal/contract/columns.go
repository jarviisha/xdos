package contract

import (
	"fmt"
	"os"

	"go.yaml.in/yaml/v3"
)

// Column is one column of a staging model, as the enforced contract declares
// it. The type is the one dbt checks the model against, so a mapping that
// writes another type is refused at build time with a per-column table — and
// refused here first, where somebody can still read why.
type Column struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

// Generated is the column every generated model ends with, written by the
// generator rather than declared: a mapping that names it would produce it
// twice.
const Generated = "fetched_at"

// ContractPaths is where the enforced staging contract is looked for, in
// order: the copy shipped in the image, then the project as a developer runs
// it from the repository root. Both are the same file — one built into the
// release, one on disk — and neither is a copy anybody maintains.
var ContractPaths = []string{
	"/contract/_stg_models.yml",
	"dbt/models/staging/_stg_models.yml",
}

// SeedPaths is where the rule declaration is looked for, the same two ways.
var SeedPaths = []string{
	"/contract/_seeds.yml",
	"dbt/seeds/_seeds.yml",
	"seeds/_seeds.yml",
}

// FindSeeds is the rule declaration wherever this build has it.
func FindSeeds(named string) (string, error) {
	if named != "" {
		return named, nil
	}
	for _, candidate := range SeedPaths {
		if _, err := os.Stat(candidate); err == nil {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("the rule declaration is not where it is shipped (%v)", SeedPaths)
}

// LoadColumns reads the columns every staging model must return, by model
// name without the stg_ prefix — the staging entity, as the rest of the
// system names it.
//
// An empty path looks in ContractPaths. Nothing here falls back to a list
// written in Go: a second copy of 223 columns is a copy that disagrees, and
// the disagreement would be found by a deployment rather than by a test.
func LoadColumns(path string) (map[string][]Column, error) {
	body, from, err := readContract(path)
	if err != nil {
		return nil, err
	}

	var doc struct {
		Models []struct {
			Name    string `yaml:"name"`
			Columns []struct {
				Name string `yaml:"name"`
				Type string `yaml:"data_type"`
			} `yaml:"columns"`
		} `yaml:"models"`
	}
	if err := yaml.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("read %s: %w", from, err)
	}

	out := map[string][]Column{}
	for _, model := range doc.Models {
		entity, ok := stagingEntity(model.Name)
		if !ok {
			continue
		}
		columns := make([]Column, 0, len(model.Columns))
		for _, c := range model.Columns {
			columns = append(columns, Column{Name: c.Name, Type: c.Type})
		}
		out[entity] = columns
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%s declares no staging model", from)
	}
	return out, nil
}

func readContract(path string) ([]byte, string, error) {
	if path != "" {
		body, err := os.ReadFile(path)
		return body, path, err
	}
	for _, candidate := range ContractPaths {
		body, err := os.ReadFile(candidate)
		if err == nil {
			return body, candidate, nil
		}
	}
	return nil, "", fmt.Errorf("the staging contract is not where it is shipped (%v)", ContractPaths)
}

func stagingEntity(model string) (string, bool) {
	const prefix = "stg_"
	if len(model) <= len(prefix) || model[:len(prefix)] != prefix {
		return "", false
	}
	return model[len(prefix):], true
}
