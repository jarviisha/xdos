-- One row per unit the deployment holds data for: the value every fact
-- carries as branch_id, with the name the business gave it. The list comes
-- from the books themselves — the ledger and the invoices, which every
-- source must provide, and the cash movements where the source has them —
-- so a unit is listed exactly when it has data, and never because a seed
-- says it exists. A unit that only ever posts to the ledger is still a
-- unit, which is why the invoices alone would not do. The name is seed
-- data; a unit with no row in the seed shows as its code, not as nothing.
{{ config(materialized='table', indexes=[{'columns': ['branch_id'], 'unique': true}]) }}

with unit as (
    select branch_id from {{ ref('stg_gl_entry') }}
    union
    select branch_id from {{ ref('stg_invoice_line') }}
    {% if provided('cash_movement') %}
    union
    select branch_id from {{ ref('stg_cash_movement') }}
    {% endif %}
),

label as (
    select code, label
    from {{ ref('cfg_code_label') }}
    where field = 'branch_id'
)

select
    u.branch_id,
    coalesce(l.label, u.branch_id) as branch_name
from unit u
left join label l on l.code = u.branch_id
where u.branch_id is not null
