The second fixture source: a system with a ledger and an opening balance but
no receivable or payable book of its own. It exists to build and test the
path core takes for such a source — documents and settlements derived from
the ledger, oldest first — which the first fixture cannot exercise, because
it keeps a receivable book and core uses that when it has one.

Small on purpose: the ledger, the openings, the partner catalogues, one
warehouse, and enough sales lines for the tests every source must pass. The
same ledger proves the stock and purchase derivations: its stock postings
carry item, warehouse and quantity, and its purchase journal carries VAT. The numbers are
chosen so that each rule the derivation encodes is visible in one partner:
C1 carries an opening that the first receipt has to settle before any
invoice; C2 starts in credit and stays there; C3 is the plain case. S1 and
S2 are the same two shapes on the payable side. Built only when
SOURCE=fixture_ledger, against a database of its own, never a deployment.
