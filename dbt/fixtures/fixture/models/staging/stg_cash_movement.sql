-- Fixture rows for the cash_movement entity.
{{ config(materialized='table') }}

select *, now() as fetched_at from (values
  ('CM1','2026-07-25'::date,'1121','C1','B1','in',1500000::numeric,1500000::numeric,'VND',1::numeric,'receipt','RC1','','131'),
  ('CM2','2026-07-30','1121','S1','B1','out',900000,900000,'VND',1,'payment','PM1','','331'),
  ('CM3','2026-08-15','1111',null,'B1','out',200000,200000,'VND',1,'payment','PM2','','6411'),
  ('CM4','2026-09-01','1121','C3','B1','in',300000,300000,'VND',1,'receipt','RC2','','131'),
  -- Money moved from the bank to the till: both sides are the company's own.
  ('CM5','2026-09-05','1121',null,'B1','out',100000,100000,'VND',1,'payment','TF1','','1111'),
  ('CM6','2026-09-05','1111',null,'B1','in',100000,100000,'VND',1,'payment','TF1','','1121')
) as t(cash_movement_id, movement_date, cash_account_code, partner_id, branch_id, direction, amount, amount_orig, currency, fx_rate, doc_type, doc_ref, memo, counterpart_account_code)
