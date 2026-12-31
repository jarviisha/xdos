{#
  Uniqueness over several columns, without pulling in dbt_utils for one test:
  the dependency policy is deliberately narrow, and this is eleven lines.
#}
{% test unique_combination(model, combination) %}
    select {{ combination | join(', ') }}, count(*) as n
    from {{ model }}
    group by {{ combination | join(', ') }}
    having count(*) > 1
{% endtest %}
