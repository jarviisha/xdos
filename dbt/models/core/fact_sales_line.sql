-- One document line, always. What varies between deployments is which ledger
-- accounts mean revenue and which mean cost, and which document states count —
-- both of which live in cfg_* seeds, not here.
--
-- Revenue and cost are found by account, never by position. A
-- source can carry the cost account in one slot and the revenue account in
-- another on nearly every line, and the exceptions are not noise: they are
-- lines crediting accounts outside the revenue range. Reading by position
-- folds those into revenue without a word.
{{ config(
    materialized='table',
    indexes=[
      {'columns': ['revenue_date'], 'type': 'btree'},
      {'columns': ['branch_id']},
      {'columns': ['customer_id']}
    ]
) }}

with account as (
    select trim(account_prefix) as account_prefix, trim(role) as role
    from {{ ref('cfg_account_map') }}
),

line as (
    -- Which states count is configuration. An unmapped state is excluded
    -- rather than assumed: a join, not a left join, so a state nobody has
    -- classified cannot quietly become revenue.
    select l.*
    from {{ ref('stg_invoice_line') }} l
    join {{ ref('cfg_status_map') }} m on m.status_raw = l.status_raw
    where m.is_revenue
),

-- The four posting slots, one row each, so the account map is applied once
-- instead of being repeated per slot with the slot number baked in.
posting as (
    select invoice_line_id, posting1_debit as debit, posting1_credit as credit,
           posting1_amount as amount, posting1_amount_fx as amount_fx from line
    union all
    select invoice_line_id, posting2_debit, posting2_credit,
           posting2_amount, posting2_amount_fx from line
    union all
    select invoice_line_id, posting3_debit, posting3_credit,
           posting3_amount, null from line
    union all
    select invoice_line_id, posting4_debit, posting4_credit,
           posting4_amount, null from line
),

revenue as (
    select p.invoice_line_id,
           sum(p.amount)    as net_amount,
           sum(p.amount_fx) as net_amount_orig
    from posting p
    join account a on a.role = 'revenue' and p.credit like a.account_prefix || '%'
    group by 1
),

cogs as (
    select p.invoice_line_id, sum(p.amount) as cogs_amount
    from posting p
    join account a on a.role = 'cogs' and p.debit like a.account_prefix || '%'
    group by 1
)

select
    l.invoice_line_id,
    l.invoice_no                          as invoice_id,
    -- The source's document type code. The ledger reconciliation reads it
    -- to pick out the journals these very documents posted, and leave the
    -- manual revenue adjustments the books also hold to the ledger fact.
    l.doc_type,
    l.line_no,
    l.customer_id,
    l.branch_id,
    l.item_id,
    l.item_name,
    l.warehouse_id,

    l.doc_date,
    -- The source carries no delivery date, so document date is the only date
    -- revenue could be recognised on. When a source arrives that has one, this
    -- is where cfg_metric_rule starts earning its place.
    l.doc_date                            as revenue_date,

    -- The source's own posting state, carried as a dimension rather than
    -- resolved here. It separates almost exactly along domestic and export
    -- sales, so anyone reading a revenue figure can see which of the two they
    -- are looking at instead of trusting that a rule got it right.
    l.status_raw                          as posting_state,

    l.currency,
    l.fx_rate,
    l.qty,
    l.uom,

    -- Already in local currency: the source posts the converted amount beside
    -- the document-currency one. Multiplying by the rate here would double the
    -- conversion on every foreign-currency line.
    coalesce(r.net_amount, 0)             as net_amount,
    r.net_amount_orig,

    -- Null, never zero. A source may write cost only at period close, and
    -- some lines never receive one, so a zero here would read as a 100%
    -- margin on every one of them.
    nullif(c.cogs_amount, 0)              as cogs_amount,

    l.vat_amount,
    l.fetched_at
from line l
left join revenue r on r.invoice_line_id = l.invoice_line_id
left join cogs    c on c.invoice_line_id = l.invoice_line_id
