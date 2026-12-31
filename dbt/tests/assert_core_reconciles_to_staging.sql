-- The fact is rebuilt from staging on every run, and the two ways money moves
-- between them are both silent. A line that stops matching its state or its
-- account map leaves the totals and takes no row with it; a line that matches
-- twice is counted twice. Either way the table still looks full of plausible
-- rows, and every test that counts rows or checks for nulls still passes.
--
-- So the totals are recomputed here from staging in a deliberately different
-- shape than the model uses. The model joins the state map and the account map
-- to its rows; this asks whether a matching row exists. Set membership against
-- a bag join is the whole point of writing it twice: a seed that holds both
-- 511 and 5111 makes the model's join match one posting twice and double count
-- it, while `exists` still answers once. A duplicated document state does the
-- same to every line that carries it.
--
-- One đồng of tolerance on the money, because the amounts are rounded to it.
-- None on the line count: the grain is one document line, exactly.

with account as (
    select trim(account_prefix) as prefix, trim(role) as role
    from {{ ref('cfg_account_map') }}
),

counted as (
    select *
    from {{ ref('stg_invoice_line') }} l
    where exists (
        select 1
        from {{ ref('cfg_status_map') }} m
        where trim(m.status_raw) = l.status_raw
          and m.is_revenue
    )
),

staging as (
    select
        count(distinct l.invoice_line_id)::numeric as lines,
        sum(case when exists (
                select 1 from account a
                where a.role = 'revenue' and p.credit like a.prefix || '%'
            ) then coalesce(p.amount, 0) else 0 end) as revenue,
        sum(case when exists (
                select 1 from account a
                where a.role = 'cogs' and p.debit like a.prefix || '%'
            ) then coalesce(p.amount, 0) else 0 end) as cogs
    from counted l
    -- The four posting slots read in place. Amounts are summed per slot rather
    -- than per line because that is what the money is: one line can post
    -- revenue in one slot and cost in another.
    cross join lateral (values
        (l.posting1_debit, l.posting1_credit, l.posting1_amount),
        (l.posting2_debit, l.posting2_credit, l.posting2_amount),
        (l.posting3_debit, l.posting3_credit, l.posting3_amount),
        (l.posting4_debit, l.posting4_credit, l.posting4_amount)
    ) as p(debit, credit, amount)
),

core as (
    select
        count(*)::numeric                  as lines,
        coalesce(sum(net_amount), 0)       as revenue,
        -- Null where the source wrote no cost, which sums to the same total
        -- as skipping those lines and says so in one place instead of four.
        coalesce(sum(cogs_amount), 0)      as cogs
    from {{ ref('fact_sales_line') }}
),

compared as (
    select 'lines'   as figure, s.lines   as in_staging, c.lines   as in_core, 0::numeric as tolerance from staging s cross join core c
    union all
    select 'revenue' as figure, s.revenue as in_staging, c.revenue as in_core, 1::numeric as tolerance from staging s cross join core c
    union all
    select 'cogs'    as figure, s.cogs    as in_staging, c.cogs    as in_core, 1::numeric as tolerance from staging s cross join core c
)

select figure, in_staging, in_core, in_core - in_staging as difference
from compared
where abs(in_core - in_staging) > tolerance
