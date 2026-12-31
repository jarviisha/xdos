{#
  A fact can be empty for a reason nobody notices: a seed that did not load,
  a state nobody classified, a source that returned nothing. A screen of
  zeros can take hours to be questioned; a red build takes a minute.
#}
{% test not_empty(model) %}
    select 1 as empty_model
    from (select count(*) as n from {{ model }}) c
    where c.n = 0
{% endtest %}
