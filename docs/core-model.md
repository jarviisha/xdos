# The core model

What `core.*` holds, at what grain, and what a source has to produce for each table
to exist. Written 2026-09-15, when the layer was extended from one fact to the set an
executive dashboard needs; the design document's §4.3 describes the two-layer rule and
the first fact, this records the rest. Read against the models on
2026-09-24, when a deployment stopped being a folder in this checkout.

## Which tables a deployment gets

A core model is built only when the deployment's source provides every staging entity it
reads, and — for a family the ledger stands in for — says that its ledger may. A
deployment whose source has no ledger has no ledger fact: no table, no cube, no tile,
rather than an empty one that passes every test and shows zeros.

Neither list is written in this project. **What a source provides is read from the
staging models it has**, generated and hand-written alike — a model existing is the
declaration, so adding an entity to a deployment is adding a model and nothing else.
**What its ledger may stand in for cannot be read off anything**, so it is stated in the
source's own configuration under `derives:`, beside the rest of what that system is.
`xdos dbt prepare` passes both in as `vars.provides` and `vars.derives` immediately
before every build, and the `provided()` and `derives()` macros read them in each model's
`config(enabled=…)`. The only names in `dbt_project.yml` are the two fixtures, which
describe no system and are never a deployment.

### What each table needs

Read down the first column for a source being brought in: what is missing there is the
tile that will be absent, and the entity that would make it appear.

| Table | Built when the source provides | Or, from the ledger, with |
|---|---|---|
| `dim_date`, `dim_branch`, `dim_customer`, `fact_sales_line`, `fact_target` | always: they read only what every accepted source must provide, and the `cfg_*` rules | |
| `dim_account` | `account` | |
| `dim_item` | `item` | |
| `dim_supplier` | `supplier` | |
| `dim_warehouse` | `warehouse` | |
| `fact_gl_entry` | `gl_entry` | |
| `fact_cash_movement` | `cash_movement` | |
| `fact_cash_balance` | `cash_movement` + `cash_opening` | — no ledger path: an opening the books do not state cannot be guessed |
| `fact_sales_order_line` | `sales_order_line` | |
| `fact_ar_document` | `ar_document` | `gl_entry` + `ar_opening`, `derives: receivables` |
| `fact_ar_settlement`, `fact_ar_aging_snapshot` | `ar_document` + `ar_settlement` | as above |
| `fact_ap_document` | `ap_document` | `gl_entry` + `ap_opening`, `derives: payables` |
| `fact_ap_settlement`, `fact_ap_aging_snapshot` | `ap_document` + `ap_settlement` | as above |
| `fact_purchase_line` | `purchase_line` | `gl_entry` + `supplier`, `derives: purchases` |
| `fact_inventory_movement` | `inventory_movement` + `warehouse` | `gl_entry` + `warehouse`, `derives: stock` |
| `fact_inventory_balance` | `inventory_balance` + `warehouse` — the source's own statement | `inventory_opening` + `warehouse`, plus movements from either column above |

The `fixture` source provides everything from inline rows; it exists so the whole layer
can be built and tested on a database that has collected nothing, and is never a
deployment. A second one, `fixture_ledger`, provides a ledger and opening balances but no
receivable or payable book, because that is the other way those facts get built and the
first fixture cannot exercise it.

Adding a source: its own folder — `models/` for the staging models it writes by hand,
`macros/` for what its system means — mounted at `/data/sources/<name>/`, and its
configuration saved in its own database. Nothing under `core/` changes, and nothing
switches the folder on. An entity whose records already carry one value per contract
column is declared in `source.yml` (`fields`) and its model written by `xdos dbt prepare`
at build time; the rest are written by hand, and a hand-written model wins over a
generated one of the same name.

## Facts

Every fact carries `branch_id`: it is the scope dimension, and a cube on a fact without
it cannot be scoped. What a value of it *is* — a branch, a plant, a company in a group —
is the source's business, not the model's; member companies of a group may even sell to
each other. `dim_branch` lists the values the
books actually carry and gives each the name the business put in `cfg_code_label`
(`field = branch_id`); a value with no name shows as its code, and a value in the seed
with no data is not listed.

