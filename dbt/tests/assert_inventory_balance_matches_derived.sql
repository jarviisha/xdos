-- Where a source states its stock balances and its books also allow them to
-- be derived, the two must agree on every date the source states: the fact
-- shows the statement, and a derivation that disagrees with it is a wrong
-- opening, a missing movement, or a report read for the wrong day. A đồng
-- of difference is a row here.
{{ config(enabled=provided('inventory_balance') and (provided('inventory_movement') or (derives('stock') and provided('gl_entry'))) and provided('inventory_opening', 'warehouse')) }}

with stated as (
    select as_of_date, warehouse_id, item_id, qty, value
    from {{ ref('stg_inventory_balance') }}
),

derived as (
    select snapshot_date as as_of_date, warehouse_id, item_id, qty, value
    from {{ ref('int_inventory_balance_derived') }}
    where snapshot_date in (select distinct as_of_date from stated)
)

select
    coalesce(s.as_of_date, d.as_of_date)     as as_of_date,
    coalesce(s.warehouse_id, d.warehouse_id) as warehouse_id,
    coalesce(s.item_id, d.item_id)           as item_id,
    s.qty                                    as stated_qty,
    d.qty                                    as derived_qty,
    s.value                                  as stated_value,
    d.value                                  as derived_value
from stated s
full outer join derived d
       on d.as_of_date = s.as_of_date
      and d.warehouse_id = s.warehouse_id
      and d.item_id = s.item_id
where s.warehouse_id is null
   or d.warehouse_id is null
   or abs(s.qty - d.qty) > 0.00001
   or abs(coalesce(s.value, 0) - coalesce(d.value, 0)) > 1
