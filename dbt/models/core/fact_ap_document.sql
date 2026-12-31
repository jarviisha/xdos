-- One payable document — invoice or credit memo — with what is still open on it.
-- Credit memos carry a negative total, so a supplier's open balance is a
-- plain sum. The aging here is as of the build; the history is in
-- fact_ap_aging_snapshot.
{{ config(
    enabled=provided('ap_document') or (derives('payables') and provided('gl_entry', 'ap_opening')),
    materialized='table',
    indexes=[
      {'columns': ['doc_date'], 'type': 'btree'},
      {'columns': ['due_date'], 'type': 'btree'},
      {'columns': ['supplier_id']},
      {'columns': ['branch_id']}
    ]
) }}

{% if provided('ap_document') %}
{{ open_document('ap') }}
{% else %}
{{ open_document_from_ledger('ap') }}
{% endif %}
