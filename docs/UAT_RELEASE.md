# UAT release evidence

Recorded 27 December 2026. Synthetic evidence only. No live config, credential, deploy or production switch.

## Ready heads

| Item | SHA or link |
|---|---|
| Main | `63d7e878129150d768add37577a760b877c147a4` (#128 merged). |
| C2 #122 | `f61b6f107a5ee3a9ef262bc95e0bd4a282eadb57`, merged to main. |
| Duet #121 | `5e5806069f516d8cc5009b43bafa08f90cdd4199` on `duet-d2`, merged to main `4acfc14`. It contains main `66ea1b2`, including `sales_invoice_lines.challan_cost` and the godown reversal fix, and Duet `00098`–`00102`. |
| This C3 branch | `cursor-uat-release-9bfb`, based on main `66ea1b2`. |

Rajan merges. This record does not merge, deploy or accept UAT.

## Migration contract

Applied migrations `00001`–`00090` stay. Main has #122 `00091`–`00097`, #121 `00098`–`00102`, #125 `00103` and #128 `00104`. Final schema on main is `00104`. #122, #121, #125, #127 and #128 are merged. Contract: `docs/DUET_UAT_CONTRACT.md`.

## Combined build

#121 `5e5806069f516d8cc5009b43bafa08f90cdd4199` already contains main `66ea1b212814135dd695d738adc4ee24bfe55222`. A merge of main and that #121 head has no Git conflict, and the combined tree is that #121 head. It keeps `00097_delivery_godown.sql`, including `sales_invoice_lines.challan_cost`, the godown reversal fix, and Duet `00098`–`00102`.

On synthetic PostgreSQL that combined tree installed schema 102 on a fresh database and upgraded schema 90 to 102. `delivery_challans`, `godowns` and `group_ledgers` were present, and `sales_invoice_lines.challan_cost` existed after the upgrade. Combined `internal/archcheck` passed. `TestUpgradeFromMerged118`, `TestChallanPartialCost`, `TestGodownTransferDemand`, `TestChallanBillOnce`, `TestDeliveryChallanAndGodown` and `TestChallanCancelRestoresGodown` passed on that tree.

## C2 checks on #122 `f61b6f1`

`TestChallanPartialCost` billed one unit costing 60.01 as two half invoices. After both, COGS was 60.01 and Goods Delivered was 0.00. Cancel and rebill kept that total. `TestGodownTransferDemand` refused two lines of 0.6 against one unit in the source godown, and concurrent transfers of that unit allowed only one approval. `TestChallanBillOnce` still refused duplicate lines and concurrent approvals with `challan_overbilled`. `TestChallanCancelRestoresGodown` placed 2 units in one godown, dispatched 1 and cancelled the challan. The godown, the branch total and the godown value returned to 2, 2 and 60.00, and Unassigned stayed 0. Cancelling a godown-tagged invoice and adjustment used the same reversal. An unassigned challan stayed unassigned after cancel. Live `ACCESS_SCOPE` and `OPERATIONAL_SCOPE` were not changed.

## CI

CI on #122 `f61b6f107a5ee3a9ef262bc95e0bd4a282eadb57` succeeded: Backend, Regression (F07), Shell and compose checks, and Deploy, failure and rollback scenarios. Runs: https://github.com/rajansoft1991/SPJ_GROUP_DUET/actions/runs/52049803993 and https://github.com/rajansoft1991/SPJ_GROUP_DUET/actions/runs/52049803975.

Post-merge CI on main `66ea1b212814135dd695d738adc4ee24bfe55222` succeeded, including Backend, Regression (F07), Shell and compose checks, and Deploy, failure and rollback scenarios.

CI on the combined tree, #121 head `5e5806069f516d8cc5009b43bafa08f90cdd4199`, succeeded: Backend, Regression (F07), Shell and compose checks, and Deploy, failure and rollback scenarios. Runs: https://github.com/rajansoft1991/SPJ_GROUP_DUET/actions/runs/52057668950 and https://github.com/rajansoft1991/SPJ_GROUP_DUET/actions/runs/52057668953.

Post-merge CI on main `4acfc1406a33a6147b0d11b3ae2f6e95bf08fd0e` succeeded: Backend, Regression (F07), Frontend, Readiness, Release, Recovery, Database roles, Compose and Shell and compose checks. Run: https://github.com/rajansoft1991/SPJ_GROUP_DUET/actions/runs/52070798354.

Infrastructure on that same main SHA succeeded: Shell and compose checks, and Deploy, failure and rollback scenarios. Run: https://github.com/rajansoft1991/SPJ_GROUP_DUET/actions/runs/52070798325.

After those checks, the existing production deploy workflow deployed `4acfc14` and reported schema 97 to 102. Run: https://github.com/rajansoft1991/SPJ_GROUP_DUET/actions/runs/52075502529. This record did not start that deploy.

Post-merge CI on main `45da761bfdac5c8cf086f35b98d9f0f3ccf1f377` succeeded. Run: https://github.com/rajansoft1991/SPJ_GROUP_DUET/actions/runs/52116640394. Infrastructure on that SHA succeeded: Shell and compose checks, and Deploy, failure and rollback scenarios. Run: https://github.com/rajansoft1991/SPJ_GROUP_DUET/actions/runs/52116640220.

Post-merge CI on main `b1b4cd30dab45c6d2a4eb34ddf983520eb586bea` succeeded: Backend, Regression (F07), Frontend, Readiness, Release, Recovery, Database roles and Compose. Run: https://github.com/rajansoft1991/SPJ_GROUP_DUET/actions/runs/52127829535. Infrastructure on that SHA succeeded: Shell and compose checks, and Deploy, failure and rollback scenarios. Run: https://github.com/rajansoft1991/SPJ_GROUP_DUET/actions/runs/52127829588.

After those checks, the existing production deploy workflow deployed `45da761` and reported success. Run: https://github.com/rajansoft1991/SPJ_GROUP_DUET/actions/runs/52121768860. This record did not start that deploy.

## F56

Rajan supplied the redacted T01–T64 extract on 27 December 2026. `docs/B09_F56_REGISTER.md` maps each row. Before this gap batch: verified on main 37, draft evidence 4, gap 20, blocked 3. After the batch on this #124 branch: verified on main 37, draft evidence 19, gap 5, blocked 3. After T21, T40 and T50: verified on main 37, draft evidence 22, gap 2, blocked 3. Old M/P/E/B/C marks were not reused as verdicts. F56 stays HOLD until the remaining gaps and blocked rows are closed or accepted.

#128 is merged. Main is `63d7e878129150d768add37577a760b877c147a4`. Post-merge CI on that SHA succeeded: https://github.com/rajansoft1991/SPJ_GROUP_DUET/actions/runs/52216688386. Infrastructure failed: https://github.com/rajansoft1991/SPJ_GROUP_DUET/actions/runs/52216688295. Deploy, failure and rollback failed after Docker Hub returned 502 for `golang:1.27-alpine`. Production deploy was refused and skipped. T33, T61, T62 and T64 stay draft evidence.

On that main, `TestD3TransferNumbers`, `TestF43POSNumberLengths`, `TestF43POSNumbersLive`, `TestT60ClientFlowsReconcile`, `TestT36HorizontalImportRejectsPartial`, `TestT35RegisterExport` and `TestT11CompanyMasterHistory` passed. That is the #127 evidence for T15, T16, T60, T36, T35, T11 and T34. `TestMakerPackStock` passed for T54.

Remaining evidence rows were checked against existing code and tests on this main. They stay gap where the original check is wider than the proof.

## #128 merged; post-merge Infrastructure failed

Recorded 28 December 2026. #128 merged as main `63d7e878129150d768add37577a760b877c147a4`. Pre-merge head was `2cb51a322049ba62492f2a4f3792efc26b3ecf8a`. Post-merge CI succeeded. Post-merge Infrastructure failed. T33, T61, T62 and T64 stay draft evidence until a later Infrastructure run on `63d7e87` succeeds.

All 12 checks passed on that head. CI: https://github.com/rajansoft1991/SPJ_GROUP_DUET/actions/runs/52144020183. Infrastructure: https://github.com/rajansoft1991/SPJ_GROUP_DUET/actions/runs/52144020227. Backend: https://github.com/rajansoft1991/SPJ_GROUP_DUET/actions/runs/52144020183/job/161239330475. Frontend: https://github.com/rajansoft1991/SPJ_GROUP_DUET/actions/runs/52144020183/job/161239330675. Deploy, failure and rollback: https://github.com/rajansoft1991/SPJ_GROUP_DUET/actions/runs/52144020227/job/161242827032.

Draft evidence: T33 Card/Table, T61 e-document reason, T62 supplier IRN/EWB, T64 credit and debit notes. Stock and reversal proof is `TestChallanInvoiceCreditReturn`. Reconciliation reuse is `TestT60ClientFlowsReconcile`. Register page size and customer no-op stay partial on T28 and T10. T24 A39 routes, screens and fields are mapped in the F56 register. T56 MASTER-07 Keep is unchanged and is not the remaining in-scope master workflow.

Remaining blockers: T03 live rollout; staging, physical devices and a real mailbox HOLD; A39 owner crosswalk; MASTER-07 Keep; live `ACCESS_SCOPE` and `OPERATIONAL_SCOPE` stay off. Remaining F56 gaps after T21, T40 and T50: T03, T12.

## Independent smoke on main `4acfc14`

Disposable PostgreSQL 17, synthetic users. `TestF54SignInRevocation`, `TestF49G1Access`, `TestF23ScopeModes` and `TestF55ScopeRehearsal` passed. Also passed: `TestF47CompanyLocations`, `TestEDocumentSavedGSTIN`, `TestF67BankAccess`, `TestF68CommonExpense`, `TestF69AllocationMethods`, `TestD3TransferNumbers`, `TestF57`–`TestF62`, `TestPartyAttachmentLimit`, `TestF80ListDatesLoad`, `TestReceivableAndPayableAgeing`, `TestAgeingAsOfIgnoresLaterReceipt`, `TestPartyContactsAddressesFiles`, `TestPartyIdentity`, `TestF43POSNumbersLive`, `TestF43POSNumberLengths`, `TestPreflightRewrite`, `TestDeliveryChallanAndGodown`, `TestF45LedgerStockReconcile`. Frontend: `list-dates.test.ts`, `pager.test.tsx`, `parties.test.tsx`, `period.test.ts` (29 tests).

Local API on this host, schema 102, synthetic demo: cashier sign-in succeeded; admin sign-in stopped at two-step setup; storekeeper `/me` showed only SPJT / BHWD; a foreign company returned 403 `no_access`. Forgot-password for a known and an unknown email both returned 202. A local SMTP catcher received the reset mail. The first reset succeeded; reuse failed. That catcher is not a real mailbox.

Local browser on `http://127.0.0.1:3011`: desktop cashier sign-in, POS sales Current Quarter and Reset dates, admin two-step gate, forgot-password form, and a 390×844 cashier home. This is browser emulation, not a physical phone or tablet.

## F94

The 11 categories and 13 December baseline scores are in `docs/B12_F94_RESCORE.md`. Original weights were not recoverable, so no new weighted total is written. Current limits that still hold: no real device proof, no authorised staging session, no measured production RTO/RPO, no live restore.

## F95 and operations

UAT technical verdict: HOLD. #128 is on main `63d7e87`. Post-merge CI on that SHA succeeded. Infrastructure deploy scenarios failed. Staging, physical devices and a real mailbox are still missing. F56 has gaps and blocked rows. Production was not used as a substitute.
Operations verdict: HOLD.
F95 production: HOLD until an authorised release.

## Uncovered prerequisites

| Dependency | Effect |
|---|---|
| Authorised isolated HTTPS staging | F28 entry, cookies, MFA, session revocation and protected exports were not exercised on staging. |
| Real Chrome, Edge, phone or tablet | F33 and F91 device proof is not claimed. Local 390×844 emulation is not a physical device. |
| Authorised test mailbox and DNS | Real mailbox delivery was not run. The local SMTP catcher is not mailbox UAT. No secret is recorded. |
| Off-server backup copy and recovery drill on the final SHA | F34 and F88–F90 RTO ≤2h and RPO ≤15min are not newly measured here. |
| T01–T64 gaps and blocked rows | F56 stays HOLD. See `docs/B09_F56_REGISTER.md`. |
| #127 merge and the Common build after it | #127 is merged as main `b1b4cd3`. Post-merge CI and Infrastructure succeeded. Remaining UAT on that SHA is still open. |
| T33, T61, T62 and T64 | Draft evidence. #128 is merged as main `63d7e87`. Post-merge CI succeeded. Post-merge Infrastructure failed, so these rows are not verified on main. |
| T03 live rollout | Live flags stay off. Inputs and steps are in `docs/B09_F56_REGISTER.md`. |
| T14 staging, devices and mailbox | Inputs and steps are in `docs/B09_F56_REGISTER.md`. |

## Workload

`TestF83MixedLoad` ran on 27 December 2026 against synthetic PostgreSQL on this host, using main `4acfc1406a33a6147b0d11b3ae2f6e95bf08fd0e`. Fixture: 100 companies, 500 branches, 500 users, 100 concurrent users. Each of the 100 signed-in users made three rounds of journal write, journal list, trial balance, journal export and another company's trial balance. The mixed phase took 1.992 s. 1,500 requests, 0 errors, 300 journals. Database 17.5 MiB. Go system memory 216.1 MiB. Pool 20/20. Empty acquires 8,141. CPU 4. Loopback HTTP. No TLS, backup overlap or production latency budget. These numbers are not a production guarantee.

| Request | n | p50 | p95 | p99 |
|---|---:|---|---|---|
| Journal write | 300 | 94 ms | 861 ms | 900 ms |
| Journal list | 300 | 86 ms | 188 ms | 228 ms |
| Trial balance | 300 | 51 ms | 60 ms | 76 ms |
| Journal export | 300 | 77 ms | 134 ms | 141 ms |
| Foreign company | 300 | 88 ms | 163 ms | 193 ms |

## Suggested UAT steps

1. Do not merge #124. Main `63d7e87` post-merge CI succeeded. Infrastructure deploy scenarios failed. Staging, physical devices, mailbox and remaining F56 rows stay open.
2. On a synthetic company, confirm a sale cannot go below zero unless product, company and branch flags are all Yes, and billing hold runs first.
3. Confirm a new product starts with Allow Loose Sale No, and loose sale cannot be turned off while loose stock is open.
4. Confirm a closed group ledger refuses journal create, edit and approve, and a posted journal stays readable.
5. Confirm a delivery challan moves stock, a later linked invoice does not move it again, a second invoice cannot bill the same challan unit, and a godown transfer keeps the branch quantity.
6. Open receivable ageing on an earlier date and confirm a later receipt does not change that earlier balance.
7. Keep F95 on HOLD.
