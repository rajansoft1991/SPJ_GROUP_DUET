# F56 · T01–T64 Common map

Recorded 28 December 2026. Source: Rajan's redacted T01–T64 extract. Old M/P/E/B/C marks are not current verdicts. Old C/D task names are reference only. Owner of every row is Cursor.

Main under test is `63d7e878129150d768add37577a760b877c147a4`, schema 104, after #128 merged. Post-merge CI on that SHA succeeded. Infrastructure deploy, failure and rollback failed: Docker Hub returned 502 while pulling `golang:1.27-alpine`, then later scenarios failed from that broken state. Production deploy was refused and skipped. T33, T61, T62 and T64 stay **draft evidence** until a later Infrastructure run on that same SHA succeeds. Remaining Common gaps were checked on this #124 branch after merging that main. Synthetic data only. This map does not close F56. UAT and production stay on HOLD.

Verdicts: **verified** (on main), **draft evidence** (proved on this #124 branch or on #128, not yet verified on main), **gap**, **blocked**, **not applicable**.

| ID | Topic | Verdict | Source | Owner |
|---|---|---|---|---|
| T01 | B04 closure | verified | B04 F18–F23 are on main. Combined regression reused from main `4acfc14` CI. `docs/handoffs/B04.md`. | Cursor |
| T02 | Main protection | verified | Live ruleset `30409262` read 27 December 2026: deletion and force-push blocked; pull request required; Backend and Frontend required. `docs/CONTINUITY.md` F02 record. Older handoff lines that still say PENDING are stale. | Cursor |
| T03 | G1 scoped access | gap | `TestF49G1Access`, `TestF23ScopeModes` and `TestF55ScopeRehearsal` passed on this #124 branch after the main merge. Live `ACCESS_SCOPE` and `OPERATIONAL_SCOPE` stay off. Production rollout is not done. | Cursor |
| T04 | Master administration | draft evidence | Proof on this branch: `TestMasterPrivateFieldsAndExport`. Admin sees employee salary; a synthetic HR viewer sees the employee without salary; item export without Download is 403; a company grant cannot create a group unit. MASTER-07 stays Keep. Not verified on main. | Cursor |
| T05 | Password change | verified | `TestF54SignInRevocation` passed: password change keeps this device and ends the others. Local synthetic API only. | Cursor |
| T06 | Forgot password | verified | Local mail catcher on this host: known and unknown emails both 202; reset mail arrived for the synthetic cashier. This is local-catcher evidence, not mailbox UAT. | Cursor |
| T07 | Reset link | verified | Same catcher: first reset 200, reuse 400 `invalid_token`. `TestF54SignInRevocation` covers expiry and redaction. | Cursor |
| T08 | Revocation | verified | `TestF54SignInRevocation` passed: stale tab, 8-hour limit, idle sign-out, two-instance revoke. | Cursor |
| T09 | Created/updated attribution | draft evidence | Fix on this branch: customer, supplier, item and account lists return `createdBy` / `updatedBy`. A never-edited customer shows the creator and Created time. `TestF56CommonGaps`. Browser: `f56-3020-2-customer-UICU1-created-IST.png`. Not verified on main. | Cursor |
| T10 | No-op edits | draft evidence | Fix on this branch: account and BOM no-op saves leave `updatedAt` unchanged. Supplier and item no-op already existed and are now proved. `TestF56CommonGaps`, `TestClientDeliveryStockAndNotes`. Not verified on main. | Cursor |
| T11 | Audit versions | verified | On main `b1b4cd3`, `TestT11CompanyMasterHistory` passed: company item, customer and supplier history shows before and after, and GSTIN is masked. | Cursor |
| T12 | Files and photo security | gap | Local proof: `TestPartyAttachmentLimit`, `TestPartyContactsAddressesFiles`, and `TestPartyAttachmentDownloadExpiry` (authorised download, cross-party 404, expired 410). External staging drill is not done. | Cursor |
| T13 | Aadhaar | verified | Collection off. Upload named Aadhaar refused. Migration `00094` and attach checks. | Cursor |
| T14 | Foundation acceptance | blocked | Final evidence pack needs approved staging, a real mailbox and physical devices. Inputs and steps are below. | Cursor |
| T15 | D3 transfer/EWB numbering | verified | On main `b1b4cd3`, `TestD3TransferNumbers` passed: a four-character branch issues the approved 16-character transfer series. | Cursor |
| T16 | POS number | verified | On main `b1b4cd3`, `TestF43POSNumberLengths` and `TestF43POSNumbersLive` passed: a four-character branch issues the approved 16-character POS series. | Cursor |
| T17 | Unit duplicate submits | verified | Master writes take `Idempotency-Key`. Party create without a key is refused. Request-replay contract kept. | Cursor |
| T18 | Hindi length | draft evidence | Fix on this branch: item name, attachment file name, e-invoice and e-way remarks, and intercompany reference count characters, not bytes. A 41-character Hindi item name saves; 121 characters are refused. `TestF56CommonGaps`. Not verified on main. | Cursor |
| T19 | Group Masters Dashboard | verified | `TestF57GroupMasters` and `TestF58SharedIdentity`: group dashboard with no company chosen; one unit across two companies and years. | Cursor |
| T20 | Universal identity | draft evidence | Proof only: `TestF58SharedIdentity` passed. Company facts stay local. MASTER-07 conversion stays T56 Keep and is not built. Not verified on main. | Cursor |
| T21 | Duplicate and aliases | draft evidence | `TestF59DuplicateAndLockedCode` and `TestPartyIdentity`: same PAN refused; names not merged. Party alias review is built on #124: `TestF56PartyAliasReview` covers roles, duplicates, audit and company scope. `docs/F56_ALIAS_TAX_SNAPSHOT.md`. | Cursor |
| T22 | Used master protection | draft evidence | Fix on this branch: a used HSN, department or designation cannot go to the recycle bin, including an HSN used only in another company of the group, and a department renamed while employees still hold the old name. Unused entries recycle and restore. `TestUsedReferenceMastersStay`, `TestAvailabilityFollowsDependencies`. Not verified on main. | Cursor |
| T23 | Recycle Bin | draft evidence | Fix on this branch: restoring a deleted draft invoice dated in a closed year is refused with 409. Unused reference restore stays. `TestF56CommonGaps`. Not verified on main. | Cursor |
| T24 | A39 forms, lists and fields | blocked | Existing routes, screens and fields are mapped below from #128. The owner A39 crosswalk is still open. | Cursor |
| T25 | Date validation | verified | `TestF61ListDates`, `TestF61PartyListDates`. Document dates before 2008 refused. Closed year stays locked. | Cursor |
| T26 | Date/time formatting | draft evidence | Fix on this branch: screen and print date-times use Asia/Kolkata and the IST label. Reference catalogues no longer show `DD/MM/YYYY HH:mm:ss`. `f27-audit-time.test.ts`, `refcat.test.tsx`. Browser: `i3020-1-departments-ist.png`. Not verified on main. | Cursor |
| T27 | Empty values | draft evidence | Proof only: item export keeps a service on-hand empty and a zero sale price as 0. `TestF56CommonGaps`. Not verified on main. | Cursor |
| T28 | Rows/pagination | draft evidence | Fix on this branch: employees and bills of materials take the shared page size, including All and Custom. `register-pagesize.test.ts`, `TestF56CommonGaps`. Not verified on main. | Cursor |
| T29 | Searches/filters | draft evidence | Proof only: customer list keeps search, status and list dates. Invoice lookup does not take the register date range. Card/Table switch keeps filters (`register-view.test.tsx`). Not verified on main. | Cursor |
| T30 | Quarter/FY date reset | verified | `dateReset` and POS sales **Reset dates**. Browser smoke on local main. Filters stay separate. | Cursor |
| T31 | Twelve presets | verified | `list-dates.test.ts`: twelve choices, default Current Quarter. POS sales dropdown showed the presets. Report defaults unchanged. | Cursor |
| T32 | All Dates | verified | `list-dates.test.ts`: All Dates clears only from/to. | Cursor |
| T33 | Card/Table | draft evidence | On #128, sales invoices, purchase bills, quotations and orders, credit and debit notes, and goods receipts offer Card and Table. `register-view.test.tsx`, `register-view-coverage.test.ts`. Browser: `t33-invoices-2-card.png`, `t33-bills-2-card.png`. Not verified on main. | Cursor |
| T34 | Audit history display | verified | On main `b1b4cd3`, company item, customer and supplier screens show history. `TestT11CompanyMasterHistory` and `master-history.test.tsx` passed. | Cursor |
| T35 | CSV/XLSX/Print/PDF | verified | On main `b1b4cd3`, `TestT35RegisterExport` passed: invoice, bill and goods-receipt registers export CSV and XLSX. Print is on those registers. PDF is not claimed. | Cursor |
| T36 | Horizontal/vertical import | verified | On main `b1b4cd3`, `TestT36HorizontalImportRejectsPartial` passed: horizontal and vertical files share preview and commit, and a bad horizontal file saves nothing. | Cursor |
| T37 | Labels/names/Caps Lock | draft evidence | Proof only: customer name `Synthetic customer` is stored as entered. Codes stay upper case. `TestF56CommonGaps`. Not verified on main. | Cursor |
| T38 | Code normalization | verified | CODE-LOCK-01: org codes locked after creation. Leading zeros kept on voucher preflight (`TestPreflightRewrite`). | Cursor |
| T39 | Email/websites | verified | `TestPartyContactsAddressesFiles`: email local part kept, domain lowered; website host lowered, path kept. | Cursor |
| T40 | Reference/tax lists | draft evidence | `TestReferenceCatalogues` and `TestF56CommonGaps`. Dated GST and TDS references (MASTER-03) are built on #124: `TestF56DatedTaxReferences` with synthetic rates. Opening rates and open tax policy need owner or accountant approval (`docs/F56_ALIAS_TAX_SNAPSHOT.md`). | Cursor |
| T41 | Address tree | verified | `TestPartyContactsAddressesFiles`: country to village chain; district of another state refused. | Cursor |
| T42 | Village/panchayat | verified | Group village editor; unique under the block; used village cannot be recycled. | Cursor |
| T43 | Address/website fields | verified | Party address and website are distinct optional fields. | Cursor |
| T44 | PAN | verified | `TestPartyIdentity`: one party per PAN; GSTIN must carry that PAN. Portal status is a separate check field. | Cursor |
| T45 | GSTIN | verified | `TestPartyGSTHistoryAndApproval` and `TestPartyRegistrationEffectiveDay`. `TestEDocumentSavedGSTIN` keeps the saved GSTIN. | Cursor |
| T46 | TAN | verified | `TestPartyContactsAddressesFiles`: bad TAN refused; stored TAN upper case. | Cursor |
| T47 | Verification status | verified | Format check is separate from an evidenced PAN check. Outside provider stays inactive until source and date are given. | Cursor |
| T48 | Mobile/WhatsApp | verified | Indian mobile 10 digits starting 6–9. WhatsApp separate. Other country needs its country code. | Cursor |
| T49 | Party identity and roles | draft evidence | Proof only: `TestPartyAccounts` and `TestPartyIdentity` passed. Same PAN is refused; names are not merged; a pending party takes no accounts. Party alias review stays T21. Not verified on main. | Cursor |
| T50 | Multiple contacts/addresses | draft evidence | `TestPartyContactsAddressesFiles` and `TestF56CommonGaps`. `TestF56PartySnapshots` and `TestF56BackdatedPartySnapshots` on #124: Common documents and conversions keep saved party contacts and addresses in detail, print and export. `docs/F56_ALIAS_TAX_SNAPSHOT.md`. | Cursor |
| T51 | Extra contact toggle | verified | Hidden mobile2 survived an edit that did not send it. | Cursor |
| T52 | Photo/doc each ≤100 KB | verified | Oversize refused. JPEG accepted. UI states 100 KB and no Aadhaar. | Cursor |
| T53 | G7 separate locations | verified | `TestF47CompanyLocations` passed. Two companies at one address stay two records. | Cursor |
| T54 | Item/Service, UOM, pack | verified | On main `b1b4cd3`, `TestMakerPackStock`, `TestMakerPackKeepsOtherBuckets` and `TestPackConversion` passed. Bill lines can pick manufacturer and pack. | Cursor |
| T55 | Shared ledger and bank | draft evidence | Proof on this branch: bank Owner is Company common or one branch (`f56-3020-3b-bank-1110-owner.png`). Group ledgers screen loads. `TestF67BankAccess`, `TestF68CommonExpense`, `TestF69AllocationMethods`, `TestGroupLedgerPosting` passed, including company-common expense allocation and reconciliation. Not verified on main. | Cursor |
| T56 | MASTER-07 matching | blocked | Owner decision: MASTER-07 Keep. No dry-run conversion and no live migration. In-scope company and group master workflows stay separate from that Keep. | Cursor |
| T57 | Department and designation | draft evidence | Fix on this branch: Departments and Designations catalogues load, keep Other names, and the employee form suggests Clerk and Accounts. Browser: `f56-3020-4b-departments.png`, `i3020-1-departments-ist.png`, `f56-3020-7a-employees-rows.png`. F19 assignment snapshots are not built and are not claimed. Not verified on main. | Cursor |
| T58 | Payables as of date | verified | `TestReceivableAndPayableAgeing` and `TestAgeingAsOfIgnoresLaterReceipt` passed. | Cursor |
| T59 | Receivables and ageing | verified | Same ageing tests: buckets, advances, later receipt ignored on an earlier date. | Cursor |
| T60 | Reports reconcile to ledger | verified | On main `b1b4cd3`, `TestT60ClientFlowsReconcile` passed: opening, purchase to payment, sale to receipt and returns match stock, party ledger and trial balance. Common UAT sign-off stays HOLD. | Cursor |
| T61 | E-doc applicability | draft evidence | On #128, approved invoice and e-way panels show the server reason and field when not applicable. `applicability.test.ts`. Not verified on main. | Cursor |
| T62 | Supplier IRN/EWB evidence | draft evidence | On #128, draft purchase bills store supplier IRN and e-way bill. `TestT62SupplierIRNEWayBill`, migration `00104_supplier_irn_ewb.sql`. Browser: `t62-2-draft-detail.png`. Not verified on main. | Cursor |
| T63 | DC/GT, dispatch/receipt | verified | `TestDeliveryChallanAndGodown` passed on main. Screens exist. Physical-device proof is blocked. #128 adds draft reversal proof in `TestChallanInvoiceCreditReturn`; that proof is not verified on main. | Cursor |
| T64 | Credit/debit notes | draft evidence | On #128, a return restores the source godown, a value-only note leaves stock unchanged, and cancel after the return is consumed is refused. `TestClientDeliveryStockAndNotes`, `TestChallanInvoiceCreditReturn`. Not verified on main. | Cursor |

## Counts

Before this gap batch: verified on main 37 · draft evidence 4 · gap 20 · blocked 3.

After this gap batch, #128 post-merge Infrastructure failed, so T33, T61, T62 and T64 stay draft evidence: verified on main 37 · draft evidence 19 · gap 5 · blocked 3 · not applicable 0.

After T21, T40 and T50 were built on #124: verified on main 37 · draft evidence 22 · gap 2 · blocked 3 · not applicable 0.

Draft evidence is T04, T09, T10, T18, T20, T21, T22, T23, T26, T27, T28, T29, T37, T40, T49, T50, T55, T57 on this #124 branch, and T33, T61, T62, T64 from #128. Remaining gaps: T03, T12. Blocked: T14, T24, T56.

Draft evidence is not a main verdict.

## After #127 merged

Recorded 27 December 2026 on main `b1b4cd30dab45c6d2a4eb34ddf983520eb586bea`. Post-merge CI succeeded: https://github.com/rajansoft1991/SPJ_GROUP_DUET/actions/runs/52127829535. Infrastructure succeeded: https://github.com/rajansoft1991/SPJ_GROUP_DUET/actions/runs/52127829588.

#127 closed T15, T16, T60, T36, T35, T11 and T34. Those tests were re-run on this main and passed.

Evidence checked on this #124 branch after the main merge. Draft evidence is not a main verdict:

| ID | What passed | What is still open |
|---|---|---|
| T03 | `TestF49G1Access`, `TestF23ScopeModes`, `TestF55ScopeRehearsal` | Live `ACCESS_SCOPE` and `OPERATIONAL_SCOPE` stay off. |
| T04 | `TestMasterPrivateFieldsAndExport` on this branch | MASTER-07 stays Keep. |
| T09 | Customer, supplier, item and account lists show creator or last editor | Not verified on main. |
| T10 | Account and BOM no-op saves on this branch | Not verified on main. |
| T18 | Hindi character limits on this branch | Not verified on main. |
| T20 | `TestF58SharedIdentity` | Company facts stay local. MASTER-07 conversion is not built. |
| T21 | `TestF59DuplicateAndLockedCode`, `TestPartyIdentity`, `TestF56PartyAliasReview` | Not verified on main. |
| T22 | `TestUsedReferenceMastersStay` on this branch | Not verified on main. |
| T23 | Closed-year restore refused on this branch | Not verified on main. |
| T26 | Screen times labelled IST on this branch | Not verified on main. |
| T27 | Item export keeps empty and zero distinct | Not verified on main. |
| T28 | Employees Rows includes All and Custom | Not verified on main. |
| T29 | Customer list keeps search, status and list dates | Not verified on main. |
| T37 | Names are stored as entered | Not verified on main. |
| T40 | Group reference lists exist; posted GST stays; `TestF56DatedTaxReferences` | Not verified on main. Opening rates need owner or accountant approval. |
| T49 | `TestPartyAccounts` on this branch | Not verified on main. |
| T50 | `TestPartyContactsAddressesFiles`; `TestF56PartySnapshots` | Not verified on main. |
| T55 | Bank Owner UI and allocation tests on this branch | Not verified on main. |
| T57 | Department and designation catalogues and employee suggestions | F19 assignment snapshots are not built. |

External blockers: T03 live rollout; T12 and T14 staging, device and mailbox HOLD; T24 A39; T56 MASTER-07 Keep; T63 physical-device proof.

Verified rows from the map above are reused.

## Draft evidence on #128

Head `2cb51a322049ba62492f2a4f3792efc26b3ecf8a`. All 12 checks passed on that head. CI: https://github.com/rajansoft1991/SPJ_GROUP_DUET/actions/runs/52144020183. Infrastructure: https://github.com/rajansoft1991/SPJ_GROUP_DUET/actions/runs/52144020227.

| Check | Link |
|---|---|
| Backend | https://github.com/rajansoft1991/SPJ_GROUP_DUET/actions/runs/52144020183/job/161239330475 |
| Frontend | https://github.com/rajansoft1991/SPJ_GROUP_DUET/actions/runs/52144020183/job/161239330675 |
| Regression (F07) | https://github.com/rajansoft1991/SPJ_GROUP_DUET/actions/runs/52144020183/job/161239330257 |
| Readiness (F11) | https://github.com/rajansoft1991/SPJ_GROUP_DUET/actions/runs/52144020183/job/161239330537 |
| Release command (F09) | https://github.com/rajansoft1991/SPJ_GROUP_DUET/actions/runs/52144020183/job/161239330702 |
| Release rehearsal (F34) | https://github.com/rajansoft1991/SPJ_GROUP_DUET/actions/runs/52144020183/job/161239330682 |
| Recovery drill, source (F08) | https://github.com/rajansoft1991/SPJ_GROUP_DUET/actions/runs/52144020183/job/161239330499 |
| Recovery drill, restore (F08) | https://github.com/rajansoft1991/SPJ_GROUP_DUET/actions/runs/52144020183/job/161240112191 |
| Database roles (F10) | https://github.com/rajansoft1991/SPJ_GROUP_DUET/actions/runs/52144020183/job/161239330778 |
| Compose image verification (F30) | https://github.com/rajansoft1991/SPJ_GROUP_DUET/actions/runs/52144020183/job/161239330520 |
| Shell and compose checks | https://github.com/rajansoft1991/SPJ_GROUP_DUET/actions/runs/52144020227/job/161239330170 |
| Deploy, failure and rollback scenarios | https://github.com/rajansoft1991/SPJ_GROUP_DUET/actions/runs/52144020227/job/161242827032 |

| Proof | Tested scope |
|---|---|
| `TestChallanInvoiceCreditReturn` | Direct sale; challan to invoice with no second outflow; partial credit return from the challan move; idempotent retry; value-only note; cancel while the source godown holds the return; cancel refused after that return is consumed; debit return after the bill godown is emptied; adjustment cancel after a godown move. Branch, godown, maker/pack and ledger reconcile. |
| `TestClientDeliveryStockAndNotes` | Godown transfer, challan invoice, value-only credit note, billing hold, invoice page size, customer no-op, invoice phone snapshot. |
| `TestT60ClientFlowsReconcile` | Earlier client flows: stock, ledger and outstanding. Reused. |
| `TestNegativeStockFlags`, `TestMakerPackStock`, `TestManufacturerPackChallanToInvoice`, `TestBillingHolds`, `TestF66StartedYears` | Negative-stock flags, maker/pack stock, challan to invoice, billing holds, started years. Reused. |
| `TestT62SupplierIRNEWayBill` | Supplier IRN and e-way bill save, omit, clear, date pair, duplicate. |
| `register-view.test.tsx`, `register-view-coverage.test.ts` | Card and Table on the five necessary registers. |
| `register-pagesize.test.ts` | Page size on the listed Common registers. |
| `applicability.test.ts` | E-invoice and e-way panels show the server reason and field. |
| Browser | `t33-invoices-1-table.png`, `t33-invoices-2-card.png`, `t33-bills-2-card.png`, `t62-1-new-bill-form-filled.png`, `t62-2-draft-detail.png`, `t33-t62-purchase-bill-card-and-irn.webm`. Local emulation, not a physical device. |

## #128 post-merge Infrastructure

Recorded 28 December 2026 on main `63d7e878129150d768add37577a760b877c147a4`. Post-merge CI succeeded: https://github.com/rajansoft1991/SPJ_GROUP_DUET/actions/runs/52216688386. Infrastructure failed: https://github.com/rajansoft1991/SPJ_GROUP_DUET/actions/runs/52216688295. The first failed scenario was `B migrated, then failed its checks` after Docker Hub returned 502 for `golang:1.27-alpine`. Later scenarios then failed from that state. Production deploy was refused and skipped. T33, T61, T62 and T64 stay draft evidence.

## Remaining Common gap batch

Recorded 28 December 2026 on this #124 branch after merging main `63d7e87`. Before: 20 gaps. After: 5 gaps. Fixes: T09, T10, T18, T22, T23, T26, T28, T57. Proof-only closures: T04, T20, T27, T29, T37, T49, T55. Still gap: T03 live rollout; T12 staging drill; T21 party alias review; T40 dated tax lists; T50 group-party contact snapshots on every document.

`TestF56CommonGaps`, `TestUsedReferenceMastersStay` and `TestMasterPrivateFieldsAndExport` cover the new fixes and role checks. Reused: `TestClientDeliveryStockAndNotes`, `TestT60ClientFlowsReconcile`, `TestF49G1Access`, `TestF23ScopeModes`, `TestF55ScopeRehearsal`, `TestF67BankAccess`, `TestF68CommonExpense`, `TestF69AllocationMethods`, `TestPartyAccounts`, `TestPartyIdentity`.

## T21, T40 and T50 batch

Recorded 28 December 2026 on this #124 branch from checkpoint `52f40a1`. Details are in `docs/F56_ALIAS_TAX_SNAPSHOT.md`. Exact final-head CI is recorded in the #124 description.

| ID | Verdict | Evidence | Still open |
|---|---|---|---|
| T21 | draft evidence | `TestF56PartyAliasReview`; `f56-remaining.test.tsx`; browser: propose, approve, reject, history and alias search. | Verification on main. |
| T40 | draft evidence | `TestF56DatedTaxReferences`; `taxref` unit tests; browser: dated HSN and TDS references, overlap refusal, form defaults. | Verification on main. Opening rates and open tax policy need owner or accountant approval. |
| T50 | draft evidence | `TestF56PartySnapshots`; `TestF56BackdatedPartySnapshots`; browser: saved contacts on invoice detail and print after a master change. | Verification on main. |
| T03 | gap | `TestF49G1Access`, `TestF23ScopeModes`, `TestF55ScopeRehearsal`. | Approved rollout of `ACCESS_SCOPE` and `OPERATIONAL_SCOPE`. |
| T12 | gap | `TestPartyAttachmentLimit`, `TestPartyContactsAddressesFiles`, `TestPartyAttachmentDownloadExpiry`. | Approved staging drill. |
| T14 | blocked | Final evidence pack not assembled. | Approved staging, a real mailbox and physical devices. |
| T24 | blocked | A39 routes, screens and fields mapped. | Owner A39 crosswalk. |
| T56 | blocked | Owner decision: MASTER-07 Keep. | No conversion or migration. |

Infrastructure: main `63d7e87` stays failed (https://github.com/rajansoft1991/SPJ_GROUP_DUET/actions/runs/52216688295) and was not rerun. The new migrations start the branch-only Infrastructure run on #124; its result is recorded separately in the #124 description.

## Remaining code or proof gaps

T03, T12. Both need approved rollout or staging.

## External UAT

T03 live rollout, T12 and T14 staging, physical devices and mailbox, T24 A39 owner crosswalk, T56 MASTER-07 Keep, T63 physical device. These stay HOLD. Do not implement MASTER-07 conversion. Do not mark external proof as done.

## T24 A39 map

Source on #128: `frontend/src/lib/menu.ts`, `docs/NAVIGATION_COVERAGE.md`, `docs/API_ROUTES.md`. Dashboard plus 72 menu destinations. 16 new-entry routes. 595 API routes under `/api/v1`. 21 routes are in the contract.

Screens: quotations, sales orders, invoices, delivery challans, credit notes, e-invoices, e-way bills, customers; purchase orders, goods receipts, bills, debit notes, suppliers; items, godowns, transfers, adjustments, packs, godown transfers, godown stock, ledger; BOMs, production; POS sales, returns, sessions; journals, day book, accounts, cost centres, years, payments, TDS, bank, closing; employees, attendance, leave; payroll runs, payslips, rules; sales, purchase, ageing, inventory, finance, GST and consolidated reports; group masters; group organisation; company settings, branches, users, roles, audit, recycle bin, backups.

New-entry routes: `sales/invoices/new`, `purchase/bills/new`, `finance/payments/new`, `finance/journals/new`, `inventory/transfers/new`, `inventory/adjustments/new`, `sales/credit-notes/new`, `purchase/debit-notes/new`, `pos/sales/new`, `sales/quotations/new`, `sales/orders/new`, `purchase/orders/new`, `purchase/receipts/new`.

API areas: auth 8, sales 75, purchase 57, inventory 46, finance 55, masters 98, admin 69, reports 17, POS 15, manufacturing 16, HR 23, payroll 15, group 71.

Invoice fields: customer, place of supply, reference, branch, line of business, invoice date, due date, line item, manufacturer, pack, HSN, quantity, unit, rate, discount, tax rate, notes.

Bill fields: supplier, supplier invoice number and date, supplier IRN, IRN date, supplier e-way bill, e-way bill date, branch, line of business, bill date, due date, place of supply, reference, line item, manufacturer, pack, HSN, quantity, unit, rate, discount, tax rate, notes.

Customer fields: code, name, GSTIN, state, billing address, city, PIN, email, phone, credit days.

Unresolved: the original A39 workbook row, the list date field, year meaning, private-field questions, and a field inventory of every remaining form. Those stay with the owner. This map does not invent them.

## T56 Keep and in-scope masters

MASTER-07 Keep means no dry-run conversion and no live migration of company customers, suppliers, items, accounts or BOMs to group ownership. That decision is unchanged.

In-scope master workflow is separate: company customer, supplier, item, account and BOM screens; group units, product groups, manufacturers, packing sizes, products, parties and ledgers; T11 history; T62 supplier IRN on the bill. Those workflows are not a MASTER-07 conversion.

## T03 live rollout inputs

Inputs: a restored copy of live data, `scripts/operational-scope-review.sql`, the F22 dry-run report, Rajan's word to switch, and a restart. Defaults stay off. This session does not change live flags.

Steps: run the impact report read-only; fix branch mapping and grants on screens; run the report again; on staging start with `ACCESS_SCOPE=enforce` and `OPERATIONAL_SCOPE=enforce`; run `TestF23ScopeModes` and `TestF49G1Access`; switch live only on Rajan's word; watch 422 `branch_not_ready`, `type_not_at_branch` and 403 `access_review`; abort by restarting with both flags off.

## T14 staging, devices and mailbox inputs

Inputs: an authorised staging host, a physical phone and tablet, and a mailbox that can receive the test message. None of these is available in this session.

Steps: deploy the merged main SHA to staging; open the same invoice, bill and register flows on the phone and tablet; send one mailbox message and confirm receipt; record the device, browser and message id. Until those inputs exist, T14 stays blocked.

## Limits

Local mail catcher and local browser emulation are evidence for this host only. They are not mailbox UAT or physical-device UAT. Approved staging, a real test mailbox and physical devices are missing. Production was not used.
