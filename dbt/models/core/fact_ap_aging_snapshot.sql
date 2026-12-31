-- One payable document per month end at which it was open. Derived from the
-- documents and their settlements, so the balance at any past month end is
-- a fact rather than a reconstruction from today's state.
{{ config(
    enabled=provided('ap_document', 'ap_settlement') or (derives('payables') and provided('gl_entry', 'ap_opening')),
    materialized='table',
    indexes=[
      {'columns': ['snapshot_date'], 'type': 'btree'},
      {'columns': ['supplier_id']},
      {'columns': ['branch_id']}
    ]
) }}

{{ aging_snapshot('ap') }}
