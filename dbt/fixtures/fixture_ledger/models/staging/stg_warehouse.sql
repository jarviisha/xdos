-- Fixture rows for the warehouse entity: one warehouse, in branch B1.
{{ config(materialized='table') }}

select *, now() as fetched_at from (values
  ('W1','Kho 1','B1')
) as t(warehouse_id, warehouse_name, branch_id)
