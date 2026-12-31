-- Fixture rows for the gl_entry entity. Every journal balances. The
-- receivable side tells the story the derivation has to get right:
--
--   C1  opens owing 1,000,000; INV1 adds 500,000 on Jan 15; a receipt of
--       1,200,000 on Feb 10 settles the opening and 200,000 of INV1; a debit
--       note of 100,000 on Mar 5 is a document the invoice book never had.
--       Open: INV1 300,000 + note 100,000 = 400,000 = the ledger.
--   C2  opens in credit by 200,000; INV2 for 150,000 on Jan 20 is settled by
--       that credit on day one; 50,000 stays unapplied. Open: -50,000.
--   C3  INV3 for 300,000 on Feb 1, receipt of 100,000 on Feb 20, of which
--       40,000 is reversed on Feb 25 as a negative credit — the way this
--       kind of system writes a reversal. Open: 240,000.
--
-- Payables: S1 opens owed 400,000, NM1 adds 600,000 plus 60,000 VAT, a
-- payment of 700,000 settles the opening and 300,000 of the invoice; S2's
-- NM2 for 200,000 is unpaid.
--
-- Stock, all in W1: I1 opens at 20, NM1 brings 10 in, INV1 and INV2 take 5
-- and 1 out; I2 opens at 4, NM2 brings 5, INV3 takes 3. The stock lines
-- carry the item, warehouse and quantity that the derivation reads.
{{ config(materialized='table') }}

select *, now() as fetched_at from (values
  ('G1', 'J1',  1,'2026-01-15'::date,'131', 500000::numeric,0::numeric,'C1','B1','HD','INV1','VND',1::numeric,'',null,null,null::numeric),
  ('G2', 'J1',  2,'2026-01-15','5111',0,500000,'C1','B1','HD','INV1','VND',1,'',null,null,null),
  ('G3', 'J1c', 1,'2026-01-15','6321',300000,0,null,'B1','HD','INV1','VND',1,'',null,null,null),
  ('G4', 'J1c', 2,'2026-01-15','1561',0,300000,null,'B1','HD','INV1','VND',1,'','I1','W1',5),
  ('G5', 'J2',  1,'2026-01-20','131',150000,0,'C2','B1','HD','INV2','VND',1,'',null,null,null),
  ('G6', 'J2',  2,'2026-01-20','5111',0,150000,'C2','B1','HD','INV2','VND',1,'',null,null,null),
  ('G7', 'J2c', 1,'2026-01-20','6321',90000,0,null,'B1','HD','INV2','VND',1,'',null,null,null),
  ('G8', 'J2c', 2,'2026-01-20','1561',0,90000,null,'B1','HD','INV2','VND',1,'','I1','W1',1),
  ('G9', 'J3',  1,'2026-02-01','131',300000,0,'C3','B1','HD','INV3','VND',1,'',null,null,null),
  ('G10','J3',  2,'2026-02-01','5111',0,300000,'C3','B1','HD','INV3','VND',1,'',null,null,null),
  ('G11','J3c', 1,'2026-02-01','6321',180000,0,null,'B1','HD','INV3','VND',1,'',null,null,null),
  ('G12','J3c', 2,'2026-02-01','1561',0,180000,null,'B1','HD','INV3','VND',1,'','I2','W1',3),
  ('G13','J4',  1,'2026-02-10','1121',1200000,0,'C1','B1','BC','RC1','VND',1,'',null,null,null),
  ('G14','J4',  2,'2026-02-10','131',0,1200000,'C1','B1','BC','RC1','VND',1,'',null,null,null),
  ('G15','J5',  1,'2026-02-20','1121',100000,0,'C3','B1','BC','RC2','VND',1,'',null,null,null),
  ('G16','J5',  2,'2026-02-20','131',0,100000,'C3','B1','BC','RC2','VND',1,'',null,null,null),
  ('G25','J5r', 1,'2026-02-25','1121',-40000,0,'C3','B1','BC','RC2R','VND',1,'reversal',null,null,null),
  ('G26','J5r', 2,'2026-02-25','131',0,-40000,'C3','B1','BC','RC2R','VND',1,'reversal',null,null,null),
  ('G17','J6',  1,'2026-03-05','131',100000,0,'C1','B1','PK','DN1','VND',1,'debit note',null,null,null),
  ('G18','J6',  2,'2026-03-05','7111',0,100000,'C1','B1','PK','DN1','VND',1,'debit note',null,null,null),
  ('G19','J7',  1,'2026-01-10','1561',600000,0,'S1','B1','NM','NM1','VND',1,'','I1','W1',10),
  ('G27','J7',  3,'2026-01-10','1331',60000,0,'S1','B1','NM','NM1','VND',1,'VAT',null,null,null),
  ('G28','J7',  4,'2026-01-10','331',0,60000,'S1','B1','NM','NM1','VND',1,'VAT',null,null,null),
  ('G20','J7',  2,'2026-01-10','331',0,600000,'S1','B1','NM','NM1','VND',1,'',null,null,null),
  ('G21','J8',  1,'2026-02-05','331',700000,0,'S1','B1','BN','PM1','VND',1,'',null,null,null),
  ('G22','J8',  2,'2026-02-05','1121',0,700000,'S1','B1','BN','PM1','VND',1,'',null,null,null),
  ('G23','J9',  1,'2026-01-25','1561',200000,0,'S2','B1','NM','NM2','VND',1,'','I2','W1',5),
  ('G24','J9',  2,'2026-01-25','331',0,200000,'S2','B1','NM','NM2','VND',1,'',null,null,null)
) as t(gl_line_id, journal_id, line_no, posting_date, account_code, debit_amount, credit_amount, partner_id, branch_id, doc_type, doc_ref, currency, fx_rate, memo, item_id, warehouse_id, qty)
