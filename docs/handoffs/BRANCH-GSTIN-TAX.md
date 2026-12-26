# Branch GSTIN tax

Current developer: CURSOR since 2026-12-26.

| Field | Record |
|---|---|
| Assignment | Rajan, 26 December 2026: after PR #98, fix the next delivery gap and open a PR when main post-merge CI is green. |
| Branch | `cursor-branch-gstin-tax-9bfb`, from `main` at `0c71ece`. |
| Tax | A branch with its own GSTIN charges GST in that registration's state. Sales, purchase, orders, POS, GST returns, transfers and prints use the branch GSTIN before the company GSTIN. |
| Close | Year-end close lists draft quotations, sales orders and purchase orders dated in the year being closed. |
| Not changed | ACCESS_SCOPE and OPERATIONAL_SCOPE stay off. Six levels unchanged. Credit and debit notes still follow the source document date. No live data. |
| Checks | Local: `go test ./internal/tax ./internal/archcheck`; `go test ./cmd/api -run 'TestBranchGSTINTax|TestVATBeforeGSTAndGSTFromJuly2017'`. Karnataka branch GSTIN with no address state charges CGST to a Karnataka customer and IGST to a Maharashtra customer. A draft quotation dated in 2022-23 is listed before close. |
| Previous pushed full SHA | none |
