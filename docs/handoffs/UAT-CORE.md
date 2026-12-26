# UAT core

Current developer: Cursor, 27 December 2026.

| Field | Entry |
|---|---|
| Assignment | Rajan, 27 December 2026: C2 core accounting, inventory, security and shared contracts. |
| Branch | `cursor-uat-core-9bfb`, from #119 after main `d1a7dc8`. |
| Previous pushed full SHA | none |
| Migrations | Adds `00091_negative_stock_flags.sql` and `00092_voucher_categories.sql`. `00090` stays on #119. Applied migrations unchanged. |
| Not changed | Six levels, Head Office, live ACCESS_SCOPE and OPERATIONAL_SCOPE settings. No merge, deploy, or live data. |

## Done in this checkpoint

1. Purchase bills, purchase CSV import, purchase-bill approval and purchase-order conversion check Company and Branch All Billing. Product Stop Billing does not hold purchase intake.
2. Sales and counter sales may go below zero only when the group product, the company and the branch all allow it. Missing flags and unlinked items are No. New rows default to No. When the company and branch are both Yes, the mapped Type gets the D2 exemption row. An override needs the existing right and a reason, and the reason is audited. Transfers, write-offs, production, returns and receipt cancels cannot go below zero.
3. Company and branch switches for accounting vouchers, inventory vouchers and adjustment entries. New rows stay enabled. A company disable holds every branch. Turning a category off needs a reason and is audited. Independent journal, payment, transfer, receipt, production and adjustment create, edit and approve are held. A sales invoice still posts its own books and stock.

## Checks

Synthetic PostgreSQL: `TestPurchaseBillingHold`, `TestBillingHolds`, `TestSalesOrderConvertBillingHold`, `TestNegativeStockD2`, `TestNegativeStockFlags`, `TestStockIntegrityDates`, `TestF24AccessSweep`, `TestVATBeforeGSTAndGSTFromJuly2017`, `TestVoucherCategories`, `TestUpgradeFromMerged118` (ends at 92, negative flags stay No, voucher categories stay enabled).

## Next

Category switches, product-stock contract, FY and numbering gaps, then C3 evidence. Do not merge.
