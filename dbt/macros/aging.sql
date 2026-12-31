{#
  Receivables and payables age the same way; only the partner column and the
  document name differ. Both facts are written once here.

  open_document(kind): one row per counted document with its open amount as
  of the last scan and its aging bucket as of today.

  aging_snapshot(kind): one row per document per month end at which it was
  open, with the open amount and bucket as of that date, so "overdue at the
  end of August" is a fact rather than a reconstruction.
#}

{% macro open_document(kind) %}
{%- set partner = 'customer_id' if kind == 'ar' else 'supplier_id' -%}

with counted as (
    -- Which states count is configuration; an unmapped state is excluded
    -- rather than assumed, as everywhere else.
    select d.*
    from {{ ref('stg_' ~ kind ~ '_document') }} d
    join {{ ref('cfg_document_status') }} s
      on s.document = '{{ kind }}_document' and s.status_raw = d.status_raw
    where s.is_counted
),

bucket as (
    select bucket, label, days_from, days_to from {{ ref('cfg_aging_bucket') }}
)

select
    d.{{ kind }}_document_id,
    d.doc_type,
    d.doc_no,
    d.doc_date,
    d.due_date,
    d.{{ partner }},
    d.branch_id,
    d.currency,
    d.fx_rate,
    d.total_amount,
    d.total_amount_orig,
    d.paid_amount,
    d.total_amount - d.paid_amount                       as open_amount,
    d.total_amount - d.paid_amount <> 0                  as is_open,
    d.last_settled_at,
    -- As of the build. The table is rebuilt every run, so this is as fresh
    -- as the rest of the fact and no fresher.
    current_date - d.due_date                            as days_past_due,
    -- Aged only while something is open on it; a settled document has no
    -- bucket, so a sum over buckets is a sum over open money.
    b.bucket                                             as aging_bucket,
    b.label                                              as aging_label,
    d.status_raw,
    d.fetched_at
from counted d
left join bucket b
       on d.total_amount - d.paid_amount <> 0
      and (b.days_from is null or current_date - d.due_date >= b.days_from)
      and (b.days_to   is null or current_date - d.due_date <= b.days_to)
{% endmacro %}


{% macro aging_snapshot(kind) %}
{%- set partner = 'customer_id' if kind == 'ar' else 'supplier_id' -%}

with document as (
    select {{ kind }}_document_id, doc_type, doc_date, due_date, {{ partner }}, branch_id,
           currency, total_amount
    from {{ ref('fact_' ~ kind ~ '_document') }}
),

settlement as (
    select {{ kind }}_document_id, settled_at, amount
    from {{ ref('fact_' ~ kind ~ '_settlement') }}
),

snapshot as (
    select date_day as snapshot_date
    from {{ ref('dim_date') }}
    where is_month_end
      and date_day < current_date
      and date_day >= (select min(doc_date) from document)
),

bucket as (
    select bucket, label, days_from, days_to from {{ ref('cfg_aging_bucket') }}
),

open_at as (
    select
        s.snapshot_date,
        d.{{ kind }}_document_id,
        d.doc_type,
        d.doc_date,
        d.due_date,
        d.{{ partner }},
        d.branch_id,
        d.currency,
        d.total_amount,
        d.total_amount - coalesce((
            select sum(x.amount) from settlement x
            where x.{{ kind }}_document_id = d.{{ kind }}_document_id
              and x.settled_at <= s.snapshot_date
        ), 0) as open_amount
    from document d
    join snapshot s on s.snapshot_date >= d.doc_date
)

select
    o.snapshot_date,
    o.{{ kind }}_document_id,
    o.doc_type,
    o.doc_date,
    o.due_date,
    o.{{ partner }},
    o.branch_id,
    o.currency,
    o.total_amount,
    o.open_amount,
    o.snapshot_date - o.due_date     as days_past_due,
    b.bucket                         as aging_bucket,
    b.label                          as aging_label
from open_at o
left join bucket b
       on (b.days_from is null or o.snapshot_date - o.due_date >= b.days_from)
      and (b.days_to   is null or o.snapshot_date - o.due_date <= b.days_to)
where o.open_amount <> 0
{% endmacro %}
