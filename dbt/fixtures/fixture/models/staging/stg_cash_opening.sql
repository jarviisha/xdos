-- Fixture rows for the cash_opening entity.
{{ config(materialized='table') }}

select *, now() as fetched_at from (values
  ('1111','B1','2026-06-30'::date,500000::numeric),
  ('1121','B1','2026-06-30',10000000),
  ('1121','B2','2026-06-30',3000000)
) as t(cash_account_code, branch_id, as_of_date, balance)
