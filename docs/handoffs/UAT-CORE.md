# UAT core

Current developer: Cursor, 27 December 2026.

| Field | Entry |
|---|---|
| Assignment | Rajan, 27 December 2026: C2 core accounting, inventory, security and shared contracts. |
| Branch | `cursor-uat-core-9bfb`, from #119 after main `d1a7dc8`. |
| Previous pushed full SHA | `3910ed1c073f26bcd392df1e2a8d9c41dd25d2f9` |
| Migrations | Adds `00091` to `00096`. `00090` stays on main. Applied migrations unchanged. #121 must renumber its unapplied `00091`–`00095` to `00097`–`00101`. See `docs/DUET_UAT_CONTRACT.md`. |
| Not changed | Six levels, Head Office, live ACCESS_SCOPE and OPERATIONAL_SCOPE settings. No merge, deploy, or live data. |

## Done in this checkpoint

1. Purchase bills, purchase CSV import, purchase-bill approval and purchase-order conversion check Company and Branch All Billing. Product Stop Billing does not hold purchase intake.
2. Sales and counter sales may go below zero only when the group product, the company and the branch all allow it. Missing flags and unlinked items are No. New rows default to No. When the company and branch are both Yes, the mapped Type gets the D2 exemption row. An override needs the existing right and a reason, and the reason is audited. Transfers, write-offs, production, returns and receipt cancels cannot go below zero.
3. Company and branch switches for accounting vouchers, inventory vouchers and adjustment entries. New rows stay enabled. A company disable holds every branch. Turning a category off needs a reason and is audited. Independent journal, payment, transfer, receipt, production and adjustment create, edit and approve are held. A sales invoice still posts its own books and stock.
4. `GET /inventory/product-stock` is the read contract for Duet: inward, sale and transfer, one branch, as-of date, linked product and manufacturer, packed and loose split. Contract: `docs/PRODUCT_STOCK_API.md`.
5. Receivable and payable ageing accept an earlier as-on date from 1 January 2008. A later receipt does not change the earlier open balance. Allocation events are written on approve, later allocation and cancellation.
6. Party and employee photos or papers: JPEG, PNG or PDF, at most 100 KB, refused when the file is raw Aadhaar, download needs the current right and expires after 30 days.
7. Confirmed pack conversion classifies loose stock into packs or opens packs. Total quantity stays the same. The same request identity returns the saved conversion. Products that already existed keep Allow Loose Sale Yes. A new product starts at No. Turning it off needs zero loose stock in every company and branch, from every settings write. While it is off, a sales invoice or counter sale must be whole packs.
8. An intercompany pair stores one matching reference for two companies of the same group. Each company confirms its own document reference. The pair posts no stock, ledger, payment or bank movement. A retry returns the same pair.

## Checks

Synthetic PostgreSQL: `TestPurchaseBillingHold`, `TestBillingHolds`, `TestSalesOrderConvertBillingHold`, `TestNegativeStockD2`, `TestNegativeStockFlags`, `TestStockIntegrityDates`, `TestF24AccessSweep`, `TestVATBeforeGSTAndGSTFromJuly2017`, `TestVoucherCategories`, `TestProductStockContract`, `TestPackConversion`, `TestIntercompanyPair`, `TestReceivableAndPayableAgeing`, `TestAgeingAsOfIgnoresLaterReceipt`, `TestRefundDateNotBeforeSource`, `TestPartyAttachmentLimit`, `TestUpgradeFromMerged118` (ends at 96, negative flags stay No, voucher categories stay enabled), `TestF24AccessSweep` and `TestF24CR1Types` (ACCESS_SCOPE and OPERATIONAL_SCOPE off and enforce). Frontend `ageing.test.tsx` passed. `go test ./internal/attach` passed. Live ACCESS_SCOPE and OPERATIONAL_SCOPE settings were not changed. Backend on `353abe8` failed `TestRouteInventory` and `TestRepositoryBoundaries`; the route list and ownership file now include the new routes, packages and tables.

9. Journal and payment create, edit and approve refuse an account whose group ledger is closed for that company and branch, once `group_ledger_open` is installed. Posted entries and reports stay. `GET /inventory/godown-stock` returns the branch quantity, unassigned until a move names a godown. Party files stay on `identity_attachments`.

## Checks added

`TestPackConversion` (new product starts No), `TestProductStockContract` (godown stock), `TestUpgradeFromMerged118` (existing products keep loose sale Yes, new default No), `TestNegativeStockFlags`, `TestBillingHolds`, `TestRouteInventory`.

## Next

#121 renumbers to `00097`–`00101` and uses this contract. Combined install waits for that head. Do not merge.
