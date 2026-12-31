-- Fixture rows for the ap_opening entity; see stg_ar_opening.
{{ config(materialized='table') }}

select *, now() as fetched_at from (values
  ('S1','B1','2026-01-01'::date,0::numeric)
) as t(supplier_id, branch_id, as_of_date, balance)