| Fact | One row is | Built from | Derived? |
|---|---|---|---|
| `fact_sales_line` | a sales invoice line | `invoice_line` + `cfg_status_map`, `cfg_account_map` | |
| `fact_sales_order_line` | a sales order line, with what is still open | `sales_order_line` + `cfg_document_status` | |
| `fact_purchase_line` | a purchase invoice line | `purchase_line` + `cfg_document_status` — **or** every debit line of a journal that credits a payable, goods and services alike, the journal's VAT spread over its lines by amount | when derived |
| `fact_ar_document` | a receivable document, open amount and aging as of the build | `ar_document` + `cfg_document_status`, `cfg_aging_bucket` — **or**, for a source with no receivable book, derived from `fact_gl_entry` (receivable role) + `ar_opening` + `dim_customer.payment_terms_days` | when derived |
| `fact_ar_settlement` | one settlement of one receivable document | `ar_settlement` — **or** derived from the ledger, oldest document first | when derived |
| `fact_ar_aging_snapshot` | a receivable document at a month end at which it was open | `fact_ar_document` + `fact_ar_settlement` | yes |
| `fact_ap_document`, `fact_ap_settlement` | payables, mirror of the above | `ap_document`, `ap_settlement` — or `fact_gl_entry` (payable role) + `ap_opening` | when derived |
| `fact_ap_aging_snapshot` | a payable at a month end | `fact_ap_document` + `fact_ap_settlement` | yes |
| `fact_cash_movement` | a receipt or payment line, signed | `cash_movement` + `cfg_account_map` | |
| `fact_cash_balance` | a cash account at a month end and today | `cash_opening` + `fact_cash_movement` | yes |
| `fact_inventory_movement` | a stock transaction, signed | `inventory_movement` + `warehouse` — **or**, for a source with no stock book, the ledger's inventory-role lines that name an item (`gl_entry.item_id`, `warehouse_id`, `qty`), signed by side | when derived |
| `fact_inventory_balance` | an item in a warehouse at a month end (and today, when derived) | `inventory_balance` as the source states it — **or** `inventory_opening` + `fact_inventory_movement`; where both exist the statement is shown and `assert_inventory_balance_matches_derived` holds the derivation to it | when derived |
| `fact_gl_entry` | a journal line, with its account's role and whether its journal is a period close | `gl_entry` + `cfg_account_map` | |
| `fact_target` | a plan figure per month, branch and metric | `cfg_target` | seed |

Balances are derived, never collected: an opening the source states plus every movement
since. A balance and its movements can then never disagree, and "at the end of August"
is a row rather than a reconstruction from today's state. A key that moves but has no
stated opening starts at zero the day before its first movement.

Ledger-first for profit and loss and cash; document-first for stock and orders, and for
receivables and payables **when the source keeps a book of them**: the ledger does not
know a due date, a warehouse quantity, or whether an order has shipped. A source with no
receivable book — no document endpoint, no allocation of receipts to invoices — gets its
receivables from the ledger instead (2026-09-16): every journal that debits a receivable
account is a document, every credit a reduction, and the reductions are applied to the
partner's documents **oldest first**, starting from the balance the source states for
the day its history begins (`ar_opening`). What is paid beyond every document is an
`unapplied_credit` document with a zero total and a negative open amount, so that the
open money per partner equals the ledger to the đồng — `assert_ar_open_matches_ledger`
holds it there. The split of a balance across documents is a rule; the balance is the
ledger's. Due dates come from the partner's `payment_terms_days`; the opening is due on
the opening day, because its age before that is unknown. **The opening is required**: a
source with a ledger but no opening does not get this path, because every receipt after
the history start would then look like it paid an invoice the system still holds, and
the aging would read better than the truth. "Nothing was brought
forward" is an answer too, and it is stated as an explicitly empty opening, not as a
missing file.
Every ledger-first path is **declared, not inferred**: `derives:` in the source's own
configuration lists the families its ledger may stand in for — `receivables`, `payables`,
`purchases`, `stock` — and a family left out is not built, however complete the ledger
looks. A ledger
that issues finished goods and never receives them — because its system books production
somewhere else — would derive negative stock, so such a source leaves `stock` out. Stock and purchases follow the same shape
(2026-09-16): a source with no stock book
gets `fact_inventory_movement` from the ledger's inventory-role lines that name an item,
signed by the sign of the posting, and `fact_purchase_line` from every debit line of a
journal that credits a payable — goods into stock and services into expense alike, since
the payable is what was bought on credit — with the journal's VAT spread over its lines.
A posting between two stock accounts in one warehouse becomes a receipt and an issue of
the same quantity on the same key and nets to nothing, which is right: the warehouse
still holds it. Where the same money is stated twice — sales lines and the revenue
accounts — a test holds the two together (`assert_sales_reconciles_to_ledger`): the
posted sales lines against the non-closing revenue postings of the sales documents'
own type, per branch and month, within a đồng per line. Anything summed from
`fact_gl_entry` for a result statement must leave out `is_closing` journals, or a closed
month reads as zero.

