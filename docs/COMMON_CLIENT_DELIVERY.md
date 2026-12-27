# Common client delivery · 27 December 2026

Current developer: Cursor. Draft PR #128, branch `cursor-common-t62-t33-9bfb`. Started from `c8c5f8d47d9fdd6166eae7628240f53bd950be7d`.

This note classifies the open T01–T64 rows. Verified rows are reused. Only a concrete Common defect is changed. Petroleum #126 stays on demo. #124 stays the UAT evidence record until Rajan merges and post-merge CI passes.

## Code defects fixed in this batch

| Area | Defect | Fix | Proof |
|---|---|---|---|
| Stock | Godown shortage used an undated total and ignored the three Allow Negative Stock flags | Dated godown quantity; a sale may go below that godown only when product, company and branch each allow it | `TestClientDeliveryStockAndNotes` |
| Stock | Challan and invoice godown demand was checked line by line | Demand is grouped by item and godown; a challan-billed invoice line is not checked again | same test, challan path in code |
| Stock | A credit-note return did not restore the source godown | Return moves take the source invoice or bill godown | `TestClientDeliveryStockAndNotes` |
| Stock | A credit return from a challan-billed invoice looked only for a sales-invoice move, so godown, manufacturer, pack and cost missed the challan dispatch | Linked lines use the saved challan move; direct lines use the invoice move; the invoice still writes no second outflow | `TestChallanInvoiceCreditReturn` |
| Stock | Credit-note cancel checked branch quantity and maker/pack, and maker/pack ignored godown | Cancel groups the credited move by godown, manufacturer and pack, and refuses when that godown cannot cover the reversal on the note date | `TestChallanInvoiceCreditReturn` |
| Stock | Adjustment and received-transfer cancel did not check the named godown | Cancel refuses when the original inward godown no longer holds the quantity | `TestChallanInvoiceCreditReturn` |
| Stock | Inventory outward documents did not check godown quantity | Outward stock documents refuse a godown shortage | code path in `inventory/docs.go` |
| T64 | Value-only notes and returns were not one proved path with the godown controls | Return restores stock; a later price note leaves stock unchanged | `TestClientDeliveryStockAndNotes` |
| T10 | A company customer, supplier or item save that changed nothing still wrote Updated by and Updated at | A no-op save leaves the record and its attribution | `TestClientDeliveryStockAndNotes` |
| T50 | A later customer phone edit could be read as changing the posted invoice | The invoice keeps the saved customer phone | `TestClientDeliveryStockAndNotes` |
| T28 | Several Common registers ignored the shared row size | Invoices, bills, notes, receipts, inventory documents, POS, stock, ledger, e-invoice, e-way bill, production, customers, suppliers and items honour `pageSize` | `register-pagesize.test.ts`, invoice `pageSize=2` |
| T61 | The e-invoice and e-way bill cards hid the server reason when the document was not applicable | The card shows the reason, and a problem list names the field | `applicability.test.ts` |

T62 supplier evidence, the permission-safe duplicate message, date pairing and Common migration `00104_supplier_irn_ewb.sql` stay as already pushed. Duet's next migration remains `00105`.

## Reused proof, no new product

| ID | Class | Evidence |
|---|---|---|
| T03 | external | Scoped-access tests exist. Live `ACCESS_SCOPE` and `OPERATIONAL_SCOPE` stay off. |
| T04, T20, T56 | external / Keep | Group masters exist. Company customers, suppliers, items and accounts stay company-owned. MASTER-07 stays Keep. |
| T09 | proof | Document registers already show Updated by. Company master history is `TestT11CompanyMasterHistory`. |
| T12, T14, T63 | external | Staging, a real mailbox and physical devices are missing. |
| T18, T21, T22, T23, T37, T40, T49, T55, T57 | proof | Existing tests cover the built behaviour. No further Common defect was found in this batch. `TestUnitNoOpSaves`, `TestAvailabilityFollowsDependencies`, `TestPartyAccounts`, `TestPartyIdentity`, `TestF67BankAccess`, `TestF68CommonExpense`, `TestF69AllocationMethods`. |
| T24 | external | A39 owner crosswalk is still open. |
| T26, T27, T29, T31, T32, T33, T35 | proof | Period presets, All Dates, Card/Table, IST date-time and register export were already built. Date ranges stay on view lists. Master lookup and voucher entry do not take a register date range. |
| T60 | proof | `TestT60ClientFlowsReconcile` still matches stock, party ledger and trial balance. |
| Concurrent posting | proof | `TestNegativeStockFlags` |
| Billing and voucher switches | proof | `TestBillingHolds` and the existing category holds |
| Closed year | proof | `TestF66StartedYears` and the closed-year allocation check |

Negative stock on inventory documents, debit-note returns and godown transfers stays a hard shortage, matching the existing stock-out rule. Sales and counter sales use the three flags.

## External

- T03 live scope rollout
- T14 staging URL, physical devices, real test mailbox
- T24 A39
- T56 MASTER-07 Keep
- Duet migration handoff `00105`

T62, Card/Table and the master/register proof from the earlier #128 head stay reused. No schema change in this batch. Live flags, production and #126 were not touched.

External UAT still needs T03 live scope rollout, T14 staging, devices and mailbox, T24 A39, T56 MASTER-07 Keep, and the Duet `00105` handoff.
