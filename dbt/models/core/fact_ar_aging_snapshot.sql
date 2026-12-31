-- One receivable document per month end at which it was open. Derived from the
-- documents and their settlements, so the balance at any past month end is
-- a fact rather than a reconstruction from today's state.
{{ config(
    enabled=provided('ar_document', 'ar_settlement') or (derives('receivables') and provided('gl_entry', 'ar_opening')),
    materialized='table',
    indexes=[
      {'columns': ['snapshot_date'], 'type': 'btree'},
      {'columns': ['customer_id']},
      {'columns': ['branch_id']}
    ]
) }}

{{ aging_snapshot('ar') }}
