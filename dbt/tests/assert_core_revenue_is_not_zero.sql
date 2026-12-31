-- Rows but no money is the other way this layer fails quietly. An account map
-- that matches nothing leaves every line at zero revenue, and every test that
-- only counts rows still passes.
select coalesce(sum(net_amount), 0) as total
from {{ ref('fact_sales_line') }}
having coalesce(sum(net_amount), 0) = 0
