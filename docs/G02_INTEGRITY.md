# Group 02 · Database integrity, upgrades and historical reconciliation

Evidence from disposable PostgreSQL 17 databases. Main is `f2dafdc551f8d645a9bc3904adc99505e2e15cde`, which includes merged PR #48 and migration `00054`. Rajan approved the safeguards on 2026-12-21. Migrations `00055` and `00056` add them. No existing row was repaired.

## 02.1 Journal integrity

On a fresh demo release, 7 posted entries balanced and each header total matched its debit sum. Demo payment allocations matched invoice and bill `amount_paid`. No demo year was closed, and there was no reversal yet.

The API refused an unbalanced journal with 422. A balanced journal posted at 10.00 debit and 10.00 credit. Cancelling it wrote a reversal of 10.00 debit and 10.00 credit and marked the original cancelled.

Before the safeguard, a direct commit of one posted manual line, debit 1.00 and credit 0.00, succeeded. A synthetic closing through 31 Mar 2026 made the API refuse approval of a journal dated 31 Mar 2026 with 409, while the same closed date accepted a direct posted journal commit.

`00055_journal_integrity.sql` now checks at commit. A posted or cancelled entry needs at least one line, equal debit and credit sums, and a header total equal to each side, using `numeric(18,2)`. A new posting, a draft turned posted, or a date change cannot land on or before the latest closed year. Year-end closing entries keep source `finance.closing`. Drafts may stay incomplete. A matching reversal in the same transaction as the cancellation still commits. An unbalanced commit leaves no row.

On draft head `36d95052d2f79df2e2c746c7d714b0cb9758db79`, a close that locked the company and read a posted 10.00 journal could still commit after a concurrent edit changed that journal to 20.00. After reopen of closing A and a new close B, a new `finance.closing` journal for 8.00 with `source_id` A also committed. The same migration now takes the company lock, in company-id order, before a posted financial edit, line change, cancellation, removal or company move, and rechecks closed books after waiting. A new closing posting must name the current active closing. Narration may still change. A same-transaction close, cancellation of a historical closing journal, and a valid reclose still commit. The replay left the journal at 10.00 against close profit 10.00, and the stale source failed with `closing active` and left no journal. `00055` is still only on this draft, so a disposable database already at schema 56 must be rebuilt to pick up the replaced functions.

## 02.2 Cross-entity and line consistency

Demo rows had no invoice, bill, journal or payment whose branch, party, account or line company belonged to another company. Invoice header taxable matched the line sum.

Committed probes then succeeded:

- an SPJT invoice on branch ANDH of SPJR
- an SPJT invoice whose customer belongs to SPJR
- a line on that invoice whose `company_id` is SPJR while the item belongs to SPJT

The foreign keys require the referenced rows to exist. They do not require the same company. Nothing was reassigned or deleted.

`00056_reference_integrity.sql` refuses a mismatched company, branch, party, voucher, header or line at commit. A transfer may use its sending branch and its receiving branch when both belong to the same company. Customers and suppliers stay the existing company-specific links. No group Party was created, and no Party row was copied or restricted.

A later probe on a fresh schema 56 database committed a posted ₹100 invoice for customer C1 and a posted ₹10 receipt for customer C2 allocated to that invoice, in the same company and branch. Changing the party of a correctly allocated C1 receipt to C2 also committed. `reference_problems()` returned no row. The API already refuses those settlements. `00056` now applies the same rule at commit and in the upgrade preflight: a receipt settles only a sales invoice of the same company, customer and branch, and a supplier payment settles only a purchase bill of the same company, supplier and branch. A party, branch or document change on either side is checked again. A multi-step rewrite may disagree until commit. A partial allocation, an unallocated advance, a cancellation that keeps a matching allocation, and a transfer between two branches of one company still commit. An existing wrong-party allocation stops the upgrade and is left unchanged.

On a fresh demo release, every posted journal balanced and `reference_problems()` returned no row. Stock quantity was 3775.000 and move value was 1129400.00. A repeat release left those totals unchanged.

## 02.3 Upgrade rehearsal

This repository has no pre-ledger release. The root commit `acfb947` contains only `README.md`. The first code commit is `93c5852`, which already contains migrations 00001 through 00009, including finance. Current release still posted 5 seed documents that had no journal yet.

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

`scripts/ci/migration-history.sh` walks every migration path on the base branch. An edit, a committed deletion, a rename, a type change, or a missing file fails. A missing base ref or a Git error fails closed. `scripts/ci/migration-history_test.sh` repeats those cases. The check is not wired into CI. PR #45 changes `.github/workflows/ci.yml`, so adding the step needs that coordination.

A schema 54 database with one unbalanced posted journal refused the upgrade and stayed at schema 54, with the row unchanged. A schema 54 database with a balanced journal upgraded to schema 56, and a repeat migrate changed nothing.

## Holds

Product Master, negative stock, Stop Billing, B06, F35 and PR #46 stay on hold. Party redesign stays deferred.
