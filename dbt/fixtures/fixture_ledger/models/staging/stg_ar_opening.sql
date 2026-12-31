-- The receivable opening, from the seed file in ../seeds/: C1
-- owes a million from before the ledger begins, C2 is in credit by 200,000,
-- C3 carries nothing and has no row. Read the way a deployment's file is.
{{ config(materialized='table') }}

{{ opening_from_seed('ar') }}
