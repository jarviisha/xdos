-- Fixture rows for the invoice_line entity: one posted line per customer,
-- agreeing with the sales journals in stg_gl_entry to the đồng.
{{ config(materialized='table') }}

select *, now() as fetched_at from (values
  ('L1','INV1','1','HD','','2026-01-15'::date,'C1','B1','I1','W1','Mặt hàng A','Khách 1','', 'C','VND',1::numeric,1::numeric,5::numeric,'m2',5::numeric,'m2',1::numeric, '6321','1561',300000::numeric,null::numeric, '131','5111',500000::numeric,null::numeric, null,null,null::numeric, null,null,null::numeric, 500000::numeric,null::numeric,100000::numeric,null::numeric,0::numeric,null,null,null),
  ('L2','INV2','1','HD','','2026-01-20'::date,'C2','B1','I1','W1','Mặt hàng A','Export Co','', 'C','VND',1,1,1,'m2',1,'m2',1, '6321','1561',90000,null, '131','5111',150000,null, null,null,null, null,null,null, 150000,null,150000,null,0,null,null,null),
  ('L3','INV3','1','HD','','2026-02-01'::date,'C3','B1','I2','W1','Mặt hàng B','Sister Co','', 'C','VND',1,1,3,'m2',3,'m2',1, '6321','1561',180000,null, '131','5111',300000,null, null,null,null, null,null,null, 300000,null,100000,null,0,null,null,null)
) as t(invoice_line_id, invoice_no, line_no, doc_type, invoice_series, doc_date, customer_id, branch_id, item_id, warehouse_id, item_name, customer_name, description, status_raw, currency, fx_rate, fx_rate_accounting, qty, uom, qty_base, uom_base, uom_factor, posting1_debit, posting1_credit, posting1_amount, posting1_amount_fx, posting2_debit, posting2_credit, posting2_amount, posting2_amount_fx, posting3_debit, posting3_credit, posting3_amount, posting4_debit, posting4_credit, posting4_amount, priced_amount, priced_amount_fx, unit_price, unit_price_fx, vat_amount, return_doc_no, return_line_no, order_line_id)
