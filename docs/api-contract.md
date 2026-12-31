# What the frontend builds against

For the `xdos-web` repository. This backend owns the contract, because the semantic model
and the transforms that feed it have to move together and they ship in the same image.

## The contract is the measure and dimension names, not a JSON shape

There is no hand-written endpoint per widget. The browser app asks the query API for
measures, dimensions and a granularity, and the names it asks with are the contract:
`Sales.net_revenue`, `Customers.channel_code`.

The rule that keeps two independently deployed repositories working:

> **Additive only.** Measures and dimensions are added, never renamed and never removed
> inside one contract number. A rename means adding the new name, leaving the old one for
> a release, then removing it and raising `SchemaContract`.

Backend deploys first, always. A new schema still serves an old frontend; the reverse is
not true.

## Endpoints

Everything is served from one origin, so there is no CORS and the session cookie is
`SameSite=Lax`.

### `POST /api/login`

```json
{ "user": "...", "password": "..." }
```

Sets an `HttpOnly; Secure; SameSite=Lax; Path=/` session cookie, valid 12 hours. Script
cannot read it, which is the point. The body answers `{ "user", "branchScope", "role",
"expiresAt" }`; `role` (2026-09-25) is `admin` or `reader` and is what decides whether
the administration pages open — `branchScope` is what the figures are filtered by, and
`*` there no longer implies anything about administering.

- `401` — wrong credentials.
- `429` `{"error":"busy, try again"}` — checking a password is deliberately expensive and
  only a few run at once. Retry; do not treat it as a failed login.

### `POST /api/token`

Takes the session cookie, returns a short-lived token for the query API:

```json
{ "token": "...", "expiresAt": "2026-09-11T07:15:00Z", "user": "ceo", "branchScope": "*", "role": "reader" }
```

Valid **15 minutes**. It reaches the browser, which is why it is short. Refresh it before
it expires rather than after a query fails. `user`, `branchScope` and `role` (2026-09-25)
say what the session is, for an interface that has no other way to learn it on a reload:
the cookie is unreadable to script and the token's own claims carry only what scoping
needs (`tenant`, `branchScope`, `exp`). Gate administration pages on `role === "admin"`,
never on the scope.

- `401` `{"error":"no session"}` — no cookie, or the session has expired. Send the user to
  the login screen.

### `POST /api/logout`

Clears the cookie. It exists because the cookie is `HttpOnly` and only the server can
remove it.

### `GET /api/meta`

```json
{ "contract": 1, "dataUpdatedAt": "2026-09-11T04:41:10Z", "builtAt": "2026-09-11T05:02:40Z", "chat": true, "voice": true }
```

`dataUpdatedAt` is `null` before the first successful collection; it is when a row was
last **collected**, and a row collected is in storage, not in any figure, until a build
reads it. `builtAt` (2026-09-25) is when the tables the figures are read from were last
rebuilt — `null` until the first recorded build — and is the moment to show beside a
figure; show `dataUpdatedAt` beside it only to say that newer rows are waiting for a
build. `chat` (2026-09-22)
says whether this deployment has the assistant: `false` means `POST /api/chat` answers
`503` and the interface shows no chat at all — absent, not disabled. `voice` says whether
the assistant can speak its answers; without it the interface offers no voice switch.

### `GET /api/prefs`, `PUT /api/prefs/{key}`, `DELETE /api/prefs/{key}`

What the interface keeps for the signed-in account — page layouts, table columns,
widgets a person composed. The api stores each value exactly as sent and never reads
it; what a key means is the interface's own business, and adding a key needs no
backend change.

```
GET    /api/prefs         → 200  { "layout.cockpit": {...}, "thresholds": {...} }   ({} when nothing is kept)
PUT    /api/prefs/{key}   body: any JSON                                             → 204
DELETE /api/prefs/{key}                                                              → 204 (also when the key was not there)
```

- A key is `[a-z0-9][a-z0-9._-]{0,63}`; anything else is `400`.
- A value is at most 64 KB (`413` beyond) and must be valid JSON (`400` otherwise).
- `401 {"error":"no session"}` on every one of them without a session cookie.
- One row per key, so a page saving its own layout never overwrites another page's.
  A deleted account takes its preferences with it.
- Responses are `Cache-Control: no-store`.

These endpoints are additive: `contract` is unchanged.

### `POST /api/chat` (2026-09-22)

