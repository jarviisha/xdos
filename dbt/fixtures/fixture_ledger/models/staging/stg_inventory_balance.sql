-- Fixture rows for the inventory_balance entity: what W1 held at two month
-- ends, as a source that states its stock would report it. The figures are
-- what the ledger's movements derive for those dates, because where a
-- source states a balance and its books also allow one to be derived, the
-- two must agree, and a test holds them to it.
{{ config(materialized='table') }}

select *, now() as fetched_at from (values
  ('W1','I1','2026-01-31'::date,24::numeric,1410000::numeric),
  ('W1','I2','2026-01-31',9,440000),
  ('W1','I1','2026-02-28',24,1410000),
  ('W1','I2','2026-02-28',6,260000)
) as t(warehouse_id, item_id, as_of_date, qty, value)
