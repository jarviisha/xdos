# AGENTS.md

Instructions for agents working in this repository. `README.md` says what the project is
and how to run it. `ARCHITECTURE.vn.md` (Vietnamese) is the design: read the relevant
section before changing a layer.

## Working rules

1. **Code does not reference documentation.** Comments say what the code does and why:
   no section numbers, no doc paths, no ticket numbers.
2. **English is the base language** for code, comments, commits and new docs. A Vietnamese
   document carries the `.vn` suffix.
3. **Never guess at architecture.** A new dependency, table, layer boundary or schema
   change that the design does not settle: stop and ask, with a recommendation and its
   trade-off.
4. **Adding a source never changes existing files** under `internal/`,
   `dbt/models/core/` or `cube/model/`. An `if tenant == ...` branch is a defect.
5. **Fail closed.** Missing config, variable or seed row means stop, or return empty with
   an alarm. Never widen scope silently.
6. **Nothing identifies a real company.** No customer names, endpoints, account maps,
   recorded payloads or real figures in code, tests, docs or commit messages. Fixtures and
   examples are invented (`acme`, units `B1` and `B2`).

## Invariants

- **The collector does not understand payloads.** It copies them into `raw.records`;
  mapping is dbt's. A wrong mapping is a rebuild, never a re-collection.
- **`raw.records` is append-only** and the only state nothing can rebuild. Nothing prunes
  it.
- **Staging is a contract**, enforced by column and type in
  `dbt/models/staging/_stg_models.yml`. A model existing is what declares that a source
  provides an entity. What a ledger stands in for is stated as `derives:` in the source's
  configuration, never inferred.
- **A core table is built only when its inputs are provided.** A missing input means no
  table and no tile, not an empty one.
- **The cockpit defines downward**: tile, then fact, then staging entity. A new entity
  enters the contract only when a tile needs it.
- **Facts are rebuilt whole** each run, from one pinned set of complete scans.
  `incremental:` is refused because deletions are seen only as absence from a whole walk.
- **A measure is defined once**, in Cube. Names are additive only: a rename goes through a
  deprecation release and a `SchemaContract` bump.
- **Never declare a join between two `core.fact_*` cubes.** It multiplies the measure and
  answers with HTTP 200.
- **A new fact cube goes into `SCOPED_CUBES`**, and into `SNAPSHOT_CUBES` if it reads a
  `_balance` or `_snapshot` table. `rls verify` checks both.
- **Only Caddy publishes a port.** A `ports:` on cube bypasses scope enforcement.
- **Role is not scope.** `role` is what an account may do, `branch_scope` what it may see.
- **`cube_reader` and `app_reader` never share a member**: Postgres policies OR together.

Before touching row filtering, `on conflict` handling, pre-aggregations or the Cube model,
read the table of silent failures in `ARCHITECTURE.vn.md`.

## Where things are

| Path | What |
|---|---|
| `cmd/xdos` | CLI and wiring only |
| `internal/api` | every HTTP handler |
| `internal/source`, `internal/source/decl` | the source contract, and the source described by a `source.yml` |
| `internal/ingest` | watermarks, runs and storage of records |
| `internal/dbtgen`, `internal/contract` | generated staging; the entity vocabulary and acceptance gate |
| `internal/console` | versioned configuration, rules, SQL and secrets |
| `internal/chat` | the optional assistant |
| `dbt/` | staging contract, core models, checks, and the two fixtures |
| `cube/` | hooks in `cube.js`, rules in `scope.js`, the model in `model/` |
| `console/` | the operator's page |
| `/data/sources/<name>/` | a deployment's own files: mounted, never committed |

The console is a projection of the Go types: change both in one commit and raise
`ConsoleContract` and `CONTRACT` in `console/vite.config.ts` together.

## Commands

```bash
go build ./cmd/xdos && go vet ./... && go test ./...
node --test cube/*.test.js
npm --prefix console run lint && npm --prefix console run build
./xdos source validate --config internal/source/decl/testdata/acme/source.yml
./xdos source conform --source fixture
SOURCE=fixture dbt build             # in dbt/, on its own database
SOURCE=fixture_ledger dbt build      # receivables derived from the ledger
./xdos rls verify --tenant <name>    # after dbt build, never before
```

Dependencies are deliberately few: `pgx/v5`, `golang.org/x/time/rate`, `yaml/v3` and
`microsoft/go-mssqldb`, and the standard library for the rest.

## House style

Adopted 2026-12-31; do not copy the style of older history.

- PRs are squash-merged. The title is `type(scope): summary`, lowercase, under 72
  characters, with `!` for a breaking change. Types: `feat fix refactor perf docs test
  build ci chore style`.
- The PR body is plain text: short paragraphs and `-` bullets, saying what changed, why,
  and what a reader must do.
- Branches are `type/short-slug`.
- Instructions for agents go here, `CLAUDE.md` only points here, and everything else goes
  in `docs/`.
