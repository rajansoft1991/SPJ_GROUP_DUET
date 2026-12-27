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

### Each workflow on the combined build (#121 with #122 head 1a0ddd6)

| Workflow | Status |
|---|---|
| Group ledger closed for a company or branch | Real-database API test passes (TestGroupLedgerPosting, TestGroupLedgerHoldContract, TestGroupLedgersNarrowing). Screen: frontend mock test only. |
| Consolidated report and protected CSV/XLSX | Real-database API test passes (TestConsolidatedReport: Not included, ageing as on the end date, 409 on changed filters, Download right, audit). Screen: frontend mock test only. |
| Product manufacturer and pack selection | Real-database API test passes (TestProductStockSettings). Picker screen: frontend mock test only. |
| Loose-pack opening | Cursor's real-database test (TestPackConversion). Duet screen: frontend mock test only. |
| Delivery challan (DC) | Cursor's real-database test (TestDeliveryChallanAndGodown). Duet screen: frontend mock test only. A second invoice against the same challan is not covered by Cursor's test yet; #121 is not merge-ready until #122 fixes DC duplicate billing. |
| Godown transfer (GT) and godown stock | Cursor's real-database test (TestDeliveryChallanAndGodown). Duet screens: frontend mock test only. |

### Still waiting on Cursor (named handoff)

- **DC duplicate billing.** A posted challan must not be billed twice; this is Cursor's fix on #122.
- **Manufacturer on a stock line.** The picker writes the chosen manufacturer and pack into the line description and fills the base quantity; keeping the manufacturer as its own field on a sale or transfer line needs a column in Cursor's posting schema.
