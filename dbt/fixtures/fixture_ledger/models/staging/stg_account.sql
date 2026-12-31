-- Fixture rows for the account entity: the accounts the ledger below posts to.
{{ config(materialized='table') }}

select *, now() as fetched_at from (values
  ('131','Phải thu khách hàng',null,true),
  ('331','Phải trả người bán',null,true),
  ('1121','Tiền gửi ngân hàng VND','112',true),
  ('1561','Hàng hóa','156',true),
  ('1331','Thuế GTGT được khấu trừ','133',true),
  ('5111','Doanh thu bán hàng hóa','511',true),
  ('6321','Giá vốn hàng hóa','632',true),
  ('7111','Thu nhập khác','711',true)
) as t(account_code, account_name, parent_code, is_active)
