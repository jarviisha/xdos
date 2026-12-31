-- A line that names the document it returns must name one that exists. A
-- reference that resolves to nothing is a return counted against no sale —
-- a mapping mistake, not a fact about the business — and the shape
-- held here is a credit memo line, negative, naming the invoice document and
-- line it reverses by the numbers the source gives them. A source with no
-- returns passes with nothing to check.
select r.invoice_line_id, r.return_doc_no, r.return_line_no
from {{ ref('stg_invoice_line') }} r
left join {{ ref('stg_invoice_line') }} o
       on o.doc_type <> r.doc_type
      and o.invoice_no = r.return_doc_no
      and o.line_no = r.return_line_no
where r.return_doc_no is not null
  and o.invoice_line_id is null
