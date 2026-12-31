-- Fixture rows for the inventory_balance entity: the stock at two month
-- ends as a source that states its balances would report it. The figures
-- agree with what the opening and the movements derive for those dates,
-- because a stated balance and a derived one must, and a test holds them
-- to it.
{{ config(materialized='table') }}

select *, now() as fetched_at from (values
  ('W1','I1','2026-07-31'::date,105::numeric,6300000::numeric),
  ('W1','I2','2026-07-31',45,2700000),
  ('W2','I1','2026-07-31',20,1200000),
  ('W1','I1','2026-08-31',105,6300000),
  ('W1','I2','2026-08-31',37,2200000),
  ('W2','I1','2026-08-31',20,1200000),
  ('W2','I2','2026-08-31',10,500000)
) as t(warehouse_id, item_id, as_of_date, qty, value)
