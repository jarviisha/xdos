-- Fixture rows for the item entity.
{{ config(materialized='table') }}

select *, now() as fetched_at from (values
  ('I1','Mặt hàng A','G1','m2',true),
  ('I2','Mặt hàng B','G1','m2',true)
) as t(item_id, item_name, item_group_code, uom, is_active)
