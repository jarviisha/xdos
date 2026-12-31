package api

import (
	"log/slog"
	"net/http"
	"path/filepath"

	"xdos/internal/contract"
	"xdos/internal/source"
	"xdos/internal/source/decl"
)

// vocabulary is every closed list a configuration chooses from, read from
// the packages that enforce them so that a form offers exactly what a save
// accepts: the staging entities and their columns as the transform layer
// declares them, what a source must provide, and the kinds, formats, types
// and transformations the parser knows.
func (a *server) vocabulary(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.admin(w, r); !ok {
		return
	}
	columns, err := contract.LoadColumns("")
	if err != nil && a.cubeRoot != "" {
		// A developer's checkout rather than the image, where the contract
		// sits beside the model the scope check already knows how to find.
		columns, err = contract.LoadColumns(filepath.Join(a.cubeRoot, "dbt", "models", "staging", "_stg_models.yml"))
	}
	if err != nil {
		slog.Error("reading the staging contract", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot read the staging contract"})
		return
	}

	type entity struct {
		Name    string            `json:"name"`
		Columns []contract.Column `json:"columns"`
	}
	entities := make([]entity, 0, len(contract.Entities))
	for _, name := range contract.Entities {
		declared := []contract.Column{}
		for _, c := range columns[name] {
			// The generator writes this one itself; a mapping that named it
			// would produce it twice.
			if c.Name != contract.Generated {
				declared = append(declared, c)
			}
		}
		entities = append(entities, entity{Name: name, Columns: declared})
	}

	type alternative struct {
		Entities []string `json:"entities"`
		Derives  string   `json:"derives,omitempty"`
	}
	type requirement struct {
		Name         string        `json:"name"`
		Alternatives []alternative `json:"alternatives"`
	}
	mandatory := make([]requirement, 0, len(contract.Mandatory))
	for _, req := range contract.Mandatory {
		alts := make([]alternative, 0, len(req.Alternatives))
		for _, alt := range req.Alternatives {
			alts = append(alts, alternative{Entities: alt.Entities, Derives: alt.Derives})
		}
		mandatory = append(mandatory, requirement{Name: req.Name, Alternatives: alts})
	}

	// What an entity may be called is the collector's vocabulary, which is
	// not the contract's: a source collects `invoice` and its lines land in
	// `invoice_line`. A name may be qualified as name.part for a document
	// collected in parts.
	sourceEntities := make([]string, 0, len(source.KnownEntities()))
	for _, e := range source.KnownEntities() {
		sourceEntities = append(sourceEntities, string(e))
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"sourceEntities":  sourceEntities,
		"entities":        entities,
		"mandatory":       mandatory,
		"derivable":       decl.Derivable,
		"authKinds":       decl.AuthKinds,
		"paginationKinds": decl.PaginationKinds,
		"walks":           decl.Walks,
		"windowFormats":   decl.WindowFormats(),
		"columnTypes":     decl.ColumnTypes,
		"applyWords":      decl.ApplyWords(),
		"sqlDrivers":      decl.SQLDrivers(),
		"windowKey":       decl.WindowKey,
		"idRef":           decl.IDRef,
	})
}
