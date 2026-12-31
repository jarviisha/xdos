-- Fixture rows for the inventory_opening entity: what W1 held on the day
-- the ledger begins. I1 20 units, I2 4 units.
{{ config(materialized='table') }}

select *, now() as fetched_at from (values
  ('W1','I1','2026-01-01'::date,20::numeric,1200000::numeric),
  ('W1','I2','2026-01-01',4,240000)
) as t(warehouse_id, item_id, as_of_date, qty, value)
