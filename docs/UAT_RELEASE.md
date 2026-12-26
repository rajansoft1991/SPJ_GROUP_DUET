# UAT release evidence

Recorded 27 December 2026. Synthetic evidence only. No live config, credential, deploy or production switch.

## Ready heads

| Item | SHA or link |
|---|---|
| Main | `d1a7dc8f67afad19b22baabbb076e65c0c722da7` (#120 merged). Main CI on that SHA was success. |
| C1 #119 | `c1eaeda5a4d9cfd524b8cac8f4db40bb689c4431` on `cursor-four-delivery-fixes-9bfb`. |
| C2 #122 | `5e556e33ebc98a9fc4010c16c7e0deed519976d5` on `cursor-uat-core-9bfb`, stacked on #119. |
| This C3 branch | `cursor-uat-release-9bfb`, from the C2 head above. |

Rajan merges. This record does not merge, deploy or accept UAT.

## C1

The four corrections stay on #119: later receipt does not cover an earlier outward; a goods-receipt cancel that would go below zero is refused; e-invoice and e-way use the saved GSTIN and do not guess a missing historical GSTIN; an old company request key returns the same group party when confirmed, otherwise `review_required`; voucher preflight catches leading zero, zero, overflow and collision.

On `c1eaeda`, Backend, Frontend, F07, F08, F09, F10, F11, F30 and Shell completed success. Deploy scenarios were still running at the last read of that head.

## C2 checks run on synthetic PostgreSQL

`TestPackConversion`, `TestProductStockContract`, `TestIntercompanyPair`, `TestUpgradeFromMerged118` (schema 89 to 96), `TestF24AccessSweep`, `TestF24CR1Types`. Earlier C2 checks are listed in `docs/handoffs/UAT-CORE.md`.

Live `ACCESS_SCOPE` and `OPERATIONAL_SCOPE` were not changed. The UAT candidate can turn them to enforce on known fixtures; that switch is not made here.

## F56

The assigned T01–T64 requirement text is still not in this repository, on main, or in GitHub issues. `docs/B09_F56_REGISTER.md` stays the record. Rows are not invented. F56 is HOLD.

## F94

The 11 categories and 13 December baseline scores are in `docs/B12_F94_RESCORE.md`. Original weights were not recoverable, so no new weighted total is written. Current limits that still hold: no real device proof, no authorised staging session, no measured production RTO/RPO, no live restore.

## F95 and operations

UAT technical verdict: HOLD until #119 deploy checks finish and #122 CI finishes on `5e556e3`. Backend on `353abe8` failed the route inventory and repository boundary checks; that fix is on `5e556e3`.
Operations verdict: HOLD.
F95 production: HOLD until an authorised release.

## Uncovered prerequisites

| Dependency | Effect |
|---|---|
| Authorised isolated HTTPS staging | F28 entry, cookies, MFA, session revocation and protected exports were not exercised on staging. |
| Real Chrome, Edge, phone or tablet | F33 and F91 device proof is not claimed. |
| Authorised test mailbox and DNS | Password reset delivery and noreply/accounts/reports/support sender proof were not run. No secret is recorded. |
| Off-server backup copy and recovery drill on the final SHA | F34 and F88–F90 RTO ≤2h and RPO ≤15min are not newly measured here. |
| T01–T64 source list | F56 cannot be closed. |
| Workload of 100 companies, 500 branches, 500 users, 100 concurrent | Not measured in this record. |

## Suggested UAT steps

1. Merge only after #119 and #122 required checks are green. Do not merge from this note.
2. On a synthetic company, confirm a sale cannot use a later receipt to cover an earlier date, and a receipt cancel that would go below zero is refused.
3. Confirm purchase billing stops when company or branch billing is off, and Product Stop Billing still allows purchase intake.
4. Confirm negative sale stays refused unless product, company and branch flags are all Yes, and an override needs a reason.
5. Classify packs, turn Allow Loose Sale off only at zero loose stock, and sell whole packs.
6. Create an intercompany pair, confirm each company separately, and check that neither company's stock or journal changes.
7. Open receivable ageing on an earlier date and confirm a later receipt does not change that earlier balance.
8. Keep F95 on HOLD.
