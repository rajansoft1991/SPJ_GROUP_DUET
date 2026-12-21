# Group 02 · Database integrity, upgrades and historical reconciliation

Evidence from disposable PostgreSQL 17 databases. Source is main `20e7faafa35d9c5c7198d0f63e4061a7f825512f`, schema 53. No data was repaired. No constraint was added. No financial policy was changed.

## 02.1 Journal integrity

On a fresh demo release, 7 posted entries balanced and each header total matched its debit sum. Demo payment allocations matched invoice and bill `amount_paid`. No demo year was closed, and there was no reversal yet.

The API refused an unbalanced journal with 422. A balanced journal posted at 10.00 debit and 10.00 credit. Cancelling it wrote a reversal of 10.00 debit and 10.00 credit and marked the original cancelled.

A direct commit of one posted manual line, debit 1.00 and credit 0.00, succeeded. The schema checks that a line is one-sided and non-negative. It does not check that a posted entry balances, and it does not check the header total.

A synthetic closing through 31 Mar 2026 made the API refuse approval of a journal dated 31 Mar 2026 with 409. The same closed date accepted a direct posted journal commit. The API checks the closed year. The database does not.

Smallest constraint proposal, not applied: a deferred constraint trigger that, at commit, requires every posted or cancelled entry to have equal debit and credit sums and a header total equal to the debit sum, and refuses a new posting dated on or before the latest closed year. Drafts, the release backfill and a reversal written in the same transaction as the cancellation must stay allowed. Owner sign-off is required before that rollout. Existing rows on this demo database already balance, except the probe rows written for this check.

## 02.2 Cross-entity and line consistency

Demo rows had no invoice, bill, journal or payment whose branch, party, account or line company belonged to another company. Invoice header taxable matched the line sum.

Committed probes then succeeded:

- an SPJT invoice on branch ANDH of SPJR
- an SPJT invoice whose customer belongs to SPJR
- a line on that invoice whose `company_id` is SPJR while the item belongs to SPJT

The foreign keys require the referenced rows to exist. They do not require the same company. Nothing was reassigned or deleted.

Valid exception to preserve: a stock transfer posts lines for the receiving branch as well as the sending branch. The demo transfer was still a draft, so that exception was not present as a posted journal in this fixture. A future company check must allow that receiving-branch line.

Constraint proposal, not applied: composite foreign keys from each document to `(company_id, branch_id)`, `(company_id, customer_id)` or `(company_id, supplier_id)`, and from each line to its header's company, after an upgrade rehearsal of existing rows. Owner sign-off is required.

## 02.3 Upgrade rehearsal

This repository has no pre-ledger release. The first commit `93c5852` already contains migrations 00001 through 00009, including finance. Current release still posted 5 seed documents that had no journal yet.

Pre-costing release `9bb4f2e577e103c5b58c7e1e10bd833cb110281e` is schema 12. Its API migrates and runs `ledger.Backfill` on every start. A disposable database seeded by that API had 18 stock moves, quantity 2435.000, 6 journals, 5 posted, no unbalanced entry, no duplicate posting, and no approved invoice without a journal.

Current `api -release` moved that database from schema 12 to 53. Stock quantity stayed 2435.000. Every move received a value. Move value 1053950.00 equalled `stock_costs` value. Journal count stayed 6. No duplicate posting. Approved invoices and bills each had a journal. A second release applied 0 migrations and left those totals unchanged.

The stock and ledger backfill comments said those functions run at every start. Only `release.Run` calls them. The comments now say that.

Later transaction classes that did not exist at schema 12 were not added to the backfill.

## 02.4 Migration history

Against merged main, three migration files were edited after they were added:

- `00027_payment_tds.sql` later renamed the TDS payable account.
- `00046_demo_installation.sql` was changed to `IF NOT EXISTS` and then back.
- `00048_audit_trail.sql` later made the down migration refuse to drop audit evidence.

Those edits are already on main. They were not rewritten.

`scripts/ci/migration-history.sh` compares each migration file with the base branch and fails if a file that already exists there has changed. It is not wired into CI. PR #45 changes `.github/workflows/ci.yml`, so adding the step needs that coordination.

## Holds

No schema constraint, data repair or new financial policy was applied. Product Master, negative stock, Stop Billing, B06, F35 and PR #46 stay on hold. PR #48 stays on its own branch.
