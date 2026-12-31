# Bringing a source up

What an operator does to put a new business system behind the cockpit, in the order it
is done, with the command or the page for each step. Everything after the first section
is done from the console; the first section is the host's.

Read `docs/core-model.md` first for what the source has to produce, and the README of
an existing deployment's folder for what its staging decided — those decisions are the
whole of the work.

## 0. What is fixed, and what is yours

The model is fixed. `dbt/models/core/` and `cube/model/` are the product, and a source
is brought to the **staging contract** (`docs/core-model.md`, "What a source's staging
must produce"; enforced column by column by `dbt/models/staging/_stg_models.yml`). You
never add a table; you make the system's records fit the contract's.

The acceptance gate: a source provides `gl_entry`, `account`, `invoice_line`,
`customer`, `cash_movement`, and receivables as `ar_document` or as `gl_entry` +
`ar_opening`. Anything missing is a tile that is **absent**, not empty. The gate is a
command (`xdos source conform`) and a page (Console → Source → Check).

The collector never reads a payload. It stores every record byte for byte in
`raw.records`; every mapping lives in dbt staging. A wrong mapping is a rebuild, never a
re-collection.

## 1. The host (once)

1. `cp .env.example .env`; set `XDOS_DATABASE_URL`, `XDOS_TENANT` and `SOURCE` (the
   source's name, which `source.yml` must repeat as `name:`), `XDOS_SESSION_KEY`,
   `CUBEJS_API_SECRET`, `XDOS_SECRET_KEY` (seals the ERP credentials in the database),
   `XDOS_DOMAIN`, and `XDOS_ALERT_WEBHOOK` if anybody is to be told about a failed run.
2. `XDOS_SOURCE_SQL=/data/sources/<name>` names a folder the deployment may leave empty:
   it is the fallback for what the console has not saved, and the shape an export comes
   back in.
3. `docker compose up -d`, then `deploy/cron.example` into the host's crontab.
4. Open `/console/`. A deployment with no account shows the **claim** page; the token is
   in the api's log (`docker compose logs xdos | grep token`). The first account is an
   administrator that sees every unit.

Nothing below needs a shell.

## 2. Describe the system: `source.yml`

Console → Source → Configuration. The full example is
`internal/source/decl/testdata/acme/source.yml`; the reference is `ARCHITECTURE.vn.md`
§3.4. What has to be decided, per entity:

| Key | Decides |
|---|---|
| `kind: rest` / `kind: sql` | JSON over HTTP, or a table read straight from SQL Server |
| `path`, `records_path`, `query` | the endpoint and where the records are in its answer |
| `id_field` | what identifies a record — one field or a list. Wrong here means wrong deduplication, and every join in core fans out |
| `pagination` | `page`, `offset`, `cursor` or `none`, with every parameter named |
| exactly one of `window:` / `full: true` | `window` re-reads a span of document dates every run, chunk by chunk, because the system cannot say what changed; `full` is a catalogue. `incremental` is refused: the transform layer keeps only what a complete walk returned |
| `staging:` | when the entity produces a staging entity of another name (a journal that is already one posting per row produces `gl_entry`) |
| `fields:` | a declared mapping, when the payload is flat enough: one JSON path per contract column, and the staging model is generated at every build |
| `derives:` (top level) | which books the ledger stands in for: `receivables`, `payables` |

Credentials are `${NAME}`, never values. A document served as header and lines is two
entities, `invoice.hd` and `invoice.ln`, joined in staging.

Then, on the same page:

- **Check** parses and validates without saving, and lists every entity with how it will
  be walked and which `${NAME}` the environment or the secrets must supply.
- **Save** keeps a version. A save must parse, validate, and name this deployment's
  source; the collector runs on the newest.
- **Secrets**: one value per `${NAME}`, written here, never shown again.
- **Dry run** asks the system for one page of one entity and stores nothing: the
  records as they came back, and the declared mapping read against them.

## 3. The adapter: staging

Two ways, chosen per entity.

**Declared.** The entity has a `fields:` block and the build generates `stg_<entity>`
from it. The mapping is proved against the rows the dry run or the first collection
brought back; a `from` path no record carries is refused.

**Hand-written.** Console → Source → SQL. A model named `stg_<entity>` for an entity of
the contract, beginning with `{{ latest_records('<entity>') }}` and selecting exactly
the contract's columns, with their types; a macro when several models say the same thing
about the system. Every save is a version; a saved model is what the next build reads,
over a generated one and over the folder's file of the same name; withdrawing it hands
the name back. Expect to need this for a ledger, invoice lines and cash: which posting slot is revenue, which warehouse is the shop, what a return looks
like. Write those decisions down in the note of each save — the export puts nothing else
beside the sql.

The page says what this costs, and it is true: sql saved here runs in the build with the
build's rights against this deployment's database, and nothing but the name is checked
before the build. A wrong model is a failed build on the status card, not a wrong figure.

**Check** (Console → Source → Check) is the acceptance gate run on what is saved: the six
mandatory entities, every `cfg_` rule present, and what each core table still wants.

## 4. The rules: `cfg_*`

Console → Rules. Eight tables, pasted in whole, every save a version; a save the build
would refuse is refused there, with the row and column. The one that moves money is
`cfg_account_map` — which account prefixes are revenue, cost, receivable, cash — and a
prefix covering another double counts. `docs/business-rules.md` is what to
ask the accountants for each table, and what each costs if wrong.

Opening balances (`ar_opening`, `ap_opening`, `cash_opening`, `inventory_opening`) are
never assumed zero. A source whose books begin with nothing brought forward says so with
an explicitly empty model; one with real openings saves them as a rule of that name
(any csv, not only `cfg_`) and reads it with `opening_from_seed`. A cash opening of zero
that is not true fails the build as soon as a balance goes below zero.

## 5. Collect, build, reconcile

- Console → Overview → **Collect** (one entity or all); the every-minute job picks it up.
  Each entity then shows its watermark, its last run and its row count.
- Console → Overview → **Build**. The status card compares what the last good build was
  prepared from — configuration version, rule versions, the scans it pinned — with what
  is saved now, and says when they differ.
- Console → Source → **Staging** lists every built staging table with the columns that
  hold nothing in any row: a misspelled field, or a field the system does not have, and
  only somebody who knows the system can say which.
- The build's own tests: `assert_core_reconciles_to_staging` recomputes the money from
  staging another way and fails on a đồng of drift; `assert_ar_open_matches_ledger` holds
  the open receivables to the ledger. Then one month's result statement against the one
  the company printed, line by line.
- `xdos rls verify --tenant <name>` after the build, never before.

## 6. Afterwards

- Accounts: Console → Accounts. Role `admin` configures the deployment; `reader` opens
  the cockpit; the scope is which units either sees, separately.
- Console → Activity for the run and build log; Console → Audit for who changed what.
- Console → Export, or `xdos config export --out <dir>`: `source.yml`, the rules, the
  saved sql and a README, no credential — the folder the next deployment is brought up
  from, with `xdos config import --from <dir>`.

## What still needs the host

`.env`; the claim token in the log; a key change (`XDOS_SECRET_KEY_OLD`, then
`xdos config reseal`); and removing a file from the mounted folder, because the folder
is the host's — the console withdraws only what it saved.
