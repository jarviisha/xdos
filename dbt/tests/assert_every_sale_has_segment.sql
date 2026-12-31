-- A customer whose group matches no segment prefix is not dropped from the
-- fact — losing revenue is worse than mislabelling it — so the only place
-- the gap can show is here. A new group code the seed has not heard of
-- fails the build, which is one row in cfg_customer_segment to fix.
select c.customer_group_code, count(*) as lines, sum(f.net_amount) as revenue
from {{ ref('fact_sales_line') }} f
join {{ ref('dim_customer') }} c on c.customer_id = f.customer_id
where c.segment is null
group by 1
