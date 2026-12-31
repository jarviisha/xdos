-- One settlement of one payable document: what was paid on it, when, by what.
-- From the source's own allocation when it keeps one; derived from the
-- ledger, oldest document first, when it does not — in which case the
-- document itself is derived the same way, and the sum of what is open per
-- partner is held equal to the ledger by a test.
{{ config(
    enabled=provided('ap_document', 'ap_settlement') or (derives('payables') and provided('gl_entry', 'ap_opening')),
    materialized='table',
    indexes=[
      {'columns': ['ap_document_id']},
      {'columns': ['settled_at'], 'type': 'btree'}
    ]
) }}

{% if provided('ap_document', 'ap_settlement') %}

select
    s.ap_settlement_id,
    s.ap_document_id,
    d.branch_id,
    d.supplier_id,
    s.settled_at,
    s.amount,
    null::text                          as settled_by_type,
    null::text                          as settled_by_ref,
    s.fetched_at
from {{ ref('stg_ap_settlement') }} s
left join {{ ref('stg_ap_document') }} d using (ap_document_id)

{% else %}

{{ settlement_from_ledger('ap') }}

{% endif %}
