{#
  Receivables and payables for a source that keeps no receivable book: no
  document endpoint, no allocation of receipts to invoices, only a ledger and
  an opening balance on the day its history begins. Both are derived from the
  ledger here, in core, because which account is a receivable is the account
  map's decision and because the allocation is a rule, not a fact.

  ledger_items(kind): one row per ledger document that increased the balance
  — every journal with a posting that raised a receivable account (lowered
  it, for payables), per partner and branch — plus the opening balance as the
  oldest item of all. These are the documents. Raised and lowered are read by
  sign: a reversal arrives as a negative amount on the side it reverses.

  ledger_allocation(kind): the settlements, derived. Every posting that
  reduced the balance is applied to the partner's items oldest first — the
  opening, then the documents in date order — by laying items and reductions
  end to end and taking the overlap. What reduces the balance beyond every
  item is an unapplied credit, kept as a settlement on a document of its own
  with a zero total, so that the sum of open amounts per partner still equals
  the ledger to the đồng. That equality is tested, and it is the whole claim:
  the split of a partner's balance across documents is a rule the business
  has to accept, but the balance itself is the ledger's.

  Without the opening, every reduction after the history start would be
  applied to documents the system still holds, and the aging would read
  better than the truth. That is why a source has to provide the opening to
  get this path at all.
#}

{% macro ledger_items(kind) %}
{%- set partner = 'customer_id' if kind == 'ar' else 'supplier_id' -%}
{%- set role = 'receivable' if kind == 'ar' else 'payable' -%}
{%- set signed = 'debit_amount - credit_amount' if kind == 'ar' else 'credit_amount - debit_amount' -%}

ledger as (
    select gl_line_id, journal_id, posting_date,
           -- A posting with no partner is still money the ledger says is
           -- owed. It is carried under an empty partner rather than dropped,
           -- so it stays in every total and shows up as what it is.
           coalesce(partner_id, '')     as partner_id,
           branch_id, doc_type, doc_ref, currency, fx_rate,
           -- Read by sign, not by side: a reversal is posted as a negative
           -- amount on the side it reverses, and a negative credit raises
           -- the balance exactly as a debit does. Reading the debit column
           -- as the increases would drop every reversal from both lists and
           -- the documents would stop summing to the ledger.
           greatest({{ signed }}, 0)    as up,
           greatest(-({{ signed }}), 0) as down
    from {{ ref('fact_gl_entry') }}
    where account_role = '{{ role }}'
      and not is_closing
),

opening as (
    select {{ partner }} as partner_id, branch_id, as_of_date, balance
    from {{ ref('stg_' ~ kind ~ '_opening') }}
),

item as (
    select
        '{{ kind }}:' || journal_id || ':' || branch_id || ':' || partner_id  as document_id,
        doc_type,
        max(doc_ref)                                                         as doc_no,
        posting_date                                                         as doc_date,
        partner_id,
        branch_id,
        max(currency)                                                        as currency,
        max(fx_rate)                                                         as fx_rate,
        sum(up)                                                              as total_amount
    from ledger
    where up > 0
    group by journal_id, doc_type, posting_date, partner_id, branch_id

    union all

    select
        '{{ kind }}:opening:' || branch_id || ':' || partner_id,
        'opening', null, as_of_date, partner_id, branch_id, null, null, balance
    from opening
    where balance > 0
),

reduction as (
    select gl_line_id as reduction_id, posting_date as settled_at, partner_id, branch_id,
           down as amount, doc_type as settled_by_type, doc_ref as settled_by_ref
    from ledger
    where down > 0

    union all

    -- A partner in credit on the opening day: a reduction older than any
    -- document, applied to whatever comes first.
    select 'opening', as_of_date, partner_id, branch_id, -balance, 'opening', null
    from opening
    where balance < 0
)
{% endmacro %}


{% macro ledger_allocation(kind) %}
item_run as (
    select *,
           sum(total_amount) over (
               partition by branch_id, partner_id
               order by doc_date, document_id
               rows unbounded preceding
           ) as run_end
    from item
),

reduction_run as (
    select *,
           sum(amount) over (
               partition by branch_id, partner_id
               order by settled_at, reduction_id
               rows unbounded preceding
           ) as run_end
    from reduction
),

owed as (
    select branch_id, partner_id, sum(total_amount) as total
    from item
    group by 1, 2
),

allocation as (
    -- Items and reductions laid end to end on one line per partner; a
    -- reduction settles the part of each item it overlaps.
    select
        i.document_id,
        r.reduction_id,
        r.branch_id,
        r.partner_id,
        r.settled_at,
        r.settled_by_type,
        r.settled_by_ref,
        least(i.run_end, r.run_end)
          - greatest(i.run_end - i.total_amount, r.run_end - r.amount)  as amount
    from item_run i
    join reduction_run r
      on r.branch_id = i.branch_id
     and r.partner_id = i.partner_id
     and r.run_end > i.run_end - i.total_amount
     and r.run_end - r.amount < i.run_end

    union all

    -- What reduces the balance beyond every item the partner has.
    select
        '{{ kind }}:unapplied:' || r.branch_id || ':' || r.partner_id,
        r.reduction_id,
        r.branch_id,
        r.partner_id,
        r.settled_at,
        r.settled_by_type,
        r.settled_by_ref,
        r.run_end - greatest(r.run_end - r.amount, coalesce(o.total, 0))
    from reduction_run r
    left join owed o on o.branch_id = r.branch_id and o.partner_id = r.partner_id
    where r.run_end > coalesce(o.total, 0)
)
{% endmacro %}


{% macro open_document_from_ledger(kind) %}
{%- set partner = 'customer_id' if kind == 'ar' else 'supplier_id' -%}
{%- set dim = 'dim_customer' if kind == 'ar' else 'dim_supplier' -%}

with {{ ledger_items(kind) }},

settled as (
    select {{ kind }}_document_id as document_id,
           sum(amount)            as paid_amount,
           max(settled_at)        as last_settled_at
    from {{ ref('fact_' ~ kind ~ '_settlement') }}
    group by 1
),

-- The credit-balance document: zero owed, and every reduction that found
-- nothing to settle applied to it, so its open amount is negative by
-- exactly the partner's credit.
unapplied as (
    select {{ kind }}_document_id          as document_id,
           branch_id,
           coalesce({{ partner }}, '')    as partner_id,
           min(settled_at)                as doc_date
    from {{ ref('fact_' ~ kind ~ '_settlement') }}
    where {{ kind }}_document_id like '{{ kind }}:unapplied:%'
    group by 1, 2, 3
),

document as (
    select document_id, doc_type, doc_no, doc_date, partner_id, branch_id, currency, fx_rate, total_amount
    from item
    union all
    select document_id, 'unapplied_credit', null, doc_date, partner_id, branch_id, null, null, 0
    from unapplied
),

bucket as (
    select bucket, label, days_from, days_to from {{ ref('cfg_aging_bucket') }}
),

aged as (
    select
        d.document_id                                       as {{ kind }}_document_id,
        d.doc_type,
        d.doc_no,
        d.doc_date,
        -- The ledger knows no due date: the partner's terms from the day of
        -- the document. The opening is due on the opening day, since its
        -- age before that is unknown; a credit balance has no due date.
        case d.doc_type
            when 'unapplied_credit' then null
            when 'opening'          then d.doc_date
            else d.doc_date + coalesce(p.payment_terms_days, 0)
        end                                                 as due_date,
        nullif(d.partner_id, '')                            as {{ partner }},
        d.branch_id,
        d.currency,
        d.fx_rate,
        d.total_amount,
        null::numeric                                       as total_amount_orig,
        coalesce(s.paid_amount, 0)                          as paid_amount,
        d.total_amount - coalesce(s.paid_amount, 0)         as open_amount,
        s.last_settled_at
    from document d
    left join settled s on s.document_id = d.document_id
    left join {{ ref(dim) }} p on p.{{ partner }} = d.partner_id
)

select
    a.{{ kind }}_document_id,
    a.doc_type,
    a.doc_no,
    a.doc_date,
    a.due_date,
    a.{{ partner }},
    a.branch_id,
    a.currency,
    a.fx_rate,
    a.total_amount,
    a.total_amount_orig,
    a.paid_amount,
    a.open_amount,
    a.open_amount <> 0                                   as is_open,
    a.last_settled_at,
    current_date - a.due_date                            as days_past_due,
    b.bucket                                             as aging_bucket,
    b.label                                              as aging_label,
    'posted'                                             as status_raw,
    now()                                                as fetched_at
from aged a
left join bucket b
       on a.open_amount <> 0
      and (b.days_from is null or current_date - a.due_date >= b.days_from)
      and (b.days_to   is null or current_date - a.due_date <= b.days_to)
{% endmacro %}


{% macro settlement_from_ledger(kind) %}
{%- set partner = 'customer_id' if kind == 'ar' else 'supplier_id' -%}
with {{ ledger_items(kind) }},
{{ ledger_allocation(kind) }}

select
    document_id || '|' || reduction_id   as {{ kind }}_settlement_id,
    document_id                          as {{ kind }}_document_id,
    branch_id,
    nullif(partner_id, '')               as {{ partner }},
    settled_at,
    amount,
    settled_by_type,
    settled_by_ref,
    now()                                as fetched_at
from allocation
where amount > 0
{% endmacro %}
