# UAT release evidence

Recorded 27 December 2026. Synthetic evidence only. No live config, credential, deploy or production switch.

## Ready heads

| Item | SHA or link |
|---|---|
| Main | `57631284e881496208025fa0a9c3ca3b9d37a637` (#119 merged). |
| C2 #122 | `7a363401162d6a79f01de1412b0d0498d2b23ee9` on `cursor-uat-core-9bfb`. |
| Duet #121 | `4bff6bc4a301ee3cb5ec1b0016dae443899d2544` on `duet-d2`. It merged #122 `3910ed1` and now has `00097`–`00101`, which collide with #122 `00097`. |
| This C3 branch | `cursor-uat-release-9bfb`, stacked on #122 `7a36340`. |

Rajan merges. This record does not merge, deploy or accept UAT.

## Migration contract

Applied migrations `00001`–`00090` stay. #122 keeps unapplied `00091`–`00097`. #121 must renumber its unapplied `00091`–`00095` to `00098`–`00102`. Final combined schema is `00102`. Merge #122 before #121. Contract: `docs/DUET_UAT_CONTRACT.md`.

The real heads of #122 and #121 cannot be installed together while both contain a different `00097`. There is no exact combined SHA of those two PR heads.

## Combined rehearsal

A local rehearsal tree merged the local #122 draft with #121 `fad5535`, then applied the contract: Duet migrations renumbered to `00098`–`00102`, overlapping product columns kept, Duet party-attachment routes dropped, and Duet `PUT /masters/products/{id}/stock-rules` refused to turn loose sale off while loose stock was open. That tree is not a PR head.

On synthetic PostgreSQL the rehearsal installed schema 102 on a fresh database and upgraded schema 90 to 102. `delivery_challans`, `godowns` and `group_ledgers` were present. `TestCombinedCleanInstallAndUpgrade`, `TestCombinedGroupLedgerHold`, `TestDeliveryChallanAndGodown`, `TestProductStockContract`, `TestProductStockSettings`, `TestGroupLedgersNarrowing`, `TestPartyContactsAddressesFiles`, `TestGodownsBinsCostCentres`, `TestBillingHolds`, `TestPackConversion`, `TestUpgradeFromMerged118` and `TestNegativeStockFlags` passed. Combined `internal/db` and `internal/archcheck` passed after the reviewed `godowns` reads were listed.

## C2 checks on #122 `7a36340`

`TestPackConversion` passed: a new product starts with Allow Loose Sale No, and turning it off while loose stock is open returns 409 `loose_stock`. `TestGroupLedgerHoldContract` passed: create, edit and approve on a closed ledger return 409 `ledger_closed`, and the posted journal stays readable. `TestDeliveryChallanAndGodown` passed: challan approval writes one stock move, the linked invoice writes none, cancel of the billed challan returns 409, and a godown transfer before godown masters returns 422. `TestChallanBillOnce` passed: duplicate lines and concurrent approvals of one challan unit return 409 `challan_overbilled`; the approved invoice leaves stock at 1, receivable 118.00, cost 60.00 and goods delivered 0; authorized cancel restores receivable 0, cost 0 and goods delivered 60.00, and stock stays 1. `internal/inventory/docs.go` and `internal/sales/invoices.go` are gofmt-clean. Earlier C2 checks on this draft also passed. Live `ACCESS_SCOPE` and `OPERATIONAL_SCOPE` were not changed.

## CI

#121 is now `4bff6bc4a301ee3cb5ec1b0016dae443899d2544`. CI on an exact combined SHA of the real PR heads is not recorded, because that SHA does not exist. On #122 `1b7b638`, Backend failed because the ledger read of `delivery_challan_lines` was not listed. That read is listed on `7a36340`. CI on `7a36340` is recorded on the pull request after this push.

## F56

The assigned T01–T64 requirement text is still not in this repository, on main, or in GitHub issues. `docs/B09_F56_REGISTER.md` stays the record. Rows are not invented. F56 is HOLD.

## F94

The 11 categories and 13 December baseline scores are in `docs/B12_F94_RESCORE.md`. Original weights were not recoverable, so no new weighted total is written. Current limits that still hold: no real device proof, no authorised staging session, no measured production RTO/RPO, no live restore.

## F95 and operations

UAT technical verdict: HOLD. #121 is now `4bff6bc4a301ee3cb5ec1b0016dae443899d2544` and its `00097` collides with #122 `00097`. The real combined SHA of #122 and #121 is not available, so combined CI is not recorded. The local rehearsal is not that SHA.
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
