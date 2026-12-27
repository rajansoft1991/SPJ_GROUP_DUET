# F56 · T01–T64 Common map

Recorded 27 December 2026. Source: Rajan's redacted T01–T64 extract. Old M/P/E/B/C marks are not current verdicts. Old C/D task names are reference only. Owner of every row is Cursor.

Build under test: Common main `b1b4cd30dab45c6d2a4eb34ddf983520eb586bea`, schema 103, after #127 merged. Synthetic data only. This map does not close F56.

Verdicts: **verified**, **gap**, **blocked**, **not applicable**.

| ID | Topic | Verdict | Source | Owner |
|---|---|---|---|---|
| T01 | B04 closure | verified | B04 F18–F23 are on main. Combined regression reused from main `4acfc14` CI. `docs/handoffs/B04.md`. | Cursor |
| T02 | Main protection | verified | Live ruleset `30409262` read 27 December 2026: deletion and force-push blocked; pull request required; Backend and Frontend required. `docs/CONTINUITY.md` F02 record. Older handoff lines that still say PENDING are stale. | Cursor |
| T03 | G1 scoped access | gap | `TestF49G1Access`, `TestF23ScopeModes` and `TestF55ScopeRehearsal` passed on this main. Live `ACCESS_SCOPE` and `OPERATIONAL_SCOPE` stay off. Rollout is not done. | Cursor |
| T04 | Master administration | gap | Group master rights exist (`master.uom` and later group masters). Company customers, suppliers, items and accounts stay company-owned. MASTER-07 stays Keep. | Cursor |
| T05 | Password change | verified | `TestF54SignInRevocation` passed: password change keeps this device and ends the others. Local synthetic API only. | Cursor |
| T06 | Forgot password | verified | Local mail catcher on this host: known and unknown emails both 202; reset mail arrived for the synthetic cashier. This is local-catcher evidence, not mailbox UAT. | Cursor |
| T07 | Reset link | verified | Same catcher: first reset 200, reuse 400 `invalid_token`. `TestF54SignInRevocation` covers expiry and redaction. | Cursor |
| T08 | Revocation | verified | `TestF54SignInRevocation` passed: stale tab, 8-hour limit, idle sign-out, two-instance revoke. | Cursor |
| T09 | Created/updated attribution | gap | Some master lists show Entry by / Updated by. A canonical audit contract on every Common form is not proved. | Cursor |
| T10 | No-op edits | gap | Unit no-op save is proved in `masters_round1_db_test.go`. First real edit and empty Updated By/At are not proved on every form. | Cursor |
| T11 | Audit versions | verified | On main `b1b4cd3`, `TestT11CompanyMasterHistory` passed: company item, customer and supplier history shows before and after, and GSTIN is masked. | Cursor |
| T12 | Files and photo security | gap | `TestPartyAttachmentLimit` and `TestPartyContactsAddressesFiles` passed: 100 KB, type from bytes, authorise. Staging drill is blocked. | Cursor |
| T13 | Aadhaar | verified | Collection off. Upload named Aadhaar refused. Migration `00094` and attach checks. | Cursor |
| T14 | Foundation acceptance | blocked | Final evidence pack needs approved staging, a real mailbox, physical devices, and the Common SHA after #125 merges. | Cursor |
| T15 | D3 transfer/EWB numbering | verified | On main `b1b4cd3`, `TestD3TransferNumbers` passed: a four-character branch issues the approved 16-character transfer series. | Cursor |
| T16 | POS number | verified | On main `b1b4cd3`, `TestF43POSNumberLengths` and `TestF43POSNumbersLive` passed: a four-character branch issues the approved 16-character POS series. | Cursor |
| T17 | Unit duplicate submits | verified | Master writes take `Idempotency-Key`. Party create without a key is refused. Request-replay contract kept. | Cursor |
| T18 | Hindi length | gap | Hindi names are stored, including village `रामपुर`. Approved length parity on every form is not proved. | Cursor |
| T19 | Group Masters Dashboard | verified | `TestF57GroupMasters` and `TestF58SharedIdentity`: group dashboard with no company chosen; one unit across two companies and years. | Cursor |
| T20 | Universal identity | gap | Group party and product identity exist. Company facts stay local. MASTER-07 conversion is not built. | Cursor |
| T21 | Duplicate and aliases | gap | `TestF59DuplicateAndLockedCode` and `TestPartyIdentity`: same PAN refused; names not merged. Alias review UI is incomplete. | Cursor |
| T22 | Used master protection | gap | Used village cannot go to the recycle bin. Group-wide dependency check for every master is not proved. | Cursor |
| T23 | Recycle Bin | gap | Unused reference entries can be recycled and restored. Safe unused-master restore across every master, plus voucher reversal and period lock, is not one proved path. | Cursor |
| T24 | A39 forms, lists and fields | blocked | A39 metadata registry and owner crosswalk are still open. `docs/NEXT_BATCHES.md` F56. | Cursor |
| T25 | Date validation | verified | `TestF61ListDates`, `TestF61PartyListDates`. Document dates before 2008 refused. Closed year stays locked. | Cursor |
| T26 | Date/time formatting | gap | List dates use IST. Printable IST date/time on every view is not proved. | Cursor |
| T27 | Empty values | gap | Some screens show a dash for empty. Null/zero/false export fidelity is not proved. | Cursor |
| T28 | Rows/pagination | gap | Shared pager offers 5–500, All and Custom (`pager.test.tsx`). Not every register uses that pager. Load proof reused from `TestF80ListDatesLoad`. | Cursor |
| T29 | Searches/filters | gap | POS sales showed search, period and status. Four independent filters plus lookup independence are not proved on every list. | Cursor |
| T30 | Quarter/FY date reset | verified | `dateReset` and POS sales **Reset dates**. Browser smoke on local main. Filters stay separate. | Cursor |
| T31 | Twelve presets | verified | `list-dates.test.ts`: twelve choices, default Current Quarter. POS sales dropdown showed the presets. Report defaults unchanged. | Cursor |
| T32 | All Dates | verified | `list-dates.test.ts`: All Dates clears only from/to. | Cursor |
| T33 | Card/Table | gap | Lists render tables. A shared Card/Table switch with mobile accessibility is not built. | Cursor |
| T34 | Audit history display | verified | On main `b1b4cd3`, company item, customer and supplier screens show history. `TestT11CompanyMasterHistory` and `master-history.test.tsx` passed. | Cursor |
| T35 | CSV/XLSX/Print/PDF | verified | On main `b1b4cd3`, `TestT35RegisterExport` passed: invoice, bill and goods-receipt registers export CSV and XLSX. Print is on those registers. PDF is not claimed. | Cursor |
| T36 | Horizontal/vertical import | verified | On main `b1b4cd3`, `TestT36HorizontalImportRejectsPartial` passed: horizontal and vertical files share preview and commit, and a bad horizontal file saves nothing. | Cursor |
| T37 | Labels/names/Caps Lock | gap | Names are stored as entered. Proper-case labels and an optional suggestion are not proved. | Cursor |
| T38 | Code normalization | verified | CODE-LOCK-01: org codes locked after creation. Leading zeros kept on voucher preflight (`TestPreflightRewrite`). | Cursor |
| T39 | Email/websites | verified | `TestPartyContactsAddressesFiles`: email local part kept, domain lowered; website host lowered, path kept. | Cursor |
| T40 | Reference/tax lists | gap | Group reference lists exist. Dated tax lists and historic posting snapshots are not fully proved. | Cursor |
| T41 | Address tree | verified | `TestPartyContactsAddressesFiles`: country to village chain; district of another state refused. | Cursor |
| T42 | Village/panchayat | verified | Group village editor; unique under the block; used village cannot be recycled. | Cursor |
| T43 | Address/website fields | verified | Party address and website are distinct optional fields. | Cursor |
| T44 | PAN | verified | `TestPartyIdentity`: one party per PAN; GSTIN must carry that PAN. Portal status is a separate check field. | Cursor |
| T45 | GSTIN | verified | `TestPartyGSTHistoryAndApproval` and `TestPartyRegistrationEffectiveDay`. `TestEDocumentSavedGSTIN` keeps the saved GSTIN. | Cursor |
| T46 | TAN | verified | `TestPartyContactsAddressesFiles`: bad TAN refused; stored TAN upper case. | Cursor |
| T47 | Verification status | verified | Format check is separate from an evidenced PAN check. Outside provider stays inactive until source and date are given. | Cursor |
| T48 | Mobile/WhatsApp | verified | Indian mobile 10 digits starting 6–9. WhatsApp separate. Other country needs its country code. | Cursor |
| T49 | Party identity and roles | gap | `TestPartyAccounts` links company accounts. Full steward operations across every role are not proved. | Cursor |
| T50 | Multiple contacts/addresses | gap | Several contacts and addresses save. Immutable invoice snapshots of those contacts are not proved. | Cursor |
| T51 | Extra contact toggle | verified | Hidden mobile2 survived an edit that did not send it. | Cursor |
| T52 | Photo/doc each ≤100 KB | verified | Oversize refused. JPEG accepted. UI states 100 KB and no Aadhaar. | Cursor |
| T53 | G7 separate locations | verified | `TestF47CompanyLocations` passed. Two companies at one address stay two records. | Cursor |
| T54 | Item/Service, UOM, pack | verified | On main `b1b4cd3`, `TestMakerPackStock`, `TestMakerPackKeepsOtherBuckets` and `TestPackConversion` passed. Bill lines can pick manufacturer and pack. | Cursor |
| T55 | Shared ledger and bank | gap | Group ledgers and `TestF67BankAccess` / `TestF68CommonExpense` / `TestF69AllocationMethods` passed. Full definition menus and posting stay partial. | Cursor |
| T56 | MASTER-07 matching | blocked | Owner decision: MASTER-07 Keep. No dry-run conversion and no live migration. | Cursor |
| T57 | Department and designation | gap | B04 department definitions exist. People UI coverage and snapshot separation are not fully proved. | Cursor |
| T58 | Payables as of date | verified | `TestReceivableAndPayableAgeing` and `TestAgeingAsOfIgnoresLaterReceipt` passed. | Cursor |
| T59 | Receivables and ageing | verified | Same ageing tests: buckets, advances, later receipt ignored on an earlier date. | Cursor |
| T60 | Reports reconcile to ledger | verified | On main `b1b4cd3`, `TestT60ClientFlowsReconcile` passed: opening, purchase to payment, sale to receipt and returns match stock, party ledger and trial balance. Common UAT sign-off stays HOLD. | Cursor |
| T61 | E-doc applicability | gap | `TestEDocumentSavedGSTIN` and leading-zero note passed. Per-document feedback UI is not fully proved. | Cursor |
| T62 | Supplier IRN/EWB evidence | gap | Sales IRN exists. Supplier IRN/EWB capture, match and scoped persistence are not built. | Cursor |
| T63 | DC/GT, dispatch/receipt | verified | `TestDeliveryChallanAndGodown` passed. Screens exist on this main. Physical-device proof is blocked. | Cursor |
| T64 | Credit/debit notes | gap | Credit note posted in `TestF45LedgerStockReconcile`. Value-only versus movement, original reference and eligibility are not fully proved. | Cursor |

