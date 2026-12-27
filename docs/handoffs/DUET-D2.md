# DUET-D2: Universal Masters, Product and common business

| Field | Value |
|---|---|
| Current developer | Claude Duet (COMMON-00 thread). |
| Assignment | Rajan, 26 December 2026 23:40 IST, COMMON-00 thread: final UAT assignment, part D2. Its defaults are the design decisions. |
| Base | `d1a7dc8` (main with #118 and #120), main `5763128` (with Cursor's #119) and Cursor's #122 (`3910ed1`) merged in. #121 therefore lands after #122, or carries it. |
| Branch | `duet-d2` |
| Migration reservation | `00098` to `00102`, after Cursor's `00090` (main) and `00091` to `00097` (#122). None was applied anywhere before the renumbering. |
| Cursor ownership kept | Backend posting, transaction-time stock, authorisation, tax and numbering, shared migrations and engine contracts, CI and deploy. #119 is merged, so 00091 onward now follow it on main. One #119 test (`TestUpgradeFromMerged118`) now accepts a schema of at least 90, since later migrations follow. |
| Shared files changed | `backend/cmd/api/router.go` (one route), `docs/API_ROUTES.md` (generated), `frontend/src/lib/menu.ts` (one report entry), `frontend/src/lib/navigation.test.ts` (that entry). |

## Slices

| Slice | Scope | Status |
|---|---|---|
| D2.1 | Operational views 01, 02, 03, 06, 08, 09 and 10 Consolidated | Built |
| D2.2 | Catalogue completeness and common ledger narrowing | Catalogues (migration 00098) and group ledgers with company and branch narrowing (migration 00102); the posting check reads group_ledger_open through the ledger contract |
| D2.3 | Party addresses, geography, contacts, identity validation, attachments | Built (migration 00099) |
| D2.4 | Product settings, manufacturers and packs, negative stock, Stop Billing and loose sale screens | Settings built (migration 00100); outward picker, manufacturer and pack choice and loose-pack opening built on Cursor's product-stock and pack-conversion contracts |
| D2.5 | Godown and bin, cost centre, DC and GT, bank reconciliation, registers and reports, common sample journey | Sample journey test and godown/bin and cost centre masters built (migration 00101); DC, GT and godown stock screens built on Cursor's #122 routes (00097) |
| D2.6 | Form and View List standards (T09–T11, T24–T38) | Master lists: Date Reset (financial year, then quarter), no future custom end date; shared pager row sizes 5-500, All (pages of 500), Custom on orders, journals and payments; masters lists take up to 500. Other registers, XLSX/print and the field catalogue remain |
| D2.7 | Evidence, CI, handoff | On a fresh synthetic database after merging main 5763128: full API suite (308 s), internal/db, readiness, archcheck, go vet pass; frontend 55 files, 636 tests, tsc and eslint clean. CI on the PR |

## D2.1 Operational views

- The selector offers nine ways of choosing (01 to 09). Group, category, sub-category, location and module steps only narrow the companies, branches and types `/me` returned; every way ends in the same Company, Branch and Type ids as 05. A branch reached only through a category or type grant still needs an access review in every view.
- 06 Company Business Wise: Company, then a Type with at least one eligible branch, then only branches mapping that Type.
- 08 Location Wise: each company-owned location (G7) names its own company; two companies at one address stay two rows; no company-level row.
- 09 Module Wise: the company's enabled modules (`company_enabled_modules`); a disabled module is not offered.
- `GET /me/navigation` returns, for the companies `/me` returns, their enabled modules and each visible branch's location. A branch-limited user sees only that branch.
- 10 Consolidated (Reports › Consolidated report): several companies, chosen branches and lines of business. Each company is read through its own report API with the user's rights there; a refused report shows as not included and is not counted. Receivable and payable are not split by line of business, so they are left out when a line-of-business filter is on. CSV cells are inert text. No entry or approval from here.

| Check | Result |
|---|---|
| `frontend/src/lib/context-views.test.ts` (7) | Pass: all views reach the 05 ids; category only narrows; 06 branches map the type; 08 names each company and has no company level; 08 and 09 never offer what `/me` did not; access-review branch blocked in every view; going back clears later steps. |
| `frontend/src/components/reports/consolidated.test.tsx` (3) | Pass: own-company APIs only; refusal left out of the total; a chosen branch is asked through that branch; inert CSV cells. |
| Existing selector and navigation tests | Pass (621 frontend tests). |
| `TestNavigationFacts` | Pass: admin sees both companies and both branch locations; disabled module not offered; branch-limited user sees one company and one branch; signed out 401. |

## Rajan's review of 27 December 2026 (four gaps on fad5535), corrected on this PR

| Gap | What changed | Proof |
|---|---|---|
| 1. Cursor #122 integration | #122 merged in; Duet migrations renumbered 00098–00102. One contract each: negative stock (Cursor's product, company and branch switches; Duet columns and admin routes removed), loose sale (Cursor's `/loose-sale` and loose-stock check; the Duet `/stock-rules` route replaced by `/manufacturer-required`, which accepts only that field and so cannot bypass it), party attachments (Cursor's identity attachments; Duet table and routes removed). New products start with Allow Loose Sale = No; existing products keep theirs. A product with no pack size is not held by the loose-sale rule, since it has no packs to keep whole (one line in `internal/stock/loose.go`). | TestProductStockSettings, TestProductStockContract, TestPackConversion, TestNegativeStockFlags, TestPartyContactsAddressesFiles, TestPartyAttachmentLimit |
| 2. Group ledger posting | Database posting check on `journal_lines` insert and on posting a draft: a group ledger closed for the line's company or branch is refused (409 `ledger_closed` in finance); a cancel's reversal is never held; nothing posted earlier changes. A common ledger gets its own account in every company of the group when created, and in a company created later. | TestGroupLedgerPosting, TestGroupLedgersNarrowing |
| 3. Consolidated report | `GET /g/{group}/reports/consolidated` reads each company with the user's rights there; refused, out-of-right branch or not-split figures are "Not included", never 0; receivable and payable as on the end date through the historical ageing; CSV (and XLSX) on the server from the same snapshot and key, Download needed, audited in each company. | TestConsolidatedReport, consolidated.test.tsx |
| 4. Remaining D2 | Rows All apart from 500 (one page, up to 10,000, with a note beyond); XLSX for every CSV export (`?format=xlsx`); CSV, XLSX and Print on order, journal and payment registers; `docs/FIELD_CATALOGUE.md`; outward picker on sales invoices and transfers, manufacturer and pack selection, and the Open or count packs screen, all on Cursor's product-stock and pack-conversion contracts. | pager.test.tsx, xlsx tests, stock-picker.test.tsx, TestConsolidatedReport (XLSX) |

### Rajan's two corrections of 27 December 2026 (08:53 IST)

| Correction | What changed | Proof |
|---|---|---|
| 1. Create Invoice from a posted DC | Each posted challan has Create Invoice. `GET /sales/delivery-challans/{id}/billable` (read only) gives every line's quantity, billed (posted invoices), in drafts and remaining. The invoice form opens with the challan's branch, customer and remaining lines, each with `challanLineNo` and the line's godown; such lines keep their item, and no line can be added. The invoice read now returns `challanId` and each line's `challanLineNo` and `godownId`, so a reopened draft saves them again. Cursor's #122 posting check refuses a second bill of the same quantity (`challan_overbilled`). | TestChallanCreateInvoice (real API: link kept on save, reopen and save again; linked invoice moves no stock; overbilling and billing again refused), invoice-challan.test.tsx |
| 2. Picker: manufacturer, item and pack | `GET /pick-options/{item}` gives the product's approved manufacturers and their packs (each in the item's unit, only when exact), whether a manufacturer is required, and the units a quantity may be typed in with their exact factor (UM-02 dimension, PM-03 product units). Outward pickers list stock and the negative-stock exemption (Cursor's product-stock read); inward lists every item, zero stock included. A line takes `manufacturerId` and `packId`, stored on sales invoice, purchase bill and stock document lines (migration 00100) and returned on reopen. A wrong or unapproved pair is refused on save (422 `lines.N.manufacturerId`) and by a database guard; Manufacturer Required is checked on save and again on approval (409 `line_manufacturer`), so a draft made from an order is not posted without one. 500 g typed in grams is 0.5 kg; a quantity that does not fit 3 decimals is refused, never rounded. | TestLineManufacturerPack (real API), stock-picker.test.tsx |

| 3. DC and GT keep manufacturer and pack (09:51 IST) | Delivery challan and godown transfer lines take `manufacturerId` and `packId`, return them on reopen, and are checked on save and approval like other lines (Manufacturer Required included). Billable lines and Create Invoice carry the challan line's pair to the invoice line. Old lines stay empty. | TestManufacturerPackChallanToInvoice (real API: picker pair saved and reopened on GT and DC, required and wrong pairs refused, invoice carries the same ids when sent or left empty, another pair refused, save after reopen keeps them, linked invoice moves no stock, old lines stay empty), godown.test.tsx, invoice-challan.test.tsx |

| 4. Older posted challan, now Manufacturer Required (10:46 IST) | A challan line saved without a manufacturer stays as it is. The invoice line from it takes the approved manufacturer and pack that the user with invoice Create or Edit right chooses on the invoice (the form shows the choice on such lines); the same rule refuses a missing, unapproved or foreign pair, and the choice is audited (`sales.challan_line_manufacturer_chosen`). A challan line that has its pair still forces the same pair. | TestOldChallanChooseManufacturer (real API: missing, unapproved and foreign pair refused; chosen pair saved, changed after reopen, approved; no second stock move; old challan line unchanged; audit row; billing again refused with `challan_overbilled`), invoice-challan.test.tsx |

| 5a. Dispatched pair later inactive (10:49 IST) | A challan dispatched with a manufacturer and pack is billed with that pair even after the pack or the approval is made inactive (`d24_sales_line_problem`); a new dispatch still needs an active approval. | TestDispatchedPairInactiveLater |
| 5b. Choice on an existing draft line | Sales invoice and purchase bill lines (existing or made from an order) show a manufacturer and pack choice in place; the order or challan link, item, quantity, rate and godown are sent back unchanged. | TestOrderDraftChooseManufacturer (SO to invoice and PO to bill: approval asks for the manufacturer, the draft takes it in place, order link kept, approved), invoice-challan.test.tsx |
| 5c. Picker from real stock | `GET /pick-stock?branch=&asOf=` gives the catalogue's approvals and, apart from them, the branch's stock by item, manufacturer and pack from Cursor's stock moves (`d24_maker_stock`: each move joined to its own document line, as the stock engine joins for cost; reversals net out; stock whose lines name no manufacturer is shown as not named). Outward offers only manufacturers and packs with stock, all approved ones where the item may go below zero, and all approved ones where the only stock is not named (the user names it). Manufacturer first and item first both work; a single valid manufacturer or pack is taken at once. Inward lists every item and approved manufacturer. Posting still checks stock by item, as Cursor's engine does. | TestPickerStockByManufacturer (two manufacturers, different pack stock, not-named stock, an approved pack with no stock not shown, a sale and a challan moving only their own balance, totals equal to Cursor's branch stock), stock-picker.test.tsx |

### Line manufacturer and pack contract (for Cursor's confirmation)

- Columns, nullable, in Duet's unapplied `00100`: `manufacturer_id` (manufacturers) and `packing_size_id` (packing sizes) on `sales_invoice_lines`, `purchase_bill_lines`, `stock_doc_lines`, `delivery_challan_lines` and `godown_transfer_lines` (the last two are Cursor's `00097` tables, now on main). Old lines stay NULL: nothing fills them by guess.
- Rule: `d24_line_maker_problem(item, manufacturer, pack)`. A pack needs its manufacturer; a manufacturer needs an item linked to a product and an active approval of that manufacturer (and pack) for the product; Manufacturer Required needs a manufacturer.
- Writes: each save path sets the columns after the line insert, as Cursor's challan and godown columns are set. Approval of a sales invoice, purchase bill, stock document, delivery challan or godown transfer refuses a line the rule refuses. An invoice line that bills a challan line carries that line's pair: sent empty, it is filled from the challan line; sent different, it is refused (422). Where the challan line has none, the invoice line takes the user's approved choice; the challan line is never changed. No stock quantity, cost or posting reads the columns, so a linked invoice still moves no stock.
- Not yet: order conversion copies none (the draft then needs the manufacturer before approval).

### Each workflow on the combined build (#121 with #122 head f61b6f1)

| Workflow | Status |
|---|---|
| Group ledger closed for a company or branch | Real-database API test passes (TestGroupLedgerPosting, TestGroupLedgerHoldContract, TestGroupLedgersNarrowing). Screen: frontend mock test only. |
| Consolidated report and protected CSV/XLSX | Real-database API test passes (TestConsolidatedReport). Screen: frontend mock test only. |
| Product manufacturer, item and pack selection | Real-database API test passes (TestLineManufacturerPack, TestProductStockSettings). Picker screen: frontend mock test only. |
| Loose-pack opening | Cursor's real-database test (TestPackConversion). Duet screen: frontend mock test only. |
| Delivery challan and Create Invoice | Real-database API tests pass (Cursor's TestDeliveryChallanAndGodown, TestChallanBillOnce, TestChallanPartialCost, TestChallanCancelRestoresGodown; Duet's TestChallanCreateInvoice). Screens: frontend mock test only. |
| Godown transfer (GT) and godown stock | Cursor's real-database tests (TestDeliveryChallanAndGodown, TestGodownTransferDemand). Duet screens: frontend mock test only. |

### Still waiting on Cursor (named handoff)

- **Line manufacturer and pack contract** above: Cursor to confirm, or name a change, before #121 merges.
