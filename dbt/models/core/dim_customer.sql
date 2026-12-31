-- The partner dimension. One row per customer, codes as codes, and beside
-- each code the label the business gave it — a label is seed data, never a
-- guess made here.
{{ config(materialized='table', indexes=[{'columns': ['customer_id'], 'unique': true}]) }}

with customer as (
    select * from {{ ref('stg_customer') }}
),

-- Longest matching prefix wins, so `10.9` is export while every other
-- `20.*` group falls through to the domestic row. A group that matches
-- nothing keeps a null segment; the fact-level test turns that into a red
-- build rather than a customer quietly counted outside every segment.
segment as (
    select distinct on (c.customer_id)
           c.customer_id, s.segment, s.label as segment_label
    from customer c
    join {{ ref('cfg_customer_segment') }} s
      on c.customer_group_code like s.group_prefix || '%'
    order by c.customer_id, length(s.group_prefix) desc
),

label as (
    select field, code, label from {{ ref('cfg_code_label') }}
)

select
    c.customer_id,
    c.customer_name,
    c.tax_code,
    c.customer_group_code,
    s.segment,
    s.segment_label,
    c.customer_type_code,
    lt.label                     as customer_type_label,
    c.channel_code,
    lc.label                     as channel_label,
    c.region_code,
    lr.label                     as region_label,
    c.suspended_code,
    ls.label                     as suspended_label,
    c.payment_terms_days
from customer c
left join segment s  on s.customer_id = c.customer_id
left join label lt   on lt.field = 'customer_type_code' and lt.code = c.customer_type_code
left join label lc   on lc.field = 'channel_code'       and lc.code = c.channel_code
left join label lr   on lr.field = 'region_code'        and lr.code = c.region_code
left join label ls   on ls.field = 'suspended_code'     and ls.code = c.suspended_code
