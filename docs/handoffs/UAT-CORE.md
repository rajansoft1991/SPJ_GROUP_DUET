# UAT core

Current developer: Cursor, 27 December 2026.

| Field | Entry |
|---|---|
| Assignment | Rajan, 27 December 2026: C2 core accounting, inventory, security and shared contracts. |
| Branch | `cursor-uat-core-9bfb`, from #119 after main `d1a7dc8`. |
| Previous pushed full SHA | `4c6f154eb3af8922ae1c9b12a6dd98fce6fe2e2e`. |
| Migrations | Adds `00091` to `00097`. `00090` stays on main. Applied migrations unchanged. #121 `c236042` now has Cursor `00097` and Duet `00098`–`00102`. Its `00097` is the earlier file without `challan_cost`. See `docs/DUET_UAT_CONTRACT.md`. |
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

Synthetic PostgreSQL: `TestPurchaseBillingHold`, `TestBillingHolds`, `TestSalesOrderConvertBillingHold`, `TestNegativeStockD2`, `TestNegativeStockFlags`, `TestStockIntegrityDates`, `TestF24AccessSweep`, `TestVATBeforeGSTAndGSTFromJuly2017`, `TestVoucherCategories`, `TestProductStockContract`, `TestPackConversion`, `TestIntercompanyPair`, `TestReceivableAndPayableAgeing`, `TestAgeingAsOfIgnoresLaterReceipt`, `TestRefundDateNotBeforeSource`, `TestPartyAttachmentLimit`, `TestUpgradeFromMerged118` (ends at 97, negative flags stay No, voucher categories stay enabled, existing products keep loose sale Yes), `TestDeliveryChallanAndGodown`, `TestGroupLedgerHoldContract`, `TestF24AccessSweep` and `TestF24CR1Types` (ACCESS_SCOPE and OPERATIONAL_SCOPE off and enforce). Frontend `ageing.test.tsx` passed. `go test ./internal/attach` passed. Live ACCESS_SCOPE and OPERATIONAL_SCOPE settings were not changed. Backend on `353abe8` failed `TestRouteInventory` and `TestRepositoryBoundaries`; the route list and ownership file now include the new routes, packages and tables.

9. Journal and payment create, edit and approve refuse an account whose group ledger is closed for that company and branch, once `group_ledger_open` is installed. Posted entries and reports stay. Party files stay on `identity_attachments`.
10. A delivery challan (`DC`) moves stock on approval. Create and approve check billing hold first, then stock. A later invoice linked to it does not move stock again. Invoice approval locks the challan and adds quantity already billed to the quantity on this invoice. Duplicate lines and concurrent approvals cannot bill more than the challan line (`challan_overbilled`). Partial bills store a share of the challan cost; the last quantity takes the remainder so full billing matches the original challan cost and Goods Delivered returns to zero. Cancel reverses that stored share. A godown transfer (`GT`) moves quantity between two godowns of one branch. Approval sums demand by source godown and item, including repeated lines, and locks those items so two transfers cannot both take the last quantity. Refused until godown masters exist. List and get return the lines Duet screens need. Existing `ST` and `TI` prefixes stay.
11. Opening a group ledger no longer skips the rest of the chart. `ensureChart` always calls `EnsureChart`.

## Checks added

`TestPackConversion` (new product starts No), `TestProductStockContract` (godown stock), `TestUpgradeFromMerged118` (schema 97, existing products keep loose sale Yes, new default No), `TestNegativeStockFlags`, `TestBillingHolds`, `TestDeliveryChallanAndGodown`, `TestChallanBillOnce` (duplicate lines and concurrent approvals refused; approved invoice and cancel match stock, receivable and cost), `TestChallanPartialCost` (two half bills of a 60.01 unit total COGS 60.01 and Goods Delivered 0; cancel and rebill keep that cost), `TestGodownTransferDemand` (two lines of one item refused; concurrent transfers allow only one), `TestChallanCancelRestoresGodown` (cancel returns quantity and cost to the source godown; unassigned stays unassigned; invoice and adjustment cancel use the same reversal), `TestGroupLedgerHoldContract` (create, edit and approve refused with `ledger_closed`; posted journal stays readable), `TestRouteInventory`, readiness upgrade from the preceding schema.

## Next

A cancellation copies the original move's `godown_id` onto the reversal, so quantity and cost return to the godown the goods left. An original with no godown stays unassigned.

#121 is `c236042821bcaf6f5614bdc717784c1883c12ac1`. It keeps Cursor `00097_delivery_godown.sql` and Duet `00098`–`00102`. That `00097` is the earlier file without `challan_cost`. Combined clean install and upgrade belong on #124 after this head is pushed. Do not merge.
