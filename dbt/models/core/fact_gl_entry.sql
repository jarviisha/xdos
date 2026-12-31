-- One journal line. The ledger-first fact: profit and loss, and anything
-- else that is a sum over accounts, is read from here through the roles in
-- cfg_account_map rather than from account numbers written into a report.
--
-- Amounts are kept as the ledger keeps them, debit and credit as two
-- columns, with a signed amount beside them for the common case. A revenue
-- account's credit balance is positive revenue; that flip belongs to the
-- semantic layer, which knows which role it is summing.
--
-- Every journal is marked closing or not. At period end the books move the
-- profit-and-loss accounts to the closing account, and on the way may fold
-- deductions into revenue. Summed naively, a closed month's revenue is zero
-- and its deductions are counted twice. A closing journal is one that
-- touches the closing account, or one whose every line sits on a revenue or
-- deduction account: that fold is the only part of the close that does not
-- touch the closing account. The rule stops there. A journal moving money
-- between two expense accounts — selling to administrative, or an other
-- expense into administrative — is a reclassification the books mean, and
-- the result statement counts it: read as part of the close, it would put
-- the statement here at odds with the one the accountants print.
{{ config(
    enabled=provided('gl_entry'),
    materialized='table',
    indexes=[
      {'columns': ['posting_date'], 'type': 'btree'},
      {'columns': ['account_code']},
      {'columns': ['branch_id']},
      {'columns': ['partner_id']}
    ]
) }}

with line as (
    select e.*, r.role as account_role
    from {{ ref('stg_gl_entry') }} e
    left join lateral ({{ account_role('e.account_code') }}) r on true
),

journal as (
    select
        journal_id,
        -- An account with no role is not a revenue account, so a journal
        -- that touches one is not the fold; the coalesce is what keeps an
        -- unmapped line from being skipped by the aggregate.
        coalesce(bool_or(account_role = 'closing'), false)
        or bool_and(coalesce(account_role in ('revenue', 'revenue_deduction'), false)) as is_closing
    from line
    group by journal_id
)

select
    l.gl_line_id,
    l.journal_id,
    l.line_no,
    l.posting_date,
    l.account_code,
    l.account_role,
    l.debit_amount,
    l.credit_amount,
    l.debit_amount - l.credit_amount         as signed_amount,
    l.partner_id,
    l.branch_id,
    l.doc_type,
    l.doc_ref,
    l.currency,
    l.fx_rate,
    l.memo,
    -- The stock a line moves, where the system posts stock through the
    -- ledger; null elsewhere. Read by the stock and purchase derivations.
    l.item_id,
    l.warehouse_id,
    l.qty,
    j.is_closing,
    l.fetched_at
from line l
join journal j using (journal_id)
