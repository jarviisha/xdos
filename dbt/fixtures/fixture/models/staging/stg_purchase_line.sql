-- Fixture rows for the purchase_line entity.
{{ config(materialized='table') }}

select *, now() as fetched_at from (values
  ('PL1','PINV1',1,'2026-07-01'::date,'S1','B1','W1','I1',15::numeric,'m2',900000::numeric,900000::numeric,72000::numeric,'VND',1::numeric,'closed'),
  ('PL2','PINV2',1,'2026-08-10','S2','B2','W2','I2',10,'m2',500000,500000,40000,'VND',1,'open')
) as t(purchase_line_id, invoice_id, line_no, doc_date, supplier_id, branch_id, warehouse_id, item_id, qty, uom, net_amount, net_amount_orig, vat_amount, currency, fx_rate, status_raw)
