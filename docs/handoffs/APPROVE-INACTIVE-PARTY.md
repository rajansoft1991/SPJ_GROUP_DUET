# Approve inactive party

Current developer: CURSOR since 2026-12-26. Rajan asked on 26 December 2026 to push this ready work.

| Field | Record |
|---|---|
| Assignment | Rajan, 26 December 2026: push the next ready PR. |
| Branch | `cursor-approve-party-9bfb` → `main`, from main at `f70dc7d` after PR #99 merged. |
| Rule | Approving a sales invoice, purchase bill, quotation, order, credit note, debit note, goods receipt, receipt or payment is refused when the customer or supplier is inactive. A credit or debit note, a goods receipt, a receipt and a payment also refuse create and edit for an inactive party. The draft stays a draft. A POS sale, POS return or new production order without a UUID request identity is refused and writes nothing. |
| Not changed | ACCESS_SCOPE and OPERATIONAL_SCOPE stay off. Six levels unchanged. No live data. Journals still accept a missing key. |
| Checks | `TestApproveRefusesInactiveParty`, `TestBranchGSTINTax`, `TestF41SalesApprovalAtomic`, `TestF41OtherPostingPathsAtomic`, `TestF43POSNumbersLive`, `TestF45LedgerStockReconcile`, `TestF51PostingPaths`, `TestManufacturingCostHidden` passed locally. |
| Previous pushed full SHA | none |
| Post-merge main CI | PR #99 main CI on `f70dc7d` was still running when this push was asked. Merge waits for that CI and this PR CI to be green. |
