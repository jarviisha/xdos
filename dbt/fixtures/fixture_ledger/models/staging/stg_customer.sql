-- Fixture rows for the customer entity. C1 pays on 30 days, C2 on delivery,
-- C3 has no terms recorded and is treated as due on the document date.
{{ config(materialized='table') }}

select *, now() as fetched_at from (values
  ('C1','Khách 1','Hà Nội','0100000001','10.10','2','B','MB','1',null::timestamptz,30),
  ('C2','Export Co','Texas',null,'10.90','2','B',null,'1',null,0),
  ('C3','Sister Co','Đà Nẵng','0100000003','INTRA','2','B','MB','1',null,null::int)
) as t(customer_id, customer_name, address, tax_code, customer_group_code, customer_type_code, channel_code, region_code, suspended_code, source_modified_at, payment_terms_days)
