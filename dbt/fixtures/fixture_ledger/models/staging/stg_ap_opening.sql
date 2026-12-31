-- The payable opening, from the seed file in ../seeds/: S1 is owed 400,000.
{{ config(materialized='table') }}

{{ opening_from_seed('ap') }}
