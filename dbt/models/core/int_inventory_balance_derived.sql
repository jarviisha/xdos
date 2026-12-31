-- Stock of each item in each warehouse at each month end, and today, derived
-- from an opening the source states plus the movements since, for the same
-- reason as cash: the balance and the movements can then never disagree.
--
-- This is the balance fact where the source states no balances of its own;
-- where it does, the fact is the source's statement and this is what a test
-- holds that statement against. Built as a table either way, so the test
-- reads the same rows the fact would have.
{{ config(
    enabled=(provided('inventory_movement') or (derives('stock') and provided('gl_entry'))) and provided('inventory_opening', 'warehouse'),
    materialized='table'
) }}

with stated as (
    select distinct on (warehouse_id, item_id)
           warehouse_id, item_id, as_of_date, qty, value
    from {{ ref('stg_inventory_opening') }}
    order by warehouse_id, item_id, as_of_date desc
),

opening as (
    -- An item that moves in a warehouse with no stated opening starts at
    -- zero the day before its first movement; otherwise a receipt into an
    -- empty warehouse would never show as stock.
    select * from stated
    union all
    select m.warehouse_id, m.item_id, min(m.movement_date) - 1, 0::numeric, 0::numeric
    from {{ ref('fact_inventory_movement') }} m
    left join stated s on s.warehouse_id = m.warehouse_id and s.item_id = m.item_id
    where s.warehouse_id is null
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
    select warehouse_id, item_id, movement_date, qty, value
    from {{ ref('fact_inventory_movement') }}
),

balance as (
    select
        s.snapshot_date,
        s.is_current,
        o.warehouse_id,
        o.item_id,
        o.qty   + coalesce(sum(m.qty), 0)    as qty,
        o.value + coalesce(sum(m.value), 0)  as value,
        -- When stock last moved, for the slow-moving view: a balance with no
        -- movement in months is a number somebody should look at.
        max(m.movement_date)                 as last_movement_date
    from opening o
    join snapshot s on s.snapshot_date >= o.as_of_date
    left join movement m
           on m.warehouse_id = o.warehouse_id
          and m.item_id = o.item_id
          and m.movement_date > o.as_of_date
          and m.movement_date <= s.snapshot_date
    group by 1, 2, 3, 4, o.qty, o.value
)

select
    b.snapshot_date,
    b.is_current,
    b.warehouse_id,
    w.branch_id,
    b.item_id,
    b.qty,
    b.value,
    b.last_movement_date
from balance b
join {{ ref('dim_warehouse') }} w on w.warehouse_id = b.warehouse_id
where b.qty <> 0 or b.value <> 0