The assistant: a question in plain language, answered from the figures. It is a model
with exactly one ability — running a query on the query API below with **the asking
person's own token** — so every number it gives is one a tile would show, in the same
scope, under the same rules. It defines no measure and holds no data of its own.

```json
{ "message": "Doanh thu tháng 8 theo đơn vị?", "history": [] }
```

```json
{
  "answer": "Doanh thu ghi nhận tháng 8/2026 …",
  "queries": [
    { "query": { "measures": ["GeneralLedger.net_revenue"], "dimensions": ["GeneralLedger.branch_id"],
                 "timeDimensions": [{ "dimension": "GeneralLedger.posting_date", "dateRange": ["2026-08-01", "2026-08-31"] }],
                 "limit": 100 },
      "rowCount": 4 }
  ],
  "history": [ … ]
}
```

- `history` is the conversation as the model service represents it. Keep it and send it
  back unchanged with the next question; it is opaque to the interface and the api trims
  it to the last twelve questions. Start a new conversation by sending `[]`. Nothing is
  stored on the server or on the model service between requests.
- `queries` is what the assistant ran, in order, each in the exact shape the query API
  takes — show it beside the answer and offer to open it as a report, so a figure can
  be checked. A query the query layer refused carries `error` and no rows.
- `message` is trimmed; empty is `400`. The body is at most 1 MB (`400` beyond).
- An answer can take tens of seconds — one to six model turns and a query behind each.
  Allow 90 s before giving up.
- `401 {"error":"no session"}` without a session; `503` on a deployment without the
  assistant; `502 {"error":"the assistant could not answer"}` when the model service
  or the query API failed, `504` when the answer ran out of time. The upstream's own
  message is in the api log, not in the response.

### `POST /api/chat/stream` (2026-09-22)

The same question, answered as it is produced. Same body, plus `"voice"` — a voice's
name, or `true` for the deployment's own — to have the answer spoken, and an optional
`"style"` — `{ "language": "" | "vi" | "en", "length": "" | "full" | "short", "revenue":
"" | "recognised" | "shipped" }` — for how this person wants their answers, which the
interface keeps with the account's preferences (`assistant.voice`, `assistant.style`).
The response is `text/event-stream`; the events, in order:

```
event: text    data: { "delta": "Doanh thu " }              the answer, as the model writes it
event: query   data: { "query": …, "rowCount": 4 }          each query, as it runs
event: done    data: { "answer": …, "queries": …, "history": … }   the reply, the moment the text is complete
event: audio   data: { "pcm": "<base64>", "rate": 24000 }   the voice, 16-bit mono PCM — after `done`, until the stream ends
event: error   data: { "error": "failed" | "timeout" }      instead of `done`
```

`done` carries exactly what `/api/chat` returns, so the conversation can go on from it;
the voice goes on after it, because speaking is slower than writing, and a new question
may cut it off by closing the stream. A `text` delta may arrive before a `query` — the
model sometimes says what it is about to look up. Text and voice are the same answer:
the voice is the text read aloud, with markdown taken out and money figures said as
"200,5 tỷ" rather than to the đồng.

What leaves the deployment: the question, the conversation, the model's own description
of the semantic layer (names and descriptions, no rows), and the rows each query
returned — at most 500 per query, aggregated as the query asked. Nothing from
`raw.records`. The model service is asked with `store: false`, so it keeps none of it.
A deployment that must not send figures to a model service leaves the key unset and
has no assistant. With a voice, the answer's text is also sent to the speech model,
one sentence at a time.

### `GET /api/assistant` (2026-09-22)

What the assistant offers this person: `{ "available": true, "suggestions": [...],
"voice": { "default": "Kore", "voices": [{ "name": "Kore", "style": "Firm" }, …] } }`.
`suggestions` is what the administrator set, empty for the interface's own; `voice.default`
is empty when the deployment does not speak. `POST /api/assistant/voice-sample` with
`{ "voice": "Kore" }` answers `audio/wav`, one sentence in that voice, kept once made.

### `GET`, `PUT /api/admin/assistant`, `POST /api/admin/assistant/test` (2026-09-22)

