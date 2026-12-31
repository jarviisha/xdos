The fixture source: every staging entity the core layer can read, from
inline rows rather than raw.records. It exists so that the whole of core
compiles and its tests run against a database that has never collected
anything: no source system ships with this repository, and code that cannot be run is code that has not been checked.

Built only when SOURCE=fixture — that is the folder model-paths then puts
on the project — against a database of its own, never the
deployment's. The rows are small and internally consistent: sales lines
agree with the ledger, settlements with the documents, movements with the
openings, so the reconciliation tests pass on it and fail the moment a
change breaks one of those agreements.

The seeds folder beside this one carries the fixture's own cfg_* rows — the
rules these rows were written against, account prefixes and customer groups
included — so the fixture builds without borrowing a deployment's rules, and a
deployment changing its rules does not break the fixture.
