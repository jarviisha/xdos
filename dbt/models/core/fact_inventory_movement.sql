-- One stock transaction: a receipt, an issue, a transfer leg, an adjustment.
-- Quantity and value are signed, in the warehouse's direction. The branch
-- comes from the warehouse, which is how stock gets the scope dimension.
-- From the source's stock book when it keeps one; from the ledger's stock
-- postings when it does not.
{{ config(
    enabled=provided('inventory_movement', 'warehouse') or (derives('stock') and provided('gl_entry', 'warehouse')),
    materialized='table',
    indexes=[
      {'columns': ['movement_date'], 'type': 'btree'},
      {'columns': ['warehouse_id']},
      {'columns': ['item_id']},
      {'columns': ['branch_id']}
    ]
) }}

{% if provided('inventory_movement') %}
select
    m.inventory_movement_id,
    m.movement_date,
    m.warehouse_id,
    w.branch_id,
    m.item_id,
    m.movement_type,
    m.qty,
    m.value,
    m.doc_type,
    m.doc_ref,
    m.fetched_at
from {{ ref('stg_inventory_movement') }} m
join {{ ref('dim_warehouse') }} w on w.warehouse_id = m.warehouse_id
{% else %}
{{ stock_from_ledger() }}
{% endif %}
