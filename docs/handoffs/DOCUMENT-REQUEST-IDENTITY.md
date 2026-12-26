# Document request identity

Current developer: CURSOR since 2026-12-26. Rajan asked on 26 December 2026 to push a new PR.

| Field | Record |
|---|---|
| Assignment | Rajan, 26 December 2026: push a new PR. One PR at a time. |
| Branch | `cursor-doc-identity-9bfb` from main at `669e34c`. |
| Rule | A new sales invoice, purchase bill, quotation, sales order, purchase order, credit note, debit note, goods receipt, stock adjustment or stock transfer without a UUID `Idempotency-Key` is refused with 422 and writes nothing. The forms already send that header. Convert and receipt-to-bill stay as they are. |
| Not changed | ACCESS_SCOPE and OPERATIONAL_SCOPE stay off. Six levels unchanged. No live data. |
| Checks | `TestDocumentsNeedRequestIdentity`, `TestApproveRefusesInactiveParty`, `TestF41OtherPostingPathsAtomic`, `TestF51PostingPaths` and `TestF45LedgerStockReconcile` passed locally. Regression, recovery and masters test packages compiled. |
| Previous pushed full SHA | none |
| Next | Merge waits for this PR CI to be green. Later local drafts stay unpushed until this PR is merged and Rajan asks to push the next. |
