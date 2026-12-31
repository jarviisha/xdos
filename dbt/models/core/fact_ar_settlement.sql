-- One settlement of one receivable document: what was paid on it, when, by what.
-- From the source's own allocation when it keeps one; derived from the
-- ledger, oldest document first, when it does not — in which case the
-- document itself is derived the same way, and the sum of what is open per
-- partner is held equal to the ledger by a test.
{{ config(
    enabled=provided('ar_document', 'ar_settlement') or (derives('receivables') and provided('gl_entry', 'ar_opening')),
    materialized='table',
    indexes=[
      {'columns': ['ar_document_id']},
      {'columns': ['settled_at'], 'type': 'btree'}
    ]
) }}

{% if provided('ar_document', 'ar_settlement') %}

select
    s.ar_settlement_id,
    s.ar_document_id,
    d.branch_id,
    d.customer_id,
    s.settled_at,
    s.amount,
    null::text                          as settled_by_type,
    null::text                          as settled_by_ref,
    s.fetched_at
from {{ ref('stg_ar_settlement') }} s
left join {{ ref('stg_ar_document') }} d using (ar_document_id)

{% else %}

{{ settlement_from_ledger('ar') }}

{% endif %}
