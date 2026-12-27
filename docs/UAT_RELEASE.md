# UAT release evidence

Recorded 27 December 2026. Synthetic evidence only. No live config, credential, deploy or production switch.

## Ready heads

| Item | SHA or link |
|---|---|
| Main | `57631284e881496208025fa0a9c3ca3b9d37a637` (#119 merged). |
| C2 #122 | `f61b6f107a5ee3a9ef262bc95e0bd4a282eadb57` on `cursor-uat-core-9bfb`. |
| Duet #121 | `c236042821bcaf6f5614bdc717784c1883c12ac1` on `duet-d2`. It keeps Cursor `00097_delivery_godown.sql` and Duet `00098`–`00102`. That `00097` is the earlier file without `challan_cost`, because #121 merged #122 `1a0ddd6`. |
| This C3 branch | `cursor-uat-release-9bfb`, stacked on #122 `f61b6f1`. |

Rajan merges. This record does not merge, deploy or accept UAT.

## Migration contract

Applied migrations `00001`–`00090` stay. #122 keeps unapplied `00091`–`00097`. #121 now has `00098`–`00102`. Final combined schema is `00102`. Merge #122 before #121. Contract: `docs/DUET_UAT_CONTRACT.md`.

## Combined build

A local merge of #122 `f61b6f107a5ee3a9ef262bc95e0bd4a282eadb57` and #121 `c236042821bcaf6f5614bdc717784c1883c12ac1` completed with no Git conflict. The only file changed on both heads, `backend/cmd/api/challan_godown_db_test.go`, merged automatically. Local combined SHA `93455a0a9cdc2547852a431c1929a3a1bd76537c`. That tree is not a PR head. It keeps #122 `00097_delivery_godown.sql`, including `sales_invoice_lines.challan_cost`, the godown reversal fix, and Duet `00098`–`00102`.

On synthetic PostgreSQL that combined tree installed schema 102 on a fresh database and upgraded schema 90 to 102. `delivery_challans`, `godowns` and `group_ledgers` were present, and `sales_invoice_lines.challan_cost` existed after the upgrade. Combined `internal/archcheck` passed. `TestUpgradeFromMerged118`, `TestChallanPartialCost`, `TestGodownTransferDemand`, `TestChallanBillOnce`, `TestDeliveryChallanAndGodown` and `TestChallanCancelRestoresGodown` passed on that tree.

#121 head alone is not this combined build. Its `00097` has no `challan_cost`.

## C2 checks on #122 `f61b6f1`

`TestChallanPartialCost` billed one unit costing 60.01 as two half invoices. After both, COGS was 60.01 and Goods Delivered was 0.00. Cancel and rebill kept that total. `TestGodownTransferDemand` refused two lines of 0.6 against one unit in the source godown, and concurrent transfers of that unit allowed only one approval. `TestChallanBillOnce` still refused duplicate lines and concurrent approvals with `challan_overbilled`. `TestChallanCancelRestoresGodown` placed 2 units in one godown, dispatched 1 and cancelled the challan. The godown, the branch total and the godown value returned to 2, 2 and 60.00, and Unassigned stayed 0. Cancelling a godown-tagged invoice and adjustment used the same reversal. An unassigned challan stayed unassigned after cancel. Live `ACCESS_SCOPE` and `OPERATIONAL_SCOPE` were not changed.

## CI

#121 is `c236042821bcaf6f5614bdc717784c1883c12ac1`. The local combined SHA is not a PR head, so CI on that combined SHA is not recorded. CI on #122 `f61b6f1` is recorded on the pull request after this push.

## F56

The assigned T01–T64 requirement text is still not in this repository, on main, or in GitHub issues. `docs/B09_F56_REGISTER.md` stays the record. Rows are not invented. F56 is HOLD.

## F94

The 11 categories and 13 December baseline scores are in `docs/B12_F94_RESCORE.md`. Original weights were not recoverable, so no new weighted total is written. Current limits that still hold: no real device proof, no authorised staging session, no measured production RTO/RPO, no live restore.

## F95 and operations

UAT technical verdict: HOLD. The current heads merge and the combined tree installs and upgrades to schema 102. That combined SHA is not a PR head, and CI on it is not recorded.
Operations verdict: HOLD.
F95 production: HOLD until an authorised release.

## Uncovered prerequisites

| Dependency | Effect |
|---|---|
| Combined SHA as a PR head, with CI | Local combined install and upgrade passed. Combined CI is not recorded. |
| Authorised isolated HTTPS staging | F28 entry, cookies, MFA, session revocation and protected exports were not exercised on staging. |
| Real Chrome, Edge, phone or tablet | F33 and F91 device proof is not claimed. |
| Authorised test mailbox and DNS | Password reset delivery and noreply/accounts/reports/support sender proof were not run. No secret is recorded. |
| Off-server backup copy and recovery drill on the final SHA | F34 and F88–F90 RTO ≤2h and RPO ≤15min are not newly measured here. |
| T01–T64 source list | F56 cannot be closed. |
| Workload of 100 companies, 500 branches, 500 users, 100 concurrent | Not measured in this record. |

## Suggested UAT steps

1. Do not merge. Wait until the combined SHA is a reviewed head and its CI is green.
2. On a synthetic company, confirm a sale cannot go below zero unless product, company and branch flags are all Yes, and billing hold runs first.
3. Confirm a new product starts with Allow Loose Sale No, and loose sale cannot be turned off while loose stock is open.
4. Confirm a closed group ledger refuses journal create, edit and approve, and a posted journal stays readable.
5. Confirm a delivery challan moves stock, a later linked invoice does not move it again, a second invoice cannot bill the same challan unit, and a godown transfer keeps the branch quantity.
6. Open receivable ageing on an earlier date and confirm a later receipt does not change that earlier balance.
7. Keep F95 on HOLD.
