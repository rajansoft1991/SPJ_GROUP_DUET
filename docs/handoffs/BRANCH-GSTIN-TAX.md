# Branch GSTIN tax

Current developer: CURSOR since 2026-12-26.

| Field | Record |
|---|---|
| Assignment | Rajan, 26 December 2026: after PR #98, fix the next delivery gap and open a PR when main post-merge CI is green. |
| Branch | `cursor-branch-gstin-tax-9bfb`, from `main` at `0c71ece`. |
| Tax | A branch with its own GSTIN charges GST in that registration's state. Sales, purchase, orders, POS, GST returns, transfers, prints and e-way bills use the branch GSTIN before the company GSTIN. |
| Close | Year-end close lists draft quotations, sales orders and purchase orders dated in the year being closed. |
| Year gate | The browser asks for a financial year before saving sales orders, purchase orders and goods receipts. Item masters, bills of materials and leave types save without a year. Stock adjustments, transfers and production orders still need one. |
| Retry | POS sales, POS returns and new production orders use a UUID request identity. A missing or non-UUID identity blocks the save. |
| Allocation | A new common-expense allocation starts with no branch chosen. |
| Not changed | ACCESS_SCOPE and OPERATIONAL_SCOPE stay off. Six levels unchanged. Credit and debit notes still follow the source document date. No live data. |
| Checks | Local: `go test ./internal/tax ./internal/archcheck ./internal/einvoice`; `go test ./cmd/api -run 'TestBranchGSTINTax|TestVATBeforeGSTAndGSTFromJuly2017'`. Karnataka branch GSTIN with no address state charges CGST to a Karnataka customer and IGST to a Maharashtra customer. A draft quotation dated in 2022-23 is listed before close. An e-way bill from a Karnataka branch GSTIN uses state 29 even when the address says Maharashtra. |
| Previous pushed full SHA | none |
