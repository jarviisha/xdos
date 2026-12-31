-- Fixture rows for the sales_order_line entity.
{{ config(materialized='table') }}

select *, now() as fetched_at from (values
  ('OL1','SO1',1,'2026-07-01'::date,'2026-07-10'::date,'C1','B1','I1',10::numeric,10::numeric,100000::numeric,1000000::numeric,1000000::numeric,'VND',1::numeric,'closed'),
  ('OL2','SO2',1,'2026-08-01','2026-08-30','C2','B2','I1',200,100,125000,25000000,1000,'USD',25000,'open'),
  ('OL3','SO3',1,'2026-08-03','2026-08-20','C1','B1','I2',7,0,100000,700000,700000,'VND',1,'cancelled')
) as t(order_line_id, order_id, line_no, order_date, promised_date, customer_id, branch_id, item_id, qty_ordered, qty_delivered, unit_price, line_amount, line_amount_orig, currency, fx_rate, status_raw)