## Counts

verified 37 · gap 23 · blocked 4 · not applicable 0.

## After #127 merged

Recorded 27 December 2026 on main `b1b4cd30dab45c6d2a4eb34ddf983520eb586bea`. Post-merge CI succeeded: https://github.com/rajansoft1991/SPJ_GROUP_DUET/actions/runs/52127829535. Infrastructure succeeded: https://github.com/rajansoft1991/SPJ_GROUP_DUET/actions/runs/52127829588.

#127 closed T15, T16, T60, T36, T35, T11 and T34. Those tests were re-run on this main and passed.

Evidence checked on this main, still gap because the original check is wider than the proof:

| ID | What passed | What is still open |
|---|---|---|
| T03 | `TestF49G1Access`, `TestF23ScopeModes`, `TestF55ScopeRehearsal` | Live `ACCESS_SCOPE` and `OPERATIONAL_SCOPE` stay off. |
| T04 | Group master rights exist | Propose, export and private-field split are not fully proved. MASTER-07 stays Keep. |
| T09 | Common registers show Updated by | A canonical audit contract on every form is not proved. |
| T10 | `TestUnitNoOpSaves` | First real edit and empty Updated By/At on every form are not proved. |
| T18 | Field limits use `CharCount` | Parity on every approved form limit is not proved. |
| T20 | `TestF58SharedIdentity` | Company facts stay local. MASTER-07 conversion is not built. |
| T21 | `TestF59DuplicateAndLockedCode`, `TestPartyIdentity` | Alias review UI is incomplete. |
| T22 | `TestAvailabilityFollowsDependencies` | A group-wide dependency check for every master is not proved. |
| T23 | Unused reference entries can be recycled | Unused-master restore plus voucher reversal and period lock is not one proved path. |
| T26 | `formatDateTime` uses Asia/Kolkata | Printable IST date/time on every view is not proved. |
| T27 | Some screens show a dash | Null/zero/false export fidelity is not proved. |
| T28 | Shared pager and `TestF80ListDatesLoad` | Not every register offers the row-size choice. |
| T29 | Purchase bills have search, status, period and branch | Four independent filters on every list are not proved. |
| T33 | Lists still render tables on this main | Card/Table is not on this main. |
| T37 | Names are stored as entered | Proper-case labels and an optional suggestion are not proved. |
| T40 | Group reference lists exist | Dated tax lists and historic posting snapshots are not fully proved. |
| T49 | `TestPartyAccounts` | Full steward operations across every role are not proved. |
| T50 | `TestPartyContactsAddressesFiles` | Immutable invoice snapshots of those contacts are not proved. |
| T55 | `TestF67BankAccess`, `TestF68CommonExpense`, `TestF69AllocationMethods` | Full definition menus and posting stay partial. |
| T57 | B04 department definitions exist | People UI coverage and snapshot separation are not fully proved. |
| T61 | `TestEDocumentSavedGSTIN` | Per-document feedback UI is not fully proved. |
| T62 | Sales IRN exists | Supplier IRN/EWB capture is not on this main. |
| T64 | Return notes move stock; a price reason exists | Value-only versus movement, original reference and eligibility are not one proved path. |

External blockers: T12 and T14 staging, device and mailbox HOLD; T24 A39; T56 MASTER-07 Keep; T63 physical-device proof.

Verified rows from the map above are reused.

## Limits

Local mail catcher and local browser emulation are evidence for this host only. They are not mailbox UAT or physical-device UAT. Approved staging, a real test mailbox and physical devices are missing. Production was not used.