The assistant's configuration for the whole deployment, for an **administrator** — an
account whose scope is `*`; any other answers `403`. `GET` returns `settings` (`enabled`,
`model`, `voice`, `speechModel`, `rules`, `suggestions`; the key never), whether a key is
set and its last four characters, whether it came from the environment or was saved,
and the lists to choose from (`models`, `speechModels`, `voices`). `PUT` saves the same
shape; `apiKey` replaces the key when given and keeps it when empty, `clearApiKey` drops
the saved one so the environment's is used again; `400` names what could not be saved.
What is saved overrides the environment file for the deployment from the next question,
with no restart; the environment fills in what was left empty. `POST …/test` tries the
settings as sent against the model service without saving and answers `{ "ok", "model",
"voice", "answer", "voiceBytes", "error" }`. `rules` is guidance added to the assistant's
instruction, after the rules built in, never in their place.

### The query API

`POST /cubejs-api/v1/load`, with the token from `/api/token`:

```
Authorization: <token>
```

```json
{
  "measures": ["Sales.net_revenue", "Sales.gross_margin"],
  "dimensions": ["Sales.branch_id"],
  "timeDimensions": [{ "dimension": "Sales.revenue_date", "granularity": "month" }]
}
```

The token carries the user's scope. Rows outside it are filtered server-side, before the
query runs, and there is nothing the client can send that widens it.

Two details of the query api the first frontend needed: a query whose time dimension
carries `compareDateRange` must be sent as `{ "query": …, "queryType": "multi" }`, and its
answer arrives as `results`, one per range in order; and `GET /cubejs-api/v1/meta`, with
the same token, describes every cube, measure and dimension with titles — the report
builder reads its lists from there rather than carrying its own.

## What exists to ask for today

### `Sales` — one row per document line

| Measure | Meaning |
|---|---|
| `net_revenue` | Revenue on every line |
| `cogs` | Cost of goods, where the source has written one |
| `net_revenue_costed` | Revenue on lines that have a cost |
| `uncosted_revenue` | Revenue on lines that do not |
| `gross_margin` | `net_revenue_costed − cogs` |
| `gross_margin_pct` | The same as a ratio, `null` rather than an error when the denominator is zero |
| `line_count` | Document lines |
| `invoice_count` | Distinct invoices — **avoid on default views**, see below |

Dimensions: `branch_id`, `revenue_date` (time), `doc_date` (time), `currency`,
`posting_state`, `item_id`, `item_name`, `invoice_id`, `is_costed`.

### `Customers`

Dimensions: `customer_id`, `customer_name`, `tax_code`, `customer_group_code`,
`segment`, `segment_label`, `channel_code`, `channel_label`, `customer_type_code`,
`customer_type_label`, `region_code`, `region_label`, `suspended_code`,
`suspended_label`, `payment_terms_days` (2026-09-16). Measure: `count`.

### `GeneralLedger` — one journal line (2026-09-16)

The profit and loss, from the books. Every result measure sums the lines whose account
carries the role in `cfg_account_map`, and every one of them leaves the period-close
journals out — `is_closing` — because those move the result accounts to `911` at month
end and would make a closed month read as zero. Costs are positive numbers; profit is
revenue less costs.

| Measure | Meaning |
|---|---|
| `revenue` | Credits to revenue accounts, before deductions |
| `revenue_deduction` | Discounts, returns, allowances |
| `net_revenue` | `revenue − revenue_deduction` |
| `cogs` | Cost of goods sold |
| `gross_profit` | `net_revenue − cogs` |
| `gross_margin_pct` | The same as a ratio, `null` when net revenue is zero |
| `selling_expense`, `admin_expense` | Operating expense groups |
| `operating_profit` | `gross_profit − selling_expense − admin_expense` |
| `financial_income`, `financial_expense`, `other_income`, `other_expense` | Below the operating line |
| `profit_before_tax` | `operating_profit + financial_income − financial_expense + other_income − other_expense` |
| `income_tax` | |
| `net_profit` | `profit_before_tax − income_tax` |
| `debit`, `credit`, `line_count` | The ledger as it is, closing journals included; slice by `is_closing` |

Dimensions: `branch_id`, `posting_date` (time), `account_code`, `account_role`,
`journal_id`, `doc_type`, `doc_ref`, `partner_id`, `currency`, `is_closing`. Joins to
`Accounts`, and (2026-09-16) to `Customers` on `partner_id`, so recognised revenue can be
split by `Customers.segment`; a line whose partner is not a customer lands in the null
segment. **The cockpit's headline revenue is recognised revenue excluding
`segment = internal`**, with the internal part shown beside it.

