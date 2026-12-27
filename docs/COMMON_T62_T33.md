# Common T62 and T33 · 27 December 2026

Base: Common main `b1b4cd30dab45c6d2a4eb34ddf983520eb586bea` after #127 merged. Petroleum #126 stays on demo.

Numbering, reconciliation and CSV import stay as merged on that main. This batch does not reopen them.

## Fixes

| T-ID | Gap | Fix | Test |
|---|---|---|---|
| T62 | Purchase bills had no supplier IRN or e-way bill | Draft bill save stores the supplier IRN and e-way bill. GET and reopen return those values on that bill only. A second live bill cannot reuse them in the company | `TestT62SupplierIRNAndEWayBillParse`, `TestT62SupplierIRNEWayBill` |
| T33 | Necessary Common registers rendered tables only | Sales invoices, purchase bills, quotations and orders, credit and debit notes, and goods receipts offer Card and Table. Both views keep the same filters and records | `register-view.test.tsx`, `register-view-coverage.test.ts` |

Approved bills stay locked. Posted-bill edit is still refused.
