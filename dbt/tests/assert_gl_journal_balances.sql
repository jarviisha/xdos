-- Every journal's debits equal its credits. A journal that does not balance
-- was collected in part, and every total taken from it is off by the missing
-- lines with nothing else to say so.
{{ config(enabled=provided('gl_entry')) }}

select journal_id, sum(debit_amount) as debit, sum(credit_amount) as credit
from {{ ref('fact_gl_entry') }}
group by 1
having abs(sum(debit_amount) - sum(credit_amount)) > 1
