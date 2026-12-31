-- The chart of accounts as the source spells it, each account classified by
-- cfg_account_map. An account no prefix covers keeps a null role: it is still
-- listed, so a ledger line on it is visible rather than silently outside
-- every total.
{{ config(
    enabled=provided('account'),
    materialized='table',
    indexes=[{'columns': ['account_code'], 'unique': true}]
) }}

select
    a.account_code,
    a.account_name,
    a.parent_code,
    a.is_active,
    r.role as account_role
from {{ ref('stg_account') }} a
left join lateral ({{ account_role('a.account_code') }}) r on true
