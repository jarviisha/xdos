-- One receivable document — invoice or credit memo — with what is still open on it.
-- Credit memos carry a negative total, so a customer's open balance is a
-- plain sum. The aging here is as of the build; the history is in
-- fact_ar_aging_snapshot.
{{ config(
    enabled=provided('ar_document') or (derives('receivables') and provided('gl_entry', 'ar_opening')),
    materialized='table',
    indexes=[
      {'columns': ['doc_date'], 'type': 'btree'},
      {'columns': ['due_date'], 'type': 'btree'},
      {'columns': ['customer_id']},
      {'columns': ['branch_id']}
    ]
) }}

{% if provided('ar_document') %}
{{ open_document('ar') }}
{% else %}
{{ open_document_from_ledger('ar') }}
{% endif %}
