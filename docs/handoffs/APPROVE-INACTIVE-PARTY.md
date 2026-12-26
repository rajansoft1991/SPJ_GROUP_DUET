# Approve inactive party

Current developer: CURSOR since 2026-12-26. Local draft. Do not push until Rajan says to push.

| Field | Record |
|---|---|
| Assignment | Rajan, 26 December 2026: keep the next work ready as a local draft. |
| Branch | `cursor-approve-party-9bfb`, from `cursor-branch-gstin-tax-9bfb` at `109188a`. |
| Rule | Approving a sales invoice, purchase bill, quotation, order, credit note, debit note, goods receipt, receipt or payment is refused when the customer or supplier is inactive. A credit or debit note, a goods receipt, a receipt and a payment also refuse create and edit for an inactive party. The draft stays a draft. |
| Not changed | ACCESS_SCOPE and OPERATIONAL_SCOPE stay off. Six levels unchanged. No live data. |
| Checks | `TestApproveRefusesInactiveParty`, `TestBranchGSTINTax`, `TestF41SalesApprovalAtomic`, `TestF45LedgerStockReconcile` passed locally. |
| Previous pushed full SHA | none |
