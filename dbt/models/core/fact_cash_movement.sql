-- One side of one posting on a receipt or payment document, on an account
-- that holds money. Inflows positive, outflows negative, in local currency;
-- the document currency amount travels beside it for tracing.
--
-- Staging carries both sides of every posting, because a receipt or payment
-- document does not promise that cash moved: a payment can settle a supplier
-- straight from a loan, and a transfer between two cash accounts is money
-- leaving one and arriving in the other. Which accounts hold money is the
-- account map's to say, so the sides that land on one are kept here and the
-- rest — the receivable a receipt settles, the expense a payment books — are
-- not cash and are left out.
{{ config(
    enabled=provided('cash_movement'),
    materialized='table',
    indexes=[
      {'columns': ['movement_date'], 'type': 'btree'},
      {'columns': ['cash_account_code']},
      {'columns': ['branch_id']},
      {'columns': ['partner_id']}
    ]
) }}

select
    m.cash_movement_id,
    m.movement_date,
    m.cash_account_code,
    r.role                                              as cash_account_role,
    m.direction,
    case m.direction when 'in' then m.amount else -m.amount end       as signed_amount,
    case m.direction when 'in' then m.amount_orig else -m.amount_orig end as signed_amount_orig,
    m.partner_id,
    m.branch_id,
    m.doc_type,
    m.doc_ref,
    m.currency,
    m.fx_rate,
    m.memo,
    m.counterpart_account_code,
    -- What the money met on the other side of the posting: a receivable
    -- means a customer paid, a payable means a supplier was paid, cash or
    -- bank means it only changed pockets. Null when the map has no role for
    -- the account, which is a row for the map to gain, not a row to drop.
    c.role                                              as counterpart_role,
    coalesce(c.role in ('cash', 'bank'), false)         as is_transfer,
    m.fetched_at
from {{ ref('stg_cash_movement') }} m
join lateral ({{ account_role('m.cash_account_code') }}) r on r.role in ('cash', 'bank')
left join lateral ({{ account_role('m.counterpart_account_code') }}) c on true
