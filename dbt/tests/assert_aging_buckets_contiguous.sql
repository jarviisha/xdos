-- Every day past due must land in exactly one bucket. A gap leaves an open
-- document in no bucket, an overlap in two, and both add up wrong quietly.
with b as (
    select bucket,
           coalesce(days_from, -1000000) as lo,
           coalesce(days_to,    1000000) as hi
    from {{ ref('cfg_aging_bucket') }}
),
ordered as (
    select bucket, lo, hi, lead(lo) over (order by lo) as next_lo
    from b
)
select bucket, lo, hi, next_lo
from ordered
where next_lo is not null and next_lo <> hi + 1