**`GeneralLedger.net_revenue` and `Sales.net_revenue` are different numbers, on purpose.**
The ledger holds recognised revenue: a sales document whose revenue is not yet posted
(`Sales.posting_state = K`) is not in it, and a revenue
adjustment made on a journal voucher is in it and not in `Sales`. For the posted sales
documents the two agree to the đồng, and a test holds them there. A tile that says
"revenue" has to say which one it shows.

### `SalesOrders` — one order line

| Measure | Meaning |
|---|---|
| `booked_amount` | Value ordered, by `order_date` |
| `open_amount` | Value still to ship — the backlog. A line shipped beyond its order counts zero, not negative |
| `late_amount` | Open value past its promised date |
| `qty_ordered`, `qty_delivered`, `qty_open` | Quantities; `qty_open` keeps its sign so over-delivery can be seen |
| `line_count`, `open_line_count`, `late_line_count` | |

Dimensions: `branch_id`, `order_date` (time), `promised_date` (time, null where
the source records none), `order_id`, `customer_id`, `item_id`, `currency`, `status_raw`,
`is_open`, `is_late`. Joins to `Customers` and `Items`.

Where a source never closes orders by hand, what has shipped is what the
invoices say, and a line nobody will ever ship stays open. Show the backlog by
`order_date` so that the old part of it is visible as old.

### `CashMovements` — one side of one posting on an account that holds money

| Measure | Meaning |
|---|---|
| `inflow` | Money arriving on cash and bank accounts, gross |
| `outflow` | Money leaving, gross, as a positive number |
| `net_flow` | `inflow − outflow` |
| `inflow_external`, `outflow_external` | The same with the company's own transfers taken out — money that arrived from or left to somebody else (2026-09-16). **Use these on a tile**: transfers can be a large part of the gross |
| `transfers` | Money moved between the company's own accounts, counted once |
| `collections` | Inflows whose other side is a receivable: customers paying what they owed. The figure a collections plan is measured on |
| `supplier_payments` | Outflows whose other side is a payable |
| `line_count` | |

Dimensions: `branch_id`, `movement_date` (time), `cash_account_code`,
`cash_account_role` (`cash` or `bank`), `direction`, `partner_id`, `doc_type`, `doc_ref`,
`currency`, `counterpart_role`, `is_transfer`. Joins to `Accounts` and `Customers`.

Gross flows include transfers between two cash accounts — out of one, into the other —
so at company level `inflow` and `outflow` are both inflated by them and `net_flow` is
the figure that means cash moved. Per account they read as a bank statement does. The
balance is `CashBalances`, on a deployment whose source states an opening; the first
source does not, so it has no `CashBalances`, because a balance derived from movements
alone would start every account at zero.

### `Targets` — one planned figure per month, branch and metric (2026-09-16)

| Measure | Meaning |
|---|---|
| `target_value` | The plan, local currency |

Dimensions: `branch_id`, `period_start` (time, the first of the month), `metric` — one of
`net_revenue`, `gross_margin`, `collections`, `order_intake`, `purchases`. **Always
filter `metric` to one value**; a sum across metrics adds revenue to purchases. Empty
until the business supplies a plan: show no attainment then, not zero percent. Attainment
is a ratio across two cubes — see below. Built on every deployment, because the plan
is a seed and not something a source provides.

### `Receivables` — one receivable document, as of the build (2026-09-16)

| Measure | Meaning |
|---|---|
| `billed_amount` | Face value; credit memos negative |
| `paid_amount` | Settled so far |
| `open_amount` | `billed_amount − paid_amount`, what customers owe now, net of credit balances — negative for a customer in credit |
| `gross_open_amount` | Open money on the documents that are owed — before credit balances net against it |
| `overdue_amount` | Open money whose due date has passed |
| `overdue_pct` | `overdue_amount / gross_open_amount`, `null` when nothing is owed — over the gross, because against the net a credit balance pushes the share past one |
| `document_count`, `open_document_count` | |

Dimensions: `branch_id`, `doc_type` (`invoice`, `credit_memo`), `doc_no`, `doc_date`
(time), `due_date` (time), `customer_id`, `currency`, `is_open`, `days_past_due`
(negative before the due date), `aging_bucket`, `aging_label`, `status_raw`,
`last_settled_at` (time). Joins to `Customers`.

