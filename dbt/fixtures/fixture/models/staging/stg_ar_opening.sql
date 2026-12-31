-- Fixture rows for the ar_opening entity. The fixture keeps a receivable book
-- (stg_ar_document), so core never reads these; they exist so the contract
-- has an executable row. The ledger-first path is proven by fixture_ledger.
{{ config(materialized='table') }}

select *, now() as fetched_at from (values
  ('C1','B1','2026-01-01'::date,0::numeric)
) as t(customer_id, branch_id, as_of_date, balance)
