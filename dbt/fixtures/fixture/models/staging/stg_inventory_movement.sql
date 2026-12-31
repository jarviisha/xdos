-- Fixture rows for the inventory_movement entity.
{{ config(materialized='table') }}

select *, now() as fetched_at from (values
  ('IM1','2026-07-01'::date,'W1','I1','receipt',15::numeric,900000::numeric,'purchase','PINV1'),
  ('IM2','2026-07-10','W1','I1','issue',-10,-600000,'invoice','INV1'),
  ('IM3','2026-07-10','W1','I2','issue',-5,-300000,'invoice','INV1'),
  ('IM4','2026-08-20','W1','I2','issue',-8,-500000,'invoice','INV3'),
  ('IM5','2026-08-10','W2','I2','receipt',10,500000,'purchase','PINV2')
) as t(inventory_movement_id, movement_date, warehouse_id, item_id, movement_type, qty, value, doc_type, doc_ref)
