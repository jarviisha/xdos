# The business rules a deployment has to state

Two companies on the same ERP can answer these differently, so none is in code. Each is a
`cfg_*` table or an opening balance that the deployment saves from its console. This is
what to ask the people who keep the books, and what a wrong answer costs.

The cheapest check settles most of them at once: compare one closed month of the result
statement with the one the company printed, line by line.

| Ask | Where it goes | If it is wrong |
|---|---|---|
| Which accounts are revenue, cost, receivable, cash? | `cfg_account_map`, by prefix | Money lands on the wrong line. A prefix covering another counts twice |
| Which document states count as revenue, and which have reached the ledger? | `cfg_status_map` | Revenue is over- or understated, often for one segment only |
| Which states of an order, purchase, receivable or payable count? | `cfg_document_status` | Cancelled documents count, or live ones vanish. An unmapped state is excluded |
| Which customer groups are export, domestic, or inside the group? | `cfg_customer_segment` | Sales inside a group read as sales to the market |
| How is debt aged, and is a payment term recorded? | `cfg_aging_bucket` | Without terms the buckets show the age of the debt, not days overdue. Label them so |
| When do the fiscal year and the week start? | `cfg_calendar` | Quarters and years group wrongly |
| What do the codes and units mean? | `cfg_code_label` | Codes show instead of names; no figure moves |
| Is there a plan? | `cfg_target` | No attainment is shown |
| What was brought forward on the day the books begin? | `ar_opening`, `ap_opening`, `cash_opening`, `inventory_opening` | Receipts settle the wrong documents, and balances are off by the opening for good |

## Rules the model itself applies

**Receivables from the ledger are settled oldest first.** A source that records no
allocation of receipts gives no way to know which invoice one pays. The total per customer
is the ledger's and is tested to the đồng; the split across documents is this rule.
Oldest-first shows the debt as young as the ledger allows, so a collections team that
allocates by remittance advice will see more overdue, never less.

**An opening is never assumed zero.** "Nothing brought forward" is stated as an explicitly
empty model. A cash opening that is wrong shows itself as a balance below zero, which the
build refuses. A receivable opening that is wrong does not show itself at all.

**A missing cost is `null`, never zero.** Margin is taken over costed revenue only, with
`uncosted_revenue` beside it.

**A document raised but not posted is carried as such.** `Sales` counts shipped revenue and
`GeneralLedger` recognised revenue. They differ by the unposted documents, and a tile that
says "revenue" has to say which one it shows.
