-- A fact table can be empty for a reason nobody notices: a seed that did not
-- load, a status nobody classified, a source that returned nothing. The
-- semantic layer serves from pre-aggregations, so an empty fact can take hours
-- to surface as a screen of zeros. This makes it a red build instead.
select 'fact_sales_line' as model, count(*) as rows_found
from {{ ref('fact_sales_line') }}
having count(*) = 0
