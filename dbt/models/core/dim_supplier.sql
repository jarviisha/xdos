-- One row per supplier. Kept apart from the customer dimension: the two are
-- different catalogues in most sources and different roles in every report.
{{ config(
    enabled=provided('supplier'),
    materialized='table',
    indexes=[{'columns': ['supplier_id'], 'unique': true}]
) }}

select
    supplier_id,
    supplier_name,
    tax_code,
    supplier_group_code,
    is_active,
    payment_terms_days
from {{ ref('stg_supplier') }}
