# Common T62 and T33

Current developer: Cursor, 27 December 2026.

| Field | Entry |
|---|---|
| Assignment | Rajan, 27 December 2026: one Common-only draft from main `b1b4cd30dab45c6d2a4eb34ddf983520eb586bea` after #127 merged. First T62 supplier IRN and e-way bill on Purchase Bill. Then T33 Card/Table on the necessary Common registers. Do not reopen numbering, reconciliation or CSV import. Petroleum stays on #126. |
| Branch | `cursor-common-t62-t33-9bfb`, from main `b1b4cd30dab45c6d2a4eb34ddf983520eb586bea`. |
| Previous pushed full SHA | `44d83642cc9842bd9551339c8a7468594b3a75c4` |
| Migrations | Common keeps `00104_supplier_irn_ewb.sql`. #126 `00104_fixed_pump.sql` was not edited. Duet's next version is `00105`. |
| Not changed | Six levels, Head Office, live settings, secrets, deploy. No merge. #126 untouched. Numbering, reconciliation and CSV import stay as merged. |

## Done

T62: a draft purchase bill records the supplier IRN and e-way bill, GET returns those values on that bill only, and reopen shows them. An older edit that omits those fields keeps the saved values and dates. Explicit empty input clears them. A number and its date must stay together. A live bill cannot reuse another live bill's IRN or e-way bill in the same company. The duplicate message names the other bill only when the user can see it. `TestT62SupplierIRNAndEWayBillParse` and `TestT62SupplierIRNEWayBill` cover this.

## Duet handoff

Do not edit #126 from this PR. After Common `00104` lands, Duet renumbers `00104_fixed_pump.sql` to `00105`. A demo database already at pump version 104: backup first; Common release refuses a mismatched `00104` checksum; Duet then applies missing `00103`, adds the supplier IRN columns, and records pump as `00105` without dropping pump tables.

T33: sales invoices, purchase bills, quotations and orders, credit and debit notes, and goods receipts offer Card and Table. Both views use the same URL filters and the same `data.items`. `register-view.test.tsx` and `register-view-coverage.test.ts` passed.

CI on `6e46a3a`: Backend `TestF47CompanyLocations` and Readiness `TestReadinessUpgradeFromPrecedingSchema` failed because goose split the `00104` Down `DO $$` block on the inner semicolon. The Down guard is now wrapped in StatementBegin/StatementEnd. `TestF47CompanyLocations`, `TestT62SupplierIRNEWayBill` and `TestReadinessUpgradeFromPrecedingSchema` passed after that.

## Next

Push the evidence-preserve and migration-coordination corrections on this draft. Rajan merges. Do not merge. #124 waits for that merge and post-merge CI.
