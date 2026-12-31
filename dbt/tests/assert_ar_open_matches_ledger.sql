-- For a source whose receivables are derived from the ledger: how the balance is
-- split across documents is a rule, but the balance itself is the ledger's,
-- and the two must agree per partner and branch to the đồng — opening plus
-- everything posted since, against the sum of what the documents say is
-- open. A partner on either side and not the other is a failure too.
{{ config(enabled=(not provided('ar_document')) and derives('receivables') and provided('gl_entry', 'ar_opening')) }}

with ledger as (
    select branch_id, coalesce(partner_id, '') as partner_id,
           sum(debit_amount - credit_amount) as posted
    from {{ ref('fact_gl_entry') }}
    where account_role = 'receivable' and not is_closing
    group by 1, 2
),

opening as (
    select branch_id, customer_id as partner_id, balance
    from {{ ref('stg_ar_opening') }}
),

books as (
    select coalesce(l.branch_id, o.branch_id) as branch_id,
           coalesce(l.partner_id, o.partner_id) as partner_id,
           coalesce(o.balance, 0) + coalesce(l.posted, 0) as balance
    from ledger l
    full outer join opening o on o.branch_id = l.branch_id and o.partner_id = l.partner_id
),

documents as (
    select branch_id, coalesce(customer_id, '') as partner_id, sum(open_amount) as open_amount
    from {{ ref('fact_ar_document') }}
    group by 1, 2
)

select coalesce(b.branch_id, d.branch_id) as branch_id,
       coalesce(b.partner_id, d.partner_id) as partner_id,
       b.balance, d.open_amount
from books b
full outer join documents d on d.branch_id = b.branch_id and d.partner_id = b.partner_id
where abs(coalesce(b.balance, 0) - coalesce(d.open_amount, 0)) > 1
