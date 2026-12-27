# UAT release evidence

Recorded 27 December 2026. Synthetic evidence only. No live config, credential, deploy or production switch.

## Ready heads

| Item | SHA or link |
|---|---|
| Main | `57631284e881496208025fa0a9c3ca3b9d37a637` (#119 merged). |
| C2 #122 | `67fb380c990cce604e9a7bce8bf18d15be998820` on `cursor-uat-core-9bfb`. |
| Duet #121 | `4bff6bc4a301ee3cb5ec1b0016dae443899d2544` on `duet-d2`. It already has Cursor `00091`–`00096` and its own `00097`–`00101`, which collide with #122 `00097`. |
| This C3 branch | `cursor-uat-release-9bfb`, stacked on #122 `67fb380`. |

Rajan merges. This record does not merge, deploy or accept UAT.

## Migration contract

Applied migrations `00001`–`00090` stay. #122 keeps unapplied `00091`–`00097`. #121 must renumber its unapplied `00097`–`00101` to `00098`–`00102`. Final combined schema is `00102`. Merge #122 before #121. Contract: `docs/DUET_UAT_CONTRACT.md`.

The real heads of #122 and #121 cannot be installed together while both contain a different `00097`. There is no exact combined SHA of those two PR heads.

## Combined rehearsal

A local tree merged #122 `67fb380c990cce604e9a7bce8bf18d15be998820` with #121 `4bff6bc4a301ee3cb5ec1b0016dae443899d2544`. Git reported six content conflicts: `billing_holds_db_test.go`, `party_legacy_upgrade_db_test.go`, `finance/handler.go`, `readiness_db_test.go`, `docs/API_ROUTES.md` and `docs/MODULES.md`. The tree keeps Cursor `00097_delivery_godown.sql` and renumbers Duet `00097`–`00101` to `00098`–`00102`. That tree is not a PR head. #121 itself still has the colliding `00097`.

On synthetic PostgreSQL the resolved tree installed schema 102 on a fresh database and upgraded schema 90 to 102. `delivery_challans`, `godown_transfers`, `reference_entries`, `party_addresses`, `product_manufacturers`, `godowns` and `group_ledgers` were present, and `sales_invoice_lines.challan_cost` existed. `TestCombinedCleanInstallAndUpgrade` and `TestUpgradeFromMerged118` passed. Combined `internal/archcheck` passed after the reviewed `godowns` reads were listed. `TestChallanPartialCost`, `TestGodownTransferDemand` and `TestChallanBillOnce` passed on that tree.

## C2 checks on #122 `67fb380`

`TestChallanPartialCost` billed one unit costing 60.01 as two half invoices. After both, COGS was 60.01 and Goods Delivered was 0.00. Cancel of the second half restored COGS 30.01 and Goods Delivered 30.00; rebill returned COGS 60.01 and Goods Delivered 0.00. Cancel of the first half while the second stayed posted left COGS 30.00 and Goods Delivered 30.01; rebill again cleared Goods Delivered. `TestGodownTransferDemand` refused two lines of 0.6 against one unit in the source godown, and concurrent transfers of that unit allowed only one approval. `TestChallanBillOnce` still refused duplicate lines and concurrent approvals with `challan_overbilled`. Live `ACCESS_SCOPE` and `OPERATIONAL_SCOPE` were not changed.

## CI

#121 is `4bff6bc4a301ee3cb5ec1b0016dae443899d2544`. CI on an exact combined SHA of the real PR heads is not recorded, because #121 still contains `00097_reference_catalogues.sql`. CI on #122 `67fb380` is recorded on the pull request after this push.

## F56

The assigned T01–T64 requirement text is still not in this repository, on main, or in GitHub issues. `docs/B09_F56_REGISTER.md` stays the record. Rows are not invented. F56 is HOLD.

## F94

The 11 categories and 13 December baseline scores are in `docs/B12_F94_RESCORE.md`. Original weights were not recoverable, so no new weighted total is written. Current limits that still hold: no real device proof, no authorised staging session, no measured production RTO/RPO, no live restore.

## F95 and operations

UAT technical verdict: HOLD. #121 is `4bff6bc4a301ee3cb5ec1b0016dae443899d2544` and its `00097` collides with #122 `00097`. The local resolved tree is not a PR head, and combined CI on the real PR heads is not recorded.
Operations verdict: HOLD.
F95 production: HOLD until an authorised release.

## Uncovered prerequisites

| Dependency | Effect |
|---|---|
| Duet renumber of #121 to `00098`–`00102` | Real combined install, upgrade and CI cannot run. |
| Authorised isolated HTTPS staging | F28 entry, cookies, MFA, session revocation and protected exports were not exercised on staging. |
| Real Chrome, Edge, phone or tablet | F33 and F91 device proof is not claimed. |
| Authorised test mailbox and DNS | Password reset delivery and noreply/accounts/reports/support sender proof were not run. No secret is recorded. |
| Off-server backup copy and recovery drill on the final SHA | F34 and F88–F90 RTO ≤2h and RPO ≤15min are not newly measured here. |
| T01–T64 source list | F56 cannot be closed. |
| Workload of 100 companies, 500 branches, 500 users, 100 concurrent | Not measured in this record. |

## Suggested UAT steps

1. Do not merge. Wait until #121 is renumbered and the real combined SHA has green CI.
2. On a synthetic company, confirm a sale cannot go below zero unless product, company and branch flags are all Yes, and billing hold runs first.
3. Confirm a new product starts with Allow Loose Sale No, and loose sale cannot be turned off while loose stock is open.
4. Confirm a closed group ledger refuses journal create, edit and approve, and a posted journal stays readable.
5. Confirm a delivery challan moves stock, a later linked invoice does not move it again, a second invoice cannot bill the same challan unit, and a godown transfer keeps the branch quantity.
6. Open receivable ageing on an earlier date and confirm a later receipt does not change that earlier balance.
7. Keep F95 on HOLD.