`aging_bucket` is the business's own bucketing from `cfg_aging_bucket`, null once a
document is settled — so a breakdown by bucket is a breakdown of open money and the
buckets sum to `open_amount`, with one exception below.

**Where the receivables are derived from the ledger** — a deployment whose source keeps
no receivable book — `doc_type` is the ledger's own document code rather than
`invoice`/`credit_memo`, and two more values appear: `opening`, the balance the customer
carried in on the first day of history, due that day; and `unapplied_credit`, what the
customer paid beyond every document — a zero total, a negative `open_amount`, no due date
and therefore no bucket. Show it as its own line ("credit balance"); it is the one open
amount the buckets do not contain. How the balance is split across documents on such a
deployment is a rule (oldest first); the balance per customer is the ledger's, to the
đồng, and a build test holds it there.

**Where the source records no payment terms, every document is overdue from the day after
it is issued.** `payment_terms_days` is 0 or null there, so `due_date = doc_date` and the
buckets measure the age of the debt, not the days past an agreed term. Say "days since
invoice" on the tile until the business supplies standard terms, which is a rule to add, not a column. `overdue_amount` is defined on the due date, not on the
bucket names, so it survives a deployment renaming its buckets; a seed that counts the
due day itself as overdue makes the two views differ by that day's documents.

### `ReceivablesAging` — one open receivable at each month end — **snapshot** (2026-09-16)

| Measure | Meaning |
|---|---|
| `open_amount` | Owed at the month end, net of customers' credit balances |
| `gross_open_amount` | Owed at the month end on the documents that were owed, before credit balances — the base `Receivables.gross_open_amount` uses today, so a position compares with the month ends before it (2026-09-18) |
| `overdue_amount` | Of which past due at the month end |
| `overdue_pct` | Over the net open money at the month end |
| `open_document_count` | |

Dimensions: `branch_id`, `snapshot_date` (time), `ar_document_id`, `doc_type`, `doc_date`
(time), `due_date` (time), `customer_id`, `currency`, `days_past_due` (as of the
snapshot), `aging_bucket`, `aging_label`. Joins to `Customers`. **No row for today**:
the current position is `Receivables`.

### `Payables`, `PayablesAging` (2026-09-16)

The mirror of the two above, with `supplier_id` for `customer_id`, `ap_document_id` for
`ar_document_id`, and a join to `Suppliers`. Same measures, same meanings, same snapshot
rule on `PayablesAging`.

### `Purchases` — one purchase invoice line (2026-09-16)

| Measure | Meaning |
|---|---|
| `net_amount` | Before VAT |
| `vat_amount` | |
| `qty` | Units — meaningful within one item or one `uom` |
| `line_count` | |
| `invoice_count` | Distinct invoices — same caveat as `Sales.invoice_count` |

Dimensions: `branch_id`, `doc_date` (time), `invoice_id`, `supplier_id`, `warehouse_id`,
`item_id`, `uom`, `currency`, `status_raw`. Joins to `Suppliers` and `Items`.

Where the source keeps no purchase book, the lines are derived from the journals that
credit a payable — goods into stock and services into expense alike — with the journal's
VAT spread over its lines by amount; `uom` is null there, `invoice_id` is the journal.

### `Accounts`, `Items`, `Suppliers`, `Warehouses`, `Branches`

Dimension cubes: `Accounts` (`account_code`, `account_name`, `parent_code`,
`account_role`), `Items` (`item_id`, `item_name`, `item_group_code`, `uom`, `is_active`),
`Suppliers` (`supplier_id`, `supplier_name`, `tax_code`, `supplier_group_code`,
`is_active`, `payment_terms_days`), `Warehouses` (`warehouse_id`, `warehouse_name`, `branch_id`),
`Branches` (`branch_id`, `branch_name`; 2026-09-17). Each has a `count`. `Warehouses` and
`Branches` are filtered to the token's scope like a fact, because their rows name
branches.

`Branches` is the list a unit picker offers and the name a table shows beside a
`branch_id`: one row per value the facts carry, in the token's scope, with the name
from `cfg_code_label` or the code where no name was given. It has no join to the fact
cubes — a query pairs a fact's `branch_id` with a name on the client, from this list —
so it never appears in a query with a fact, and a report that breaks a fact down by
`branch_id` still returns codes. What a value stands for is the deployment's business:
companies of a group, branches or plants, and the interface calls them *đơn vị* for that reason.

