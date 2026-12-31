-- Fixture rows for the ar_document entity.
{{ config(materialized='table') }}

select *, now() as fetched_at from (values
  ('AR1','invoice','INV1','2026-07-10'::date,'2026-08-09'::date,'C1','B1','VND',1::numeric,1500000::numeric,1500000::numeric,1500000::numeric,'2026-07-25'::date,'closed'),
  ('AR2','invoice','INV2','2026-08-05','2026-09-04','C2','B2','USD',25000,2500000,100,0,null,'open'),
  ('AR3','invoice','INV3','2026-08-20','2026-09-19','C3','B1','VND',1,800000,800000,300000,'2026-09-01','open'),
  ('AR4','credit_memo','CM1','2026-08-01','2026-08-01','C1','B1','VND',1,-100000,-100000,0,null,'open'),
  ('AR5','invoice','INV9','2026-08-25','2026-09-24','C1','B1','VND',1,999999,999999,0,null,'cancelled')
) as t(ar_document_id, doc_type, doc_no, doc_date, due_date, customer_id, branch_id, currency, fx_rate, total_amount, total_amount_orig, paid_amount, last_settled_at, status_raw)
