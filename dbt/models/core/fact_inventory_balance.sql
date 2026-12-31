-- Stock of each item in each warehouse at each month end, and at the latest
-- date the source states. Two ways to it, chosen per source: a source that
-- states its balances — a stock report at every month end — is believed as
-- stated, since its statement is the book; a source that states only an
-- opening has the balance derived from the movements since. Where a source
-- both states and could derive, the statement wins and a test holds the
-- derivation to it, so neither can drift from the other unseen.
--
-- A stated balance carries no movement, so the date stock last moved is
-- unknown there, and "current" is the latest date stated — the last month
-- end — rather than today.
{{ config(
    enabled=(provided('inventory_balance') and provided('warehouse'))
         or ((provided('inventory_movement') or (derives('stock') and provided('gl_entry'))) and provided('inventory_opening', 'warehouse')),
    materialized='table',
    indexes=[
      {'columns': ['snapshot_date'], 'type': 'btree'},
      {'columns': ['warehouse_id']},
      {'columns': ['item_id']},
      {'columns': ['branch_id']}
    ]
) }}

{% if provided('inventory_balance') %}

select
    b.as_of_date                                    as snapshot_date,
    b.as_of_date = max(b.as_of_date) over ()        as is_current,
    b.warehouse_id,
    w.branch_id,
    b.item_id,
    b.qty,
    b.value,
    null::date                                      as last_movement_date
from {{ ref('stg_inventory_balance') }} b
join {{ ref('dim_warehouse') }} w on w.warehouse_id = b.warehouse_id
where b.qty <> 0 or b.value <> 0

{% else %}

select * from {{ ref('int_inventory_balance_derived') }}

{% endif %}
