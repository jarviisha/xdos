-- One row per item in the source catalogue.
{{ config(
    enabled=provided('item'),
    materialized='table',
    indexes=[{'columns': ['item_id'], 'unique': true}]
) }}

select
    item_id,
    item_name,
    item_group_code,
    uom,
    is_active
from {{ ref('stg_item') }}