## Dimensions

| Dimension | Built from |
|---|---|
| `dim_branch` | the distinct `branch_id` of `gl_entry` and `invoice_line`, and of `cash_movement` where provided, + `cfg_code_label` for the name; always present, since it reads only what every source must provide. A unit that only ever posts to the ledger is still a unit |
| `dim_customer` | `customer` + `cfg_customer_segment`, `cfg_code_label` |
| `dim_supplier` | `supplier` |
| `dim_item` | `item` |
| `dim_warehouse` | `warehouse` — carries `branch_id`, which is how stock gets scope |
| `dim_account` | `account` + `cfg_account_map` |
| `dim_date` | generated from `cfg_calendar`; always present |

## What a source's staging must produce

Column names and types are the contract, enforced: `models/staging/_stg_models.yml`
declares every column with its type under `contract: enforced`, and a staging model that
returns anything else fails its own build. The fixture under
`dbt/fixtures/fixture/models/` is the executable version of this table. Amounts are in
local currency unless suffixed `_orig`; dates are `date`; identifiers are `text`; every
model ends with `fetched_at timestamptz`.

| Entity | Columns |
|---|---|
| `invoice_line` | see `_stg_models.yml` — the four posting slots are the contract; a source without postings on the line synthesises them from its own ledger. `order_line_id` links the line to the order line it ships, null when the source does not link them |
| `customer` | `customer_id, customer_name, address, tax_code, customer_group_code, customer_type_code, channel_code, region_code, suspended_code, source_modified_at, payment_terms_days` — the last as the source records it, null when it does not |
| `item` | `item_id, item_name, item_group_code, uom, is_active` |
| `supplier` | `supplier_id, supplier_name, tax_code, supplier_group_code, is_active, payment_terms_days` |
| `warehouse` | `warehouse_id, warehouse_name, branch_id` — a source that holds stock per branch reports one warehouse under several; its staging then keys the warehouse on branch and code together (`B1/WH.001`), so that every balance still reaches one branch through its warehouse |
| `account` | `account_code, account_name, parent_code, is_active` |
| `gl_entry` | `gl_line_id, journal_id, line_no, posting_date, account_code, debit_amount, credit_amount, partner_id, branch_id, doc_type, doc_ref, currency, fx_rate, memo, item_id, warehouse_id, qty` — the last three where the system posts stock through the ledger, null elsewhere (2026-09-16) |
| `cash_movement` | `cash_movement_id, movement_date, cash_account_code, partner_id, branch_id, direction ('in'\|'out'), amount, amount_orig, currency, fx_rate, doc_type, doc_ref, memo` — **both sides of every posting** on a receipt or payment, the debit side `in` and the credit side `out`; `fact_cash_movement` keeps the sides whose account `cfg_account_map` calls cash or bank. A receipt does not promise cash moved: a payment can settle a supplier from a loan, and a transfer between two bank accounts is both an outflow and an inflow |
| `cash_opening` | `cash_account_code, branch_id, as_of_date, balance` |
| `ar_document` | `ar_document_id, doc_type ('invoice'\|'credit_memo'), doc_no, doc_date, due_date, customer_id, branch_id, currency, fx_rate, total_amount, total_amount_orig, paid_amount, last_settled_at, status_raw` — a credit memo carries a negative total |
| `ar_settlement` | `ar_settlement_id, ar_document_id, settled_at, amount` |
| `ar_opening` | `customer_id, branch_id, as_of_date, balance` — the receivable balance on the day the source's history begins, signed; the alternative to `ar_document` + `ar_settlement` for a source with a ledger and no receivable book |
| `ap_document`, `ap_settlement`, `ap_opening` | as above with `supplier_id` |
| `inventory_movement` | `inventory_movement_id, movement_date, warehouse_id, item_id, movement_type, qty, value, doc_type, doc_ref` — signed in the warehouse's direction |
| `inventory_opening` | `warehouse_id, item_id, as_of_date, qty, value` |
| `inventory_balance` | `warehouse_id, item_id, as_of_date, qty, value` — the stock at the end of a day as the source states it, one row per date; the alternative to an opening plus movements for a source that reports balances and posts no receipts (2026-09-18) |
| `sales_order_line` | `order_line_id, order_id, line_no, order_date, promised_date, customer_id, branch_id, item_id, qty_ordered, qty_delivered, unit_price, line_amount, line_amount_orig, currency, fx_rate, status_raw` |
| `purchase_line` | `purchase_line_id, invoice_id, line_no, doc_date, supplier_id, branch_id, warehouse_id, item_id, qty, uom, net_amount, net_amount_orig, vat_amount, currency, fx_rate, status_raw` |

