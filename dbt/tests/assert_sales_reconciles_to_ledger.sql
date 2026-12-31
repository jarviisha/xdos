-- The same revenue is stated twice, by the sales line and by the ledger, and
-- two facts that can drift apart will. Per branch and month, the sales fact
-- has to agree with the revenue accounts within one đồng per line — the
-- tolerance is for rounding, not for disagreement.
--
-- Three kinds of line are left out of the comparison on purpose. Closing
-- journals, because they move revenue to the result account at period end
-- and would zero every closed month. Sales lines in a state the map says
-- has not reached the ledger, because the books cannot be expected to hold
-- what has not been booked; that lag is the business's own, visible through
-- posting_state, and not a defect of either fact. And ledger journals of
-- any document type other than the sales documents' own: the books also
-- carry revenue adjusted by hand — a discount corrected at month end, a
-- service billed through a journal voucher — and that is revenue the
-- ledger fact reports and the sales fact rightly never will.
--
-- The last day either fact holds is left out on both sides. The entities
-- are collected one after another, and a document issued between the two
-- scans is in one fact and not the other until the next collection; the
-- day being collected is not complete in either, and comparing it reports
-- the clock rather than the money. That day is read from the data, not
-- from the calendar: a build run days after the last collection would
-- otherwise let the half-collected day back in.
{{ config(enabled=provided('invoice_line', 'gl_entry')) }}

with last_day as (
    select least(
        (select max(revenue_date) from {{ ref('fact_sales_line') }}),
        (select max(posting_date) from {{ ref('fact_gl_entry') }})
    ) as day
),
sales as (
    select f.branch_id, date_trunc('month', f.revenue_date)::date as month,
           sum(f.net_amount) as amount, count(*) as lines
    from {{ ref('fact_sales_line') }} f
    join {{ ref('cfg_status_map') }} m on m.status_raw = f.posting_state
    where m.is_posted
      and f.revenue_date < (select day from last_day)
    group by 1, 2
),
ledger as (
    select branch_id, date_trunc('month', posting_date)::date as month,
           sum(credit_amount - debit_amount) as amount
    from {{ ref('fact_gl_entry') }}
    where account_role = 'revenue'
      and not is_closing
      and posting_date < (select day from last_day)
      and doc_type in (select distinct doc_type from {{ ref('fact_sales_line') }})
    group by 1, 2
)
select coalesce(s.branch_id, l.branch_id) as branch_id,
       coalesce(s.month, l.month)         as month,
       s.amount as sales_amount,
       l.amount as ledger_amount
from sales s
full join ledger l on l.branch_id = s.branch_id and l.month = s.month
where abs(coalesce(s.amount, 0) - coalesce(l.amount, 0)) > coalesce(s.lines, 1)
