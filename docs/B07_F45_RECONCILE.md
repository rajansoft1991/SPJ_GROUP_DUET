# F45 · Ledger, stock and party reconciliation

`TestF45LedgerStockReconcile` posts a synthetic pack: opening adjustment, purchase, CSV import, draft edit, approve, credit note, receipt, injected stock failure, draft delete and a refused close of the current year.

The current rounding rule in this build is `tax.MulDiv` halves away from zero, and a document total rounded to the nearest rupee. This pack reconciles to that rule. No new currency rounding policy was adopted. Historical exceptions stay. No bulk rewrite.

After the pack:

- the trial balance is balanced and not zero
- stock quantity matches `stock_moves`
- stock valuation matches the inventory account
- invoice outstanding matches receivables
- posted invoice subtotals less posted credit-note subtotals match `sales_goods`
- the injected stock failure leaves the signed baseline unchanged
- closing the current year is refused and leaves the signed baseline unchanged

D1–D4 are re-run by `TestF44ReasonBoundaries` and the frontend `masters` tests. The earlier release regression matrix is the CI `Regression (F07)` job.
