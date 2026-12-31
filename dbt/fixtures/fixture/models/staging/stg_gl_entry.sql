-- Fixture rows for the gl_entry entity. Sales journals carry the invoice
-- lines' own document type, because the reconciliation matches on it.
{{ config(materialized='table') }}

select *, now() as fetched_at from (values
  ('G1','J1',1,'2026-07-10'::date,'131',1500000::numeric,0::numeric,'C1','B1','HD','INV1','VND',1::numeric,'',null,null,null::numeric),
  ('G2','J1',2,'2026-07-10','5111',0,1500000,'C1','B1','HD','INV1','VND',1,'',null,null,null),
  ('G3','J1c',1,'2026-07-10','6321',900000,0,null,'B1','HD','INV1','VND',1,'',null,null,null),
  ('G4','J1c',2,'2026-07-10','1561',0,900000,null,'B1','HD','INV1','VND',1,'',null,null,null),
  -- INV2 is in state K: shipped, revenue not yet booked. The ledger holds
  -- nothing for it, and the reconciliation must not expect it to.
  ('G7','J3',1,'2026-08-20','131',800000,0,'C3','B1','HD','INV3','VND',1,'',null,null,null),
  ('G8','J3',2,'2026-08-20','5111',0,800000,'C3','B1','HD','INV3','VND',1,'',null,null,null),
  ('G9','J3c',1,'2026-08-20','6321',500000,0,null,'B1','HD','INV3','VND',1,'',null,null,null),
  ('G10','J3c',2,'2026-08-20','1561',0,500000,null,'B1','HD','INV3','VND',1,'',null,null,null),
  ('G11','J4',1,'2026-07-25','1121',1500000,0,'C1','B1','receipt','RC1','VND',1,'',null,null,null),
  ('G12','J4',2,'2026-07-25','131',0,1500000,'C1','B1','receipt','RC1','VND',1,'',null,null,null),
  ('G13','J5',1,'2026-08-15','6411',200000,0,null,'B1','payment','PM2','VND',1,'',null,null,null),
  ('G14','J5',2,'2026-08-15','1111',0,200000,null,'B1','payment','PM2','VND',1,'',null,null,null),
  ('G15','J6',1,'2026-08-01','9999',100000,0,'C1','B1','credit_memo','CM1','VND',1,'unmapped account',null,null,null),
  ('G16','J6',2,'2026-08-01','131',0,100000,'C1','B1','credit_memo','CM1','VND',1,'',null,null,null)
) as t(gl_line_id, journal_id, line_no, posting_date, account_code, debit_amount, credit_amount, partner_id, branch_id, doc_type, doc_ref, currency, fx_rate, memo, item_id, warehouse_id, qty)
