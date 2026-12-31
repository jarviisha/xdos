{#
  The role of a ledger account, by the longest prefix in cfg_account_map that
  matches it. Used as a lateral join: `cross join lateral ({{ account_role('x.account_code') }}) r`
  yields r.role, null when no prefix matches.
#}
{% macro account_role(code_expr) %}
    select acct_map.role
    from {{ ref('cfg_account_map') }} acct_map
    where {{ code_expr }} like trim(acct_map.account_prefix) || '%'
    order by length(trim(acct_map.account_prefix)) desc
    limit 1
{% endmacro %}
