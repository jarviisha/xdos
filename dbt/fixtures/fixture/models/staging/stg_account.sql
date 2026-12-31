-- Fixture rows for the account entity.
{{ config(materialized='table') }}

select *, now() as fetched_at from (values
  ('1111','Tiền mặt VND','111',true),
  ('1121','Tiền gửi VND','112',true),
  ('131','Phải thu khách hàng',null,true),
  ('331','Phải trả người bán',null,true),
  ('1561','Hàng hoá',null,true),
  ('5111','Doanh thu bán hàng','511',true),
  ('6321','Giá vốn hàng bán','632',true),
  ('6411','Chi phí bán hàng','641',true),
  ('9999','Tài khoản lạ',null,true)
) as t(account_code, account_name, parent_code, is_active)
