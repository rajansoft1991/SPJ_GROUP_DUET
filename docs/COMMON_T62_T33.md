# Common T62 and T33 · 27 December 2026

Base: Common main `b1b4cd30dab45c6d2a4eb34ddf983520eb586bea` after #127 merged. Petroleum #126 stays on demo.

Numbering, reconciliation and CSV import stay as merged on that main. This batch does not reopen them.

## Fixes

| T-ID | Gap | Fix | Test |
|---|---|---|---|
| T62 | Purchase bills had no supplier IRN or e-way bill | Draft bill save stores the supplier IRN and e-way bill. GET and reopen return those values on that bill only. An older edit that omits those fields keeps the saved values and dates. An explicit empty value clears them. A number and its date must stay together. A second live bill cannot reuse them in the company. The duplicate message names the other bill only when the user can see it | `TestT62SupplierIRNAndEWayBillParse`, `TestT62SupplierIRNEWayBill` |
| T33 | Necessary Common registers rendered tables only | Sales invoices, purchase bills, quotations and orders, credit and debit notes, and goods receipts offer Card and Table. Both views keep the same filters and records | `register-view.test.tsx`, `register-view-coverage.test.ts` |

Approved bills stay locked. Posted-bill edit is still refused.

## Migration 00104

Common main is at `00103_maker_pack_stock.sql`. This PR keeps Common `00104` as `00104_supplier_irn_ewb.sql`.

#126 on `duet-d3` already uses `00104_fixed_pump.sql` and has no `00103`. That branch was not edited.

Duet's next available version after Common `00104` is `00105`. A demo database that already applied pump as version 104 must not run Common `00104` on top. Take a backup. Common refuses the upgrade when the recorded `00104` file is not `00104_supplier_irn_ewb.sql`. Duet then applies missing `00103`, applies Common supplier IRN columns, and records the pump migration as `00105` without dropping pump tables.
