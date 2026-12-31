{#
  Whether the deployment's source provides every named staging entity. A core
  model that needs an entity the source does not provide is not built at all —
  no table, no cube, no tile — rather than built empty, because an empty fact
  passes every test that counts nothing and shows a screen of zeros.

  What a source provides is declared once, in dbt_project.yml under
  vars.provides, keyed by the source name the collector writes on every row.
#}
{% macro provided() %}
    {%- set have = var('provides', {}).get(var('source'), []) -%}
    {%- for entity in varargs -%}
        {%- if entity not in have -%}
            {{ return(false) }}
        {%- endif -%}
    {%- endfor -%}
    {{ return(true) }}
{% endmacro %}


{#
  Whether the deployment has said its ledger may stand in for a family of
  facts it has no book for. Declared beside provides, in dbt_project.yml
  under vars.derives, for the same reason provides is: a rule the ledger
  cannot support produces a table full of plausible wrong numbers.
#}
{% macro derives(family) %}
    {%- set have = var('derives', {}).get(var('source'), []) -%}
    {{ return(family in have) }}
{% endmacro %}
