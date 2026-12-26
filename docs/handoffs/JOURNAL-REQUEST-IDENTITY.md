# Journal and payment request identity

Current developer: CURSOR since 2026-12-26. Local draft only. Do not push until PR #100 is merged and Rajan asks.

| Field | Record |
|---|---|
| Assignment | Rajan, 26 December 2026: keep the next work as a local draft while PR #100 CI runs. |
| Branch | `cursor-journal-identity-9bfb` from `cursor-approve-party-9bfb` at `7876b18`. Not pushed. |
| Rule | A new journal, receipt or payment without a UUID `Idempotency-Key` is refused with 422 and writes nothing. The journal and payment forms already send that header. |
| Not changed | ACCESS_SCOPE and OPERATIONAL_SCOPE stay off. Six levels unchanged. No live data. |
| Checks | `TestJournalAndPaymentNeedRequestIdentity`, `TestApproveRefusesInactiveParty`, `TestF41OtherPostingPathsAtomic`, `TestF51PostingPaths`, `TestFinancialYears`, `TestF66StartedYears`, `TestF67BankAccess`, `TestF68CommonExpense`, `TestF69AllocationMethods`, `TestF70SafePolicies`, `TestF71toF75SafePolicies`, `TestF77FinanceWrites`, `TestF80JournalExport`, `TestF81RecoverableWrites`, `TestF82TwoInstances`, `TestF83MixedLoad`, `TestF38CompanyBranchLinks`, `TestF23ScopeModes`, `TestF24AccessSweep`, `TestF45LedgerStockReconcile` passed locally. Recovery and regression packages compiled. `TestContraVoucher` was not run: the shared test database is missing migration 79. |
| Previous pushed full SHA | none |
| Next | Keep this draft local until PR #100 is merged and Rajan says to push. |
