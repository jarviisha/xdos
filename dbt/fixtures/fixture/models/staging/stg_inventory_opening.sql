-- Fixture rows for the inventory_opening entity.
{{ config(materialized='table') }}

select *, now() as fetched_at from (values
  ('W1','I1','2026-06-30'::date,100::numeric,6000000::numeric),
  ('W1','I2','2026-06-30',50,3000000),
  ('W2','I1','2026-06-30',20,1200000)
) as t(warehouse_id, item_id, as_of_date, qty, value)
