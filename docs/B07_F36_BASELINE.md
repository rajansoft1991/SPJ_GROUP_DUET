# F36 · Old-data check and upgrade baseline

Read-only. `db.CheckBaseline` does not insert, update, delete or repair a row.

## Write paths inventoried

Accounting journals are written by `internal/ledger`, `internal/finance` (journals and journal import) and `internal/seed`. Stock moves are written by `internal/stock`. Document numbers are taken from `number_series` in sales, purchase, receipts, notes, orders, inventory, finance, payroll, manufacturing, POS and the matching seed files.

## What the signed comparison holds

For one database the report records:

- schema version
- posted and cancelled journal debit and credit by company, branch, currency and financial year (April to March)
- stock quantity by company, branch and financial year
- numbering counters
- variances, each with the row id, company, branch, currency, financial year, detail, class and disposition

The signature is the SHA-256 of that canonical text. A second read of unchanged data returns the same signature.

Variance kinds: unbalanced journal, cancelled journal without a reversal, duplicate journal number, duplicate invoice number, duplicate bill number, journal source missing, stock-move source missing.

A variance found before an upgrade is classed `historical`. A variance found only after the upgrade is classed `current`. Both stay open. The checker does not repair either.

## Proof

`TestF36Baseline` on a disposable local database:

- fresh install to the current schema has no variances and a stable signature
- upgrade from the previous schema to the current schema keeps the company, branch, currency and financial-year balances
- a historical unbalanced posted journal is reported, classed historical, and left unbalanced
- a later unbalanced journal is reported as current and left unbalanced

CI runs that test with `SPJ_REQUIRE_DB_TESTS=1`, so a skip fails the Backend job.

No live database was read. No automatic repair was run.
