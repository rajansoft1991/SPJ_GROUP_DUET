# Entry-gate follow-up

Current developer: CURSOR since 2026-12-26.

| Field | Record |
|---|---|
| Assignment | Rajan, 26 December 2026: prepare the next work and push it. After PR #96, leftover entry gates for company, branch and financial year. |
| Branch | `cursor-entry-gate-followup-9bfb`, from `main` at `4b10f04`. The slash form cannot be pushed while the remote branch `cursor` exists. |
| Branch choice | A new POS session, manufacturing order, payroll run or employee no longer takes the first allowed branch. The working branch, or the only allowed branch, is used. Otherwise the user chooses. |
| Year | The browser refuses a save with no year chosen for allocations, quotations, attendance and leave. POS session open, attendance mark and import, and leave create, approve and reject call `ledger.CheckOpen`. Attendance and leave dates stay inside the chosen year. |
| HSN | An invoice, bill, quotation or order line linked to an item refuses an HSN or SAC that does not match goods or a service. |
| Not changed | ACCESS_SCOPE and OPERATIONAL_SCOPE stay off. Six levels unchanged. Bank reconciliation is not locked by the working year. Supplier invoice date may still fall outside the bill year. No live data. |
| Checks | Local: `go test ./internal/tax ./internal/archcheck ./internal/hr ./internal/pos ./internal/sales`; `go test ./cmd/api -run 'TestEntryGateFollowUp|TestFinancialYears'`; frontend lint, typecheck, 601 tests. UI on 3017: POS asks for a branch; attendance and leave dates follow 2026-27 and 2025-26. API: POS and attendance with year 0809 return 409 `date_outside_working_year`. |
| Previous pushed full SHA | none |
