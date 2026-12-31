-- Fixture rows for the ap_settlement entity.
{{ config(materialized='table') }}

select *, now() as fetched_at from (values
  ('PS1','AP1','2026-07-30'::date,900000::numeric)
) as t(ap_settlement_id, ap_document_id, settled_at, amount)
