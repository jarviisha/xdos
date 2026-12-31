-- Fixture rows for the supplier entity.
{{ config(materialized='table') }}

select *, now() as fetched_at from (values
  ('S1','NCC 1','0200000001','NCC',true,45),
  ('S2','NCC 2','0200000002','NCC',true,null::int)
) as t(supplier_id, supplier_name, tax_code, supplier_group_code, is_active, payment_terms_days)