### `InventoryBalances` — one item in one warehouse at one month end — **snapshot**

| Measure | Meaning |
|---|---|
| `value` | Stock at cost |
| `qty` | Units — meaningful within one item or one `Items.uom` |
| `position_count` | Item-warehouse positions held |

Dimensions: `branch_id` (the warehouse's), `snapshot_date` (time), `is_current`,
`warehouse_id`, `item_id`, `last_movement_date` (time; null when the position has never
moved, and null throughout on a source that states its balances rather than its
movements). Joins to `Items` and `Warehouses`. Positions at zero are not rows.
Slow-moving stock is a filter on `last_movement_date`; the threshold is the business's
to choose and the interface's to show beside the figure.

Two sources of the rows, by deployment: a source that states its stock — a report at
every month end — is shown as stated, and `is_current` marks the **latest month end**,
not today, so the current figure is up to a month old and the interface says the date
beside it; a source that states an opening and its movements has the balance derived at
every month end and today.

### `InventoryMovements` — one stock transaction, signed

Absent for good, rather than pending, where a system posts no receipt of goods through
the ledger and keeps no stock book: movements derived there would be wrong rather than
missing, and the tile stays hidden.

| Measure | Meaning |
|---|---|
| `qty_in`, `value_in` | Receipts, gross |
| `qty_out`, `value_out` | Issues, gross, as positive numbers |
| `net_qty`, `net_value` | Receipts less issues; transfers between warehouses cancel |
| `line_count` | |

Dimensions: `branch_id`, `movement_date` (time), `warehouse_id`, `item_id`,
`movement_type` (`receipt`, `issue`), `doc_type`, `doc_ref`. Joins to `Items` and
`Warehouses`.

## Written against the fixture, provisional until a deployment builds them (2026-09-16)

What is here is `CashBalances`: it needs an opening balance per cash account, stated by
whoever keeps the books. An opening of zero that is not true produces balances below zero,
which no account can hold, and the build refuses it.

It was written against `SOURCE=fixture`, its numbers checked against the rows, and its
scope and snapshot rules verified through the running query API. What has not happened
is a build on real data, and real data is what has found every trap so far — so **this
name is provisional**: it may still be renamed without a `SchemaContract` bump until a
deployment builds the table behind it. From that build on it is under the additive-only
rule like everything above. A cube crosses that line by being moved above this heading,
with the date.

Which of them a deployment has is decided by its source: a cube on a table the source
does not provide answers *relation does not exist* — loudly, not with zeros. `GET
/cubejs-api/v1/meta` still lists it, so the interface must treat a tile's cube as
optional and hide the tile on that error rather than show it empty.

### `CashBalances` — one account at one month end, and today — **snapshot**

| Measure | Meaning |
|---|---|
| `balance` | Money on the account at the snapshot |
| `account_count` | Accounts carrying a balance at the snapshot |

Dimensions: `branch_id`, `snapshot_date` (time), `is_current`, `cash_account_code`. Joins
to `Accounts`, which is where `account_role` (`cash` or `bank`) comes from.

## Snapshot cubes are never summed across snapshots

`CashBalances`, `ReceivablesAging`, `PayablesAging` and `InventoryBalances` hold one row
per month end (and, for the first and last, one for today). Adding two snapshots together
is not a total but a multiple: a year of month-end cash balances summed is twelve times
the cash. The query layer refuses such a query with HTTP 500 and the message *holds one
row per snapshot and cannot be summed across them*. A query that touches one of these
cubes anywhere — measure, dimension, filter, time dimension — must do one of:

- break down by `snapshot_date` at **`day` or `month`** granularity — one snapshot per
  bucket; `week`, `quarter` and `year` are refused, because a bucket that wide can hold
  two;
- give `snapshot_date` a `dateRange` whose two ends are the same day;
- filter `snapshot_date` `equals` one value;
- filter `is_current` `equals` `true` (not on the aging cubes, which have no current row).

A pin inside an `or` does not count. Grouping by `is_current` does not count. A trend
tile asks by month; a position tile filters to `is_current` or to one month end.

## Ratios across two cubes are computed by the interface, from these formulas

A ratio whose numerator and denominator live in different fact cubes cannot be a measure:
a measure belongs to one cube, and two fact cubes never join. The interface asks for the
two sides and divides. **These formulas are part of the contract** — the definition of a
figure lives here, once, and every view that shows the figure computes it this way and
says so beside it:

| Figure | Formula | Sides |
|---|---|---|
| Attainment | `actual / Targets.target_value` for the same month and branch, with `metric` picked to match: `net_revenue` → `GeneralLedger.net_revenue`, `gross_margin` → `GeneralLedger.gross_profit`, `collections` → `CashMovements.collections`, `order_intake` → `SalesOrders.booked_amount`, `purchases` → `Purchases.net_amount` | flow / plan |
| DSO, days | `Receivables.open_amount (is_current or one month end) / GeneralLedger.net_revenue over the trailing 3 calendar months × days in those months` | position / flow |
| DPO, days | `Payables.open_amount / Purchases.net_amount over the trailing 3 calendar months × days in those months` | position / flow |
| DIO, days | `InventoryBalances.value (one snapshot) / GeneralLedger.cogs over the trailing 3 calendar months × days in those months` | position / flow |
| Cash conversion cycle, days | `DSO + DIO − DPO`, each as above (2026-09-18) | days |

Trailing three calendar months, not the current month to date: a month in progress
makes the denominator small and the figure spike on the first of every month. When the
plan is empty, or the denominator is zero, the figure is blank — never zero, never
infinity.

A query may name two fact cubes as long as every dimension it groups by belongs to a
dimension cube they both join (the query API answers each side separately and merges on
the shared dimension), or as long as it groups by nothing — that is how one request can
fetch both sides of a ratio by `Customers.segment`. It refuses, with *Can't find join
path*, the moment a dimension belongs to one of the facts.

## Never join two fact cubes

`Sales`, `GeneralLedger`, `SalesOrders`, `CashMovements` and the rest do not join to each
other, and no join between them will be declared. A join between two facts multiplies
every measure through it and answers with a plausible number. The shared-dimension merge
above is not a join: each side is aggregated alone before the two meet.

Every code is served as the source spells it, with the business's label beside it in a
seed-fed `*_label` dimension; show the label when it is there and the code when it is
not. Do not invent a label in the frontend — a code without one is a seed row to add.

`segment` takes `export`, `domestic`, `internal`, `other`. **Slice or filter on it on any
revenue view**: `internal` is sales to companies in the same group, and a
total that folds it in overstates the business by them.

## Four things the interface has to get right

**1. Freshness comes from `/api/meta`, never from the fact that a query answered.** The
query layer serves a cached number while refreshing behind it, so a response can be
correct, fast, and out of date, with nothing in it saying so. Show `dataUpdatedAt`.

**2. Compare the contract with `>`, not `!=`.**

```js
if (meta.contract > __CONTRACT__) showReloadBanner()
```

During a deploy the frontend is briefly newer than the backend, and `!=` would show a
banner for a mismatch that is not a problem. `contract` is its own integer, not a release
number.

**3. Show `uncosted_revenue` next to any margin.** Margin covers only the revenue whose cost
has been posted. A margin figure
without its coverage beside it invites a conclusion the number does not support. The
`is_costed` dimension slices the same thing.

**4. Treat the local-currency amount of `posting_state = K` as provisional.** Those
lines may carry a provisional FX rate, so their
`net_revenue` moves when they are posted. Say so wherever a figure is broken out by
`posting_state`, and reconcile `C` against the ledger, `K` against the export book.

**5. Keep `invoice_count` off default views.** It scans the whole fact table and, unlike every other measure, cannot be made
faster by a rollup: distinct counts per day cannot be added into a count for the month.
Fine in a drill-down someone asked for; the wrong thing to put on a dashboard that loads on
sign-in.

## What is provisional

The rules that produce the numbers are each deployment's own, kept in `cfg_*` and not in
code — `docs/business-rules.md` has each one and what it costs if wrong.

The one that matters for the interface: **which posting state counts as revenue**. Both are
counted in `Sales` by the shipped rules. `K` is a document raised but not yet booked — for an export, goods
that have left the warehouse whose revenue waits on the exchange rate being fixed. So
`Sales.net_revenue` is shipped revenue, `GeneralLedger.net_revenue` is recognised
revenue, and the `K` tile is the part in between, with a provisional rate. That is why
`posting_state` is a dimension rather than a filter applied out of sight — the interface
can show which side of it a figure comes from.
