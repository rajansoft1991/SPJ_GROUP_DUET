# Approve inactive party

Current developer: CURSOR since 2026-12-26. Local draft. Do not push until Rajan says to push.

| Field | Record |
|---|---|
| Assignment | Rajan, 26 December 2026: keep the next work ready as a local draft. |
| Branch | `cursor-approve-party-9bfb`, rebased onto main at `f70dc7d` after PR #99 merged. |
| Rule | Approving a sales invoice, purchase bill, quotation, order, credit note, debit note, goods receipt, receipt or payment is refused when the customer or supplier is inactive. A credit or debit note, a goods receipt, a receipt and a payment also refuse create and edit for an inactive party. The draft stays a draft. A POS sale, POS return or new production order without a UUID request identity is refused and writes nothing. |
| Not changed | ACCESS_SCOPE and OPERATIONAL_SCOPE stay off. Six levels unchanged. No live data. Journals still accept a missing key. |
| Checks | `TestApproveRefusesInactiveParty`, `TestBranchGSTINTax`, `TestF41SalesApprovalAtomic`, `TestF41OtherPostingPathsAtomic`, `TestF43POSNumbersLive`, `TestF45LedgerStockReconcile`, `TestF51PostingPaths`, `TestManufacturingCostHidden` passed locally. |
| Previous pushed full SHA | none |
