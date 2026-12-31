-- One row per warehouse. Carries the branch, which is how a stock figure
-- gets the scope dimension every fact must have.
{{ config(
    enabled=provided('warehouse'),
    materialized='table',
    indexes=[{'columns': ['warehouse_id'], 'unique': true}]
) }}

select
    warehouse_id,
    warehouse_name,
    branch_id
from {{ ref('stg_warehouse') }}
