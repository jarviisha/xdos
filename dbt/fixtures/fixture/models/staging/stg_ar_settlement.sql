-- Fixture rows for the ar_settlement entity.
{{ config(materialized='table') }}

select *, now() as fetched_at from (values
  ('AS1','AR1','2026-07-25'::date,1500000::numeric),
  ('AS2','AR3','2026-09-01',300000)
) as t(ar_settlement_id, ar_document_id, settled_at, amount)
