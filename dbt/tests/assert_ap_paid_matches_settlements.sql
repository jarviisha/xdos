-- The document states what has been paid on it; the settlements say the
-- same thing one payment at a time. They came from different endpoints, so
-- agreement is evidence and disagreement names the document.
{{ config(enabled=provided('ap_document', 'ap_settlement')) }}

select d.ap_document_id, d.paid_amount, coalesce(sum(s.amount), 0) as settled
from {{ ref('fact_ap_document') }} d
left join {{ ref('stg_ap_settlement') }} s on s.ap_document_id = d.ap_document_id
group by 1, 2
having abs(d.paid_amount - coalesce(sum(s.amount), 0)) > 1