## Seeds the new facts read

| Seed | Decides |
|---|---|
| `cfg_account_map` | the role of every ledger account, by prefix: revenue, cogs, the expense groups, cash, bank, receivable, payable, inventory, tax, and `closing` for the result account the period close moves everything to. Pre-filled from the Vietnamese chart of accounts |
| `cfg_status_map` | which sales document states count as revenue, and which have reached the ledger (`is_posted`); the reconciliation against the ledger compares only the latter |
| `cfg_document_status` | which states of an order, purchase invoice, receivable or payable count. Unmapped is excluded |
| `cfg_aging_bucket` | how days past due are grouped; a test fails the build on a gap or overlap |
| `cfg_calendar` | fiscal year start, week start, how far back the date dimension goes |
| `cfg_target` | plan figures; empty means no plan |

## What is deliberately not here

- **Cube models for a fact no deployment builds.** A measure is a contract with the
  frontend. Each cube is written when its fact first builds on a deployment, and enters
  `SCOPED_CUBES` in the same commit; every fact above now has one. One whose table
  was only ever built by a fixture stays under the provisional heading in
  `docs/api-contract.md`, where its name may still change — `CashBalances` today.
- **Per-deployment `cfg_*` seeds — done, and no longer files (2026-09-23).** The rules
  are rows in the deployment's own database, one row per whole rule and every save a
  version; `xdos dbt prepare` writes them out as the csv dbt seeds immediately before
  each build. Their shape is declared once, by name, in `seeds/_seeds.yml`, and the
  acceptance check holds a deployment to shipping every one declared. The numbers a
  source hands over as a file — its opening balances — sit in its own folder and are read
  by its `stg_*_opening` through `opening_from_seed`, which pins the columns, casts to
  the contract and refuses an empty file when the model is built. `fixture_ledger` reads
  its openings that way.
- **A returns fact.** Returns are credit memo lines of the sales fact; the check in
  `assert_return_references_resolve` holds their shape.

## Running the fixture

```bash
docker compose exec -T postgres psql -U xdos -d postgres -c 'create database xdos_fixture'
docker compose --profile jobs run --rm -e SOURCE=fixture \
  -e XDOS_SOURCE_CONFIG= -e XDOS_SOURCE_SQL= \
  -e XDOS_DATABASE_URL='postgres://xdos:<pw>@postgres:5432/xdos_fixture' dbt build
```

The two environment variables are emptied because the image's entrypoint prepares a
deployment's inputs before every build, and a fixture has none: it writes no variables,
and the project's own are used instead.

Measured 2026-09-24 on a scratch database: `fixture` 204 nodes (8 seeds, 43 models, 152
tests) and `fixture_ledger` 163, both green. Both are the build that should run in CI,
and do.
