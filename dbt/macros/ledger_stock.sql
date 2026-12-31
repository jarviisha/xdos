{#
  Stock movements and purchases for a source that keeps no stock book: the
  system posts every movement through the ledger, with the item, the
  warehouse and the quantity on the posting, and those are read back here.
  In core, like the receivables, because which account is stock and which is
  a payable is the account map's decision.

  stock_from_ledger: every ledger line on an inventory-role account that
  names an item is a movement, signed by side — a debit raises the
  warehouse's stock, a credit lowers it. A posting between two stock
  accounts in one warehouse (material into a blend) becomes a receipt and an
  issue of the same quantity on the same key, which nets to nothing: the
  warehouse still holds it. Lines on stock accounts with no item — a
  valuation adjustment, a rounding — are left out, because a movement of
  nothing in particular cannot be placed on an item.

  purchases_from_ledger: every debit line in a journal that credits a
  payable, except the lines the map calls tax, money or a partner balance.
  Goods into stock and services into expense alike: the payable is what was
  bought on credit, whatever it was. The journal's VAT (its tax_receivable
  debits) is spread over its lines in proportion, so the lines sum to the
  document. The supplier is the partner on the payable side.
#}

{% macro stock_from_ledger() %}
with line as (
    select *
    from {{ ref('fact_gl_entry') }}
    where account_role = 'inventory'
      and not is_closing
      and item_id is not null
      and warehouse_id is not null
)

select
    l.gl_line_id                                             as inventory_movement_id,
    l.posting_date                                           as movement_date,
    l.warehouse_id,
    w.branch_id,
    l.item_id,
    case when l.debit_amount - l.credit_amount >= 0 then 'receipt' else 'issue' end
                                                             as movement_type,
    -- A reversal arrives as a negative amount on the side it reverses, so
    -- the sign of the posting, not its side, is the direction.
    case when l.debit_amount - l.credit_amount >= 0 then 1 else -1 end * coalesce(l.qty, 0)
                                                             as qty,
    l.debit_amount - l.credit_amount                         as value,
    l.doc_type,
    l.doc_ref,
    l.fetched_at
from line l
join {{ ref('dim_warehouse') }} w on w.warehouse_id = l.warehouse_id
{% endmacro %}


{% macro purchases_from_ledger() %}
with payable as (
    -- The journals that bought something on credit, with the supplier the
    -- payable side names.
    select journal_id,
           max(partner_id)         as supplier_id,
           sum(credit_amount - debit_amount) as payable_amount
    from {{ ref('fact_gl_entry') }}
    where account_role = 'payable'
      and not is_closing
    group by journal_id
    having sum(credit_amount - debit_amount) > 0
),

side as (
    select l.*, p.supplier_id as payable_partner_id
    from {{ ref('fact_gl_entry') }} l
    join payable p using (journal_id)
    where l.debit_amount - l.credit_amount > 0
      and not l.is_closing
      and coalesce(l.account_role, '') not in ('payable', 'receivable', 'cash', 'bank', 'tax_receivable', 'tax_payable', 'closing')
),

vat as (
    select journal_id, sum(debit_amount - credit_amount) as vat_amount
    from {{ ref('fact_gl_entry') }}
    where account_role = 'tax_receivable'
      and not is_closing
    group by journal_id
),

journal_total as (
    select journal_id, sum(debit_amount - credit_amount) as net_amount
    from side
    group by journal_id
)

select
    s.gl_line_id                                             as purchase_line_id,
    s.journal_id                                             as invoice_id,
    s.line_no,
    s.posting_date                                           as doc_date,
    coalesce(s.payable_partner_id, s.partner_id)             as supplier_id,
    s.branch_id,
    s.warehouse_id,
    s.item_id,
    s.qty,
    null::text                                               as uom,
    s.debit_amount - s.credit_amount                         as net_amount,
    null::numeric                                            as net_amount_orig,
    -- The document's VAT, spread over its lines by amount.
    case when t.net_amount = 0 then 0
         else coalesce(v.vat_amount, 0) * (s.debit_amount - s.credit_amount) / t.net_amount
    end                                                      as vat_amount,
    s.currency,
    s.fx_rate,
    'posted'                                                 as status_raw,
    s.fetched_at
from side s
join journal_total t using (journal_id)
left join vat v using (journal_id)
{% endmacro %}
