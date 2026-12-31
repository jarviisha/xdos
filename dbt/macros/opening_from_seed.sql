{#
  The staging model for an opening balance a source hands over as a file:
  the seed named after the entity, in the source's own seeds folder. One
  line in the source's staging folder is then the whole model —
  `{{ opening_from_seed('ar') }}` — and the file needs nothing declared
  beside it: the columns and their types are pinned here, and the enforced
  contract on the model checks the result.

  An empty file is refused here, at the point it is read, rather than by a
  test the file's owner could leave out: an empty opening is every receipt
  after the history start applied to an invoice the system still holds, and
  nothing downstream can tell that from a clean book. A source whose opening
  is genuinely zero says so with an explicitly empty model, not with a file.
  The count runs when the model is built, after the seed has loaded; at
  parse time nothing is queried.
#}
{% macro opening_from_seed(kind) %}
{%- set partner = 'customer_id' if kind == 'ar' else 'supplier_id' -%}
{%- set seed = ref(kind ~ '_opening') -%}
{%- if execute -%}
  {%- set rows = run_query('select count(*) from ' ~ seed).columns[0].values()[0] -%}
  {%- if rows == 0 -%}
    {{ exceptions.raise_compiler_error(kind ~ '_opening is empty. An opening file states at least one balance; a source that brought nothing forward says so with an explicitly empty stg_' ~ kind ~ '_opening model instead of a file.') }}
  {%- endif -%}
{%- endif -%}
select
    {{ partner }}::text as {{ partner }},
    branch_id::text as branch_id,
    as_of_date::date as as_of_date,
    balance::numeric as balance,
    now() as fetched_at
from {{ seed }}
{% endmacro %}
