-- One sales order line: what was ordered, what has shipped, what is still
-- owed to the customer. Bookings come from order_date, backlog from the
-- open quantity; neither is a sale until the invoice line records it.
{{ config(
    enabled=provided('sales_order_line'),
    materialized='table',
    indexes=[
      {'columns': ['order_date'], 'type': 'btree'},
      {'columns': ['customer_id']},
      {'columns': ['item_id']},
      {'columns': ['branch_id']}
    ]
) }}

with counted as (
    select l.*
    from {{ ref('stg_sales_order_line') }} l
    join {{ ref('cfg_document_status') }} s
      on s.document = 'sales_order' and s.status_raw = l.status_raw
    where s.is_counted
)

select
    order_line_id,
    order_id,
    line_no,
    order_date,
    promised_date,
    customer_id,
    branch_id,
    item_id,
    qty_ordered,
    qty_delivered,
    qty_ordered - qty_delivered                          as qty_open,
    qty_ordered - qty_delivered > 0                      as is_open,
    unit_price,
    line_amount,
    line_amount_orig,
    -- The order's value still to ship, at the line's own price. A line
    -- shipped beyond its order has nothing left to ship, not a negative
    -- amount: qty_open keeps the sign so the over-delivery can be seen, the
    -- money does not, so a backlog is never reduced by a different line's
    -- excess.
    case when qty_ordered = 0 then 0
         else line_amount * greatest(qty_ordered - qty_delivered, 0) / qty_ordered end as open_amount,
    currency,
    fx_rate,
    promised_date < current_date and qty_ordered - qty_delivered > 0 as is_late,
    status_raw,
    fetched_at
from counted
