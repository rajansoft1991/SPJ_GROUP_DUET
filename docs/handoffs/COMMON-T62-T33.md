# Common T62 and T33

Current developer: Cursor, 27 December 2026.

| Field | Entry |
|---|---|
| Assignment | Rajan, 27 December 2026: one Common-only draft from main `b1b4cd30dab45c6d2a4eb34ddf983520eb586bea` after #127 merged. First T62 supplier IRN and e-way bill on Purchase Bill. Then T33 Card/Table on the necessary Common registers. Do not reopen numbering, reconciliation or CSV import. Petroleum stays on #126. |
| Branch | `cursor/common-t62-t33-9bfb`, from main `b1b4cd30dab45c6d2a4eb34ddf983520eb586bea`. |
| Previous pushed full SHA | none |
| Migrations | `00104_supplier_irn_ewb.sql` adds supplier IRN and e-way bill columns on `purchase_bills`. |
| Not changed | Six levels, Head Office, live settings, secrets, deploy. No merge. #126 untouched. Numbering, reconciliation and CSV import stay as merged. |

## Done

T62: a draft purchase bill records the supplier IRN and e-way bill, GET returns those values on that bill only, and reopen shows them. A live bill cannot reuse another live bill's IRN or e-way bill in the same company. `TestT62SupplierIRNAndEWayBillParse` and `TestT62SupplierIRNEWayBill` passed.

T33: sales invoices, purchase bills, quotations and orders, credit and debit notes, and goods receipts offer Card and Table. Both views use the same URL filters and the same `data.items`. `register-view.test.tsx` and `register-view-coverage.test.ts` passed.

## Next

Push this draft after main `b1b4cd3` post-merge CI and Infrastructure succeed. Rajan merges. Do not merge.
