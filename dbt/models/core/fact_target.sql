-- Plan figures by month, branch and metric, straight from the seed. Empty
-- when the business has supplied none, and the interface is expected to show
-- no attainment then rather than zero percent.
{{ config(materialized='table') }}

select
    date_trunc('month', period)::date   as period_start,
    branch_id,
    metric,
    value                               as target_value
from {{ ref('cfg_target') }}
