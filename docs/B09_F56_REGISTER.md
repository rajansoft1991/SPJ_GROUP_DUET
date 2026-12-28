# F56 · T01–T64 Common map

Recorded 28 December 2026. Source: Rajan's redacted T01–T64 extract. Old M/P/E/B/C marks are not current verdicts. Old C/D task names are reference only. Owner of every row is Cursor.

Main under test is `63d7e878129150d768add37577a760b877c147a4`, schema 104, after #128 merged. Post-merge CI on that SHA succeeded. Infrastructure deploy, failure and rollback was still running when this map was written, so T33, T61, T62 and T64 stay **draft evidence** until that Infrastructure run succeeds. Remaining Common gaps were checked on this #124 branch after merging that main. Synthetic data only. This map does not close F56. UAT and production stay on HOLD.

Verdicts: **verified** (on main), **draft evidence** (proved on this #124 branch or on #128, not yet verified on main), **gap**, **blocked**, **not applicable**.

| ID | Topic | Verdict | Source | Owner |
|---|---|---|---|---|
| T01 | B04 closure | verified | B04 F18–F23 are on main. Combined regression reused from main `4acfc14` CI. `docs/handoffs/B04.md`. | Cursor |
| T02 | Main protection | verified | Live ruleset `30409262` read 27 December 2026: deletion and force-push blocked; pull request required; Backend and Frontend required. `docs/CONTINUITY.md` F02 record. Older handoff lines that still say PENDING are stale. | Cursor |
| T03 | G1 scoped access | gap | `TestF49G1Access`, `TestF23ScopeModes` and `TestF55ScopeRehearsal` passed on this #124 branch after the main merge. Live `ACCESS_SCOPE` and `OPERATIONAL_SCOPE` stay off. Production rollout is not done. | Cursor |
| T04 | Master administration | gap | Group master rights exist. Company customers, suppliers, items and accounts stay company-owned. Employee salary stays hidden without payroll view. Propose, export and the full private-field split are not proved on every master. MASTER-07 stays Keep. | Cursor |
| T05 | Password change | verified | `TestF54SignInRevocation` passed: password change keeps this device and ends the others. Local synthetic API only. | Cursor |
| T06 | Forgot password | verified | Local mail catcher on this host: known and unknown emails both 202; reset mail arrived for the synthetic cashier. This is local-catcher evidence, not mailbox UAT. | Cursor |
| T07 | Reset link | verified | Same catcher: first reset 200, reuse 400 `invalid_token`. `TestF54SignInRevocation` covers expiry and redaction. | Cursor |
| T08 | Revocation | verified | `TestF54SignInRevocation` passed: stale tab, 8-hour limit, idle sign-out, two-instance revoke. | Cursor |
| T09 | Created/updated attribution | draft evidence | Fix on this branch: customer, supplier, item and account lists return `createdBy` / `updatedBy`. New customer has empty Updated By/At. `TestF56CommonGaps`. Not verified on main. | Cursor |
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
| T21 | Duplicate and aliases | gap | `TestF59DuplicateAndLockedCode` and `TestPartyIdentity` passed: same PAN refused; names not merged. Reference catalogues keep aliases. Party alias review UI is still incomplete. A rename or alias must not merge parties. | Cursor |
| T22 | Used master protection | gap | `TestAvailabilityFollowsDependencies` passed. Used village cannot go to the recycle bin. A group-wide dependency check for every master is not proved. | Cursor |
| T23 | Recycle Bin | draft evidence | Fix on this branch: restoring a deleted draft invoice dated in a closed year is refused with 409. Unused reference restore stays. `TestF56CommonGaps`. Not verified on main. | Cursor |
| T24 | A39 forms, lists and fields | blocked | Existing routes, screens and fields are mapped below from #128. The owner A39 crosswalk is still open. | Cursor |
| T25 | Date validation | verified | `TestF61ListDates`, `TestF61PartyListDates`. Document dates before 2008 refused. Closed year stays locked. | Cursor |
| T26 | Date/time formatting | draft evidence | Fix on this branch: `formatDateTime` and master history use Asia/Kolkata. `f27-audit-time.test.ts`. Not verified on main. | Cursor |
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
| T40 | Reference/tax lists | gap | `TestReferenceCatalogues` passed. Posted invoice keeps GST 18 after the item rate changes to 12 (`TestF56CommonGaps`). Dated GST and TDS lists are MASTER-03 and are not built. | Cursor |
| T41 | Address tree | verified | `TestPartyContactsAddressesFiles`: country to village chain; district of another state refused. | Cursor |
| T42 | Village/panchayat | verified | Group village editor; unique under the block; used village cannot be recycled. | Cursor |
| T43 | Address/website fields | verified | Party address and website are distinct optional fields. | Cursor |
| T44 | PAN | verified | `TestPartyIdentity`: one party per PAN; GSTIN must carry that PAN. Portal status is a separate check field. | Cursor |
| T45 | GSTIN | verified | `TestPartyGSTHistoryAndApproval` and `TestPartyRegistrationEffectiveDay`. `TestEDocumentSavedGSTIN` keeps the saved GSTIN. | Cursor |
| T46 | TAN | verified | `TestPartyContactsAddressesFiles`: bad TAN refused; stored TAN upper case. | Cursor |
| T47 | Verification status | verified | Format check is separate from an evidenced PAN check. Outside provider stays inactive until source and date are given. | Cursor |
| T48 | Mobile/WhatsApp | verified | Indian mobile 10 digits starting 6–9. WhatsApp separate. Other country needs its country code. | Cursor |
| T49 | Party identity and roles | gap | `TestPartyAccounts` passed. Full steward operations across every role are not proved. | Cursor |
| T50 | Multiple contacts/addresses | gap | `TestPartyContactsAddressesFiles` passed. Posted invoice keeps the saved customer address after a later customer edit (`TestF56CommonGaps`). Group-party contact snapshots on every document are not proved. | Cursor |
| T51 | Extra contact toggle | verified | Hidden mobile2 survived an edit that did not send it. | Cursor |
| T52 | Photo/doc each ≤100 KB | verified | Oversize refused. JPEG accepted. UI states 100 KB and no Aadhaar. | Cursor |
| T53 | G7 separate locations | verified | `TestF47CompanyLocations` passed. Two companies at one address stay two records. | Cursor |
| T54 | Item/Service, UOM, pack | verified | On main `b1b4cd3`, `TestMakerPackStock`, `TestMakerPackKeepsOtherBuckets` and `TestPackConversion` passed. Bill lines can pick manufacturer and pack. | Cursor |
| T55 | Shared ledger and bank | gap | `TestF67BankAccess`, `TestF68CommonExpense`, `TestF69AllocationMethods`, `TestGroupLedgersNarrowing` and `TestGroupLedgerPosting` passed on this branch. Full definition menus stay partial. | Cursor |
| T56 | MASTER-07 matching | blocked | Owner decision: MASTER-07 Keep. No dry-run conversion and no live migration. In-scope company and group master workflows stay separate from that Keep. | Cursor |
| T57 | Department and designation | gap | Fix on this branch: employee form suggests department and designation names from saved employees and the group catalogues, and keeps free text. F19 assignment snapshots are not built. | Cursor |
| T58 | Payables as of date | verified | `TestReceivableAndPayableAgeing` and `TestAgeingAsOfIgnoresLaterReceipt` passed. | Cursor |
| T59 | Receivables and ageing | verified | Same ageing tests: buckets, advances, later receipt ignored on an earlier date. | Cursor |
| T60 | Reports reconcile to ledger | verified | On main `b1b4cd3`, `TestT60ClientFlowsReconcile` passed: opening, purchase to payment, sale to receipt and returns match stock, party ledger and trial balance. Common UAT sign-off stays HOLD. | Cursor |
| T61 | E-doc applicability | draft evidence | On #128, approved invoice and e-way panels show the server reason and field when not applicable. `applicability.test.ts`. Not verified on main. | Cursor |
| T62 | Supplier IRN/EWB evidence | draft evidence | On #128, draft purchase bills store supplier IRN and e-way bill. `TestT62SupplierIRNEWayBill`, migration `00104_supplier_irn_ewb.sql`. Browser: `t62-2-draft-detail.png`. Not verified on main. | Cursor |
| T63 | DC/GT, dispatch/receipt | verified | `TestDeliveryChallanAndGodown` passed on main. Screens exist. Physical-device proof is blocked. #128 adds draft reversal proof in `TestChallanInvoiceCreditReturn`; that proof is not verified on main. | Cursor |
| T64 | Credit/debit notes | draft evidence | On #128, a return restores the source godown, a value-only note leaves stock unchanged, and cancel after the return is consumed is refused. `TestClientDeliveryStockAndNotes`, `TestChallanInvoiceCreditReturn`. Not verified on main. | Cursor |

## Counts

Before this gap batch: verified on main 37 · draft evidence 4 · gap 20 · blocked 3.

After this gap batch, still waiting on #128 post-merge Infrastructure: verified on main 37 · draft evidence 14 · gap 10 · blocked 3 · not applicable 0.

Draft evidence is T09, T10, T18, T20, T23, T26, T27, T28, T29, T37 on this #124 branch, and T33, T61, T62, T64 from #128. Remaining gaps: T03, T04, T12, T21, T22, T40, T49, T50, T55, T57. Blocked: T14, T24, T56.

Draft evidence is not a main verdict.

## After #127 merged

Recorded 27 December 2026 on main `b1b4cd30dab45c6d2a4eb34ddf983520eb586bea`. Post-merge CI succeeded: https://github.com/rajansoft1991/SPJ_GROUP_DUET/actions/runs/52127829535. Infrastructure succeeded: https://github.com/rajansoft1991/SPJ_GROUP_DUET/actions/runs/52127829588.

#127 closed T15, T16, T60, T36, T35, T11 and T34. Those tests were re-run on this main and passed.

Evidence checked on this main, still gap because the original check is wider than the proof:

| ID | What passed | What is still open |
|---|---|---|
| T03 | `TestF49G1Access`, `TestF23ScopeModes`, `TestF55ScopeRehearsal` | Live `ACCESS_SCOPE` and `OPERATIONAL_SCOPE` stay off. |
| T04 | Group master rights exist | Propose, export and private-field split are not fully proved. MASTER-07 stays Keep. |
| T09 | Common registers show Updated by | A canonical audit contract on every form is not proved. |
| T10 | `TestUnitNoOpSaves`; on #128, `TestClientDeliveryStockAndNotes` customer no-op and first real edit | Supplier, item, account and BOM no-op saves, and empty Updated By/At on every form, are still open. |
| T18 | Field limits use `CharCount` | Parity on every approved form limit is not proved. |
| T20 | `TestF58SharedIdentity` | Company facts stay local. MASTER-07 conversion is not built. |
| T21 | `TestF59DuplicateAndLockedCode`, `TestPartyIdentity` | Alias review UI is incomplete. |
| T22 | `TestAvailabilityFollowsDependencies` | A group-wide dependency check for every master is not proved. |
| T23 | Unused reference entries can be recycled | Unused-master restore plus voucher reversal and period lock is not one proved path. |
| T26 | `formatDateTime` uses Asia/Kolkata | Printable IST date/time on every view is not proved. |
| T27 | Some screens show a dash | Null/zero/false export fidelity is not proved. |
| T28 | Shared pager; on #128, `register-pagesize.test.ts` and invoice `pageSize=2` | Not every list offers the row-size choice. |
| T29 | Purchase bills have search, status, period and branch | Four independent filters on every list are not proved. |
| T37 | Names are stored as entered | Proper-case labels and an optional suggestion are not proved. |
| T40 | Group reference lists exist | Dated tax lists and historic posting snapshots are not fully proved. |
| T49 | `TestPartyAccounts` | Full steward operations across every role are not proved. |
| T50 | `TestPartyContactsAddressesFiles`; on #128, invoice keeps saved customer phone | Immutable snapshots of the other contacts and addresses are not proved. |
| T55 | `TestF67BankAccess`, `TestF68CommonExpense`, `TestF69AllocationMethods` | Full definition menus and posting stay partial. |
| T57 | B04 department definitions exist | People UI coverage and snapshot separation are not fully proved. |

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

## Remaining Common gap batch

Recorded 28 December 2026 on this #124 branch after merging main `63d7e87`. Before: 20 gaps. After: 10 gaps. Fixes: T09, T10, T18, T23, T26, T28. Proof-only closures: T20, T27, T29, T37. Still gap: T03 live rollout; T04 private-field and propose split; T12 staging drill; T21 party alias review; T22 every-master dependency; T40 dated tax lists; T49 full steward roles; T50 contact snapshots on every document; T55 full definition menus; T57 F19 assignment snapshots.

`TestF56CommonGaps` covers attribution, no-op saves, Hindi length, employee page size, posted GST and address snapshots, and closed-year restore. Reused: `TestClientDeliveryStockAndNotes`, `TestT60ClientFlowsReconcile`, `TestF49G1Access`, `TestF23ScopeModes`, `TestF55ScopeRehearsal`, `TestF67BankAccess`, `TestF68CommonExpense`, `TestF69AllocationMethods`.

## Remaining code or proof gaps

T03, T04, T12, T21, T22, T40, T49, T50, T55, T57.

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
