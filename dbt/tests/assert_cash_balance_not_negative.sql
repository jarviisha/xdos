-- A cash or bank account holds money or nothing; it cannot hold less than
-- nothing. A balance below zero at any snapshot means the opening stated for
-- that account is short by at least that much, or a movement into it was
-- never collected — and either way every later balance on the account is
-- wrong by the same amount, with no other sign of it. An
-- opening stated as zero because nobody knew it is the usual cause.
{{ config(enabled=provided('cash_movement', 'cash_opening')) }}

select cash_account_code, branch_id,
       min(balance)                                       as lowest_balance,
       min(snapshot_date) filter (where balance < 0)      as first_negative_on
from {{ ref('fact_cash_balance') }}
group by 1, 2
having min(balance) < 0
