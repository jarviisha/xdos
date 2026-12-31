-- Balance of each cash account at each month end, and today. Derived: an
-- opening balance the source states, plus every movement since. There is no
-- balance fact to collect, and deriving it means the balance and the
-- movements can never disagree.
{{ config(
    enabled=provided('cash_movement', 'cash_opening'),
    materialized='table',
    indexes=[
      {'columns': ['snapshot_date'], 'type': 'btree'},
      {'columns': ['cash_account_code']},
      {'columns': ['branch_id']}
    ]
) }}

with stated as (
    -- The latest opening the source states per account: a later opening
    -- supersedes an earlier one, and movements before it are already in it.
    select distinct on (cash_account_code, branch_id)
           cash_account_code, branch_id, as_of_date, balance
    from {{ ref('stg_cash_opening') }}
    order by cash_account_code, branch_id, as_of_date desc
),

opening as (
    -- An account that moves but has no stated opening starts at zero the day
    -- before its first movement. Without this it would have no balance at
    -- all, and an account with money in it would be missing from the total.
    select * from stated
    union all
    select m.cash_account_code, m.branch_id,
           min(m.movement_date) - 1, 0::numeric
    from {{ ref('fact_cash_movement') }} m
    left join stated s on s.cash_account_code = m.cash_account_code and s.branch_id = m.branch_id
    where s.cash_account_code is null
    group by 1, 2
),

snapshot as (
    select date_day as snapshot_date, false as is_current
    from {{ ref('dim_date') }}
    where is_month_end and date_day < current_date
    union all
    select current_date, true
),

movement as (
    select cash_account_code, branch_id, movement_date, signed_amount
    from {{ ref('fact_cash_movement') }}
)

select
    s.snapshot_date,
    s.is_current,
    o.cash_account_code,
    o.branch_id,
    o.balance + coalesce(sum(m.signed_amount), 0)   as balance
from opening o
join snapshot s on s.snapshot_date >= o.as_of_date
left join movement m
       on m.cash_account_code = o.cash_account_code
      and m.branch_id = o.branch_id
      and m.movement_date > o.as_of_date
      and m.movement_date <= s.snapshot_date
group by 1, 2, 3, 4, o.balance
