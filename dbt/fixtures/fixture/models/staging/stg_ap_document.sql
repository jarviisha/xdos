-- Fixture rows for the ap_document entity.
{{ config(materialized='table') }}

select *, now() as fetched_at from (values
  ('AP1','invoice','PINV1','2026-07-01'::date,'2026-07-31'::date,'S1','B1','VND',1::numeric,900000::numeric,900000::numeric,900000::numeric,'2026-07-30'::date,'closed'),
  ('AP2','invoice','PINV2','2026-08-10','2026-09-09','S2','B2','VND',1,500000,500000,0,null,'open')
) as t(ap_document_id, doc_type, doc_no, doc_date, due_date, supplier_id, branch_id, currency, fx_rate, total_amount, total_amount_orig, paid_amount, last_settled_at, status_raw)
