{#
  dbt's default prefixes a custom schema with the target schema, which would
  turn stg into stg_stg. The layer names in this project are exact — raw, stg,
  core — because they appear in grants, in row filtering policies and in the
  semantic layer's table references, none of which would follow a rename.
#}
{% macro generate_schema_name(custom_schema_name, node) -%}
    {%- if custom_schema_name is none -%}
        {{ target.schema }}
    {%- else -%}
        {{ custom_schema_name | trim }}
    {%- endif -%}
{%- endmacro %}
