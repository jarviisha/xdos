-- One purchase invoice line, the mirror of the sales line: what was bought,
-- from whom, into which warehouse, for how much. From the source's purchase
-- book when it keeps one; from the journals that credit a payable when it
-- does not, goods and services alike.
{{ config(
    enabled=provided('purchase_line') or (derives('purchases') and provided('gl_entry', 'supplier')),
    materialized='table',
    indexes=[
      {'columns': ['doc_date'], 'type': 'btree'},
      {'columns': ['supplier_id']},
      {'columns': ['item_id']},
      {'columns': ['branch_id']}
    ]
) }}

{% if provided('purchase_line') %}
with counted as (
    select l.*
    from {{ ref('stg_purchase_line') }} l
    join {{ ref('cfg_document_status') }} s
      on s.document = 'purchase_invoice' and s.status_raw = l.status_raw
    where s.is_counted
)

select
    purchase_line_id,
    invoice_id,
    line_no,
    doc_date,
    supplier_id,
    branch_id,
    warehouse_id,
    item_id,
    qty,
    uom,
    net_amount,
    net_amount_orig,
    vat_amount,
    currency,
    fx_rate,
    status_raw,
    fetched_at
from counted
{% else %}
{{ purchases_from_ledger() }}
{% endif %}
