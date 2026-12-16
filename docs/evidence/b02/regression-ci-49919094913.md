<!-- Copied from the step summary of CI run 49919094913, job "Regression (F07)" (https://github.com/rajansoft1991/SPJ_GROUP_DUET/actions/runs/49919094913), on the pull-request merge commit of branch head 6ce11b7329f48f200d727edd78d4caf18f3f1603. The full test2json output is the run's "regression-results" artifact. -->

# F07 regression summary

- candidate: `72b198dfcbcedd3775fdcd911fcda80615d89ea7`
- baseline: `b0bbb3862084b7b5503113d5cbd46477f47ca247`
- previous: `b1378c6b073150ef918b2ed0b078b96309430993`
- older: `41ac3c54f49520d9f93af98bd2386a3a7d6d6d2d`
- go: `go1.27.4`
- postgres: `17.12 (Ubuntu 17.12-1.pgdg26.04+1)`
- date: `2026-12-16T22:18:45Z`

| Test | baseline-clean | baseline-upgrade | candidate-clean | candidate-upgrade | candidate-upgrade-older |
|---|---|---|---|---|---|
| TestDocs_CurrentDocumentsExistAndLinksResolve | PASS | PASS | PASS | PASS | PASS |
| TestPR01_HealthSignInSessionsAndCoreAPI | PASS | PASS | PASS | PASS | PASS |
| TestPR02_ReportTotalsFollowApprovedDocuments | PASS | PASS | PASS | PASS | PASS |
| TestPR03_OrdersReceiptsNotesAndDashboard | PASS | PASS | PASS | PASS | PASS |
| TestPR04_HistoricalPDFsAreNotCurrentRules | PASS | PASS | PASS | PASS | PASS |
| TestPR05_WeightedAverageCost | PASS | PASS | PASS | PASS | PASS |
| TestPR06_BranchReorderLevels | PASS | PASS | PASS | PASS | PASS |
| TestPR07_SixLevelTreeAndGroupLevels | PASS | PASS | PASS | PASS | PASS |
| TestPR08_HRAttendanceLeavePayroll | PASS | PASS | PASS | PASS | PASS |
| TestPR09_BOMProductionAndByProducts | PASS | PASS | PASS | PASS | PASS |
| TestPR10_CounterSaleReturnAndIGST | PASS | PASS | PASS | PASS | PASS |
| TestPR11_FIFOCost | PASS | PASS | PASS | PASS | PASS |
| TestPR12_SandboxEInvoiceAndEWayBill | PASS | PASS | PASS | PASS | PASS |
| TestPR14_OptionalMFA | PASS | PASS | PASS | PASS | PASS |
| TestPR16_InvoicePDFEmailAndImport | PASS | PASS | PASS | PASS | PASS |
| TestPR17_ImportCustomersSuppliersBills | PASS | PASS | PASS | PASS | PASS |
| TestPR18_TransfersInTransitItemImportIGST | PASS | PASS | PASS | PASS | PASS |
| TestPR19_FinanceJournalsBankTDSAndGST | PASS | PASS | PASS | PASS | PASS |
| TestPR21_ScopeApprovalLimitsOwnRecordsAndCost | PASS | PASS | PASS | PASS | PASS |
| TestPR22_SetupFirstCompanyOnEmptyDatabase | PASS | PASS | PASS | PASS | PASS |
| TestPR23_CounterSaleEInvoice | PASS | PASS | PASS | PASS | PASS |
| TestPR23_IndiaGSTRates | PASS | PASS | PASS | PASS | PASS |
| TestPR27_OwnDatabaseName | PASS | PASS | PASS | PASS | PASS |
| TestPR28_BackupCreateListDownloadDelete | PASS | PASS | PASS | PASS | PASS |
| TestPR29_CompanyWithoutHeadOfficeThenExplicitMapping | PASS | PASS | PASS | PASS | PASS |
| TestPR30_RecycleBinNoHardDeletes | PASS | PASS | PASS | PASS | PASS |
| TestPR32_ScopeModesBranchMappingAndTypeGrants | PASS | PASS | PASS | PASS | PASS |
| TestPR33_ExplicitHeadOfficeSafeguards | PASS | PASS | PASS | PASS | PASS |
| TestPR34_MasterRegister | PASS | PASS | PASS | PASS | PASS |
| TestPR35_UnitsWithHistoryAndConcurrentSaves | PASS | PASS | PASS | PASS | PASS |
| TestPR40_BadSettingsStopBeforeDatabase | PASS | PASS | PASS | PASS | PASS |
| TestUpgradeKeepsPreviousReleaseData | N/A | PASS | N/A | PASS | PASS |

## Counts

- baseline-clean: N/A 1, PASS 31
- baseline-upgrade: PASS 32
- candidate-clean: N/A 1, PASS 31
- candidate-upgrade: PASS 32
- candidate-upgrade-older: PASS 32

## Baseline to candidate changes

- none

## Not-applicable reasons

- TestUpgradeKeepsPreviousReleaseData: N/A: runs only on a database made by the previous release (upgrade mode)

## Observations

- OBSERVATION #33 REPRODUCED: a 149-letter Hindi reason (409 bytes) was refused as over 300 characters (422 validation)
- OBSERVATION #35 concurrent edit: statuses [200 409] (reproduced if both succeed silently)
- OBSERVATION #35 repeated create: statuses [201 422 422 422], rows 1 (reproduced if rows > 1)
- OBSERVATION POS-NUMBER REPRODUCED: counter sale <number> (17 characters) at a five-letter branch cannot be e-invoiced (422)

## Promotion blockers

- none
