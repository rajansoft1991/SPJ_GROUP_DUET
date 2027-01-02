# Warehouse (CNF): business analysis and module plan

Local draft (Duet), not pushed. Synthetic data only. Rajan, 29 Dec 2026: H&T and Warehousing are two
businesses. H&T brings the rake's goods to the local warehouse or godown; there the stock is received
and the warehouse works on its own, like a C&F (Clearing and Forwarding) agent.

## 1. The CNF business, step by step

A C&F agent keeps a manufacturer's (the principal's, Rajan's "vendor") goods in its godowns and sends
them to the principal's dealers. The stock is never the agent's; the agent earns a fee for handling.

1. **Stock in.** The principal sends goods (by rake through H&T, or by its own trucks) on its stock
   transfer note or invoice. The godown counts what arrived (MT and bags, damaged bags) and signs.
   From then the goods are in the agent's custody, at a named godown.
2. **Sale order.** The principal sells to its dealer and sends the agent its sale order or delivery
   order (DO): party, product, quantity, valid till. The agent releases goods only against it.
3. **Gate pass.** The dealer's truck comes. Against the order, the agent issues a gate pass (truck,
   driver, quantity, godown) so the truck may go to the godown. A gate pass moves no stock.
4. **Lifting certificate (LC).** The godown in-charge orders the lifting and the agent issues a lifting
   certificate against the gate pass. The principal is informed that the goods went to the party; the
   principal invoices the party and its books take the stock out. This is the **book (virtual) stock**:
   the LC takes it down.
5. **Packing slip.** The goods are physically loaded on that truck against the same gate pass and a
   packing slip is made. This takes the **physical stock** of the godown down.
6. **The two stocks drift.** Often the LC is cut and the principal informed, but the goods still lie in
   the godown (no packing slip yet): book stock is lower than physical stock. Often the opposite: the
   packing slip is made and the truck loaded, but no LC yet: physical stock is lower than book stock.
7. **Reconciliation.** The agent works out, gate pass by gate pass, which ones have an LC with the
   physical lifting pending, and which have the physical lifting done with the LC pending, traces them
   and later completes the remaining step (the packing slip, or the LC).
8. **Physical checks.** A godown count finds shortages or excesses (burst bags, sweepings, theft,
   moisture). These change the physical stock only, with a reason and an approver; the principal's book
   stock moves only on its own word (a book adjustment).
9. **Agent's fee.** The agent bills the principal its handling fee, typically on stock received and on
   stock dispatched (per MT or per bag), with GST, period by period.

## 2. Rajan's way of work, matched

| Rajan's words | In the module |
| --- | --- |
| Vendor's order received | Sale order (principal's order no, party, product, qty, valid till); balance tracked |
| Gate pass, stock does not fall | Gate pass against the order; no stock change |
| Lifting certificate, company notified, company's books stock out = virtual book stock | Lifting certificate against the gate pass: book stock down; carries the principal's invoice and e-way bill numbers |
| Physical lifting by packing slip = physical stock out | Packing slip against the same gate pass: physical stock down |
| LC cut but goods still lying | Reconciliation: "LC done, physical lifting pending" |
| Packing slip made but LC not issued | Reconciliation: "Physical done, LC pending" |
| Find the difference, trace it, finish the remaining work later | Difference report by gate pass with age; each line opens the gate pass to add the missing LC or packing slip |

## 3. Rules the module keeps

- Two stocks per godown, principal and product: **book** (receipts less LCs, plus or minus book
  adjustments) and **physical** (receipts less packing slips, plus or minus physical adjustments).
  Their difference is exactly the pending LCs and packing slips plus the adjustments not matched.
- A gate pass never exceeds the order's balance; an LC or packing slip never exceeds its gate pass;
  an LC never takes book stock below zero, a packing slip never takes physical stock below zero.
- A gate pass is complete when its LCs and packing slips both reach its quantity; it can be closed short
  only when they are equal (nothing left pending), and the rest goes back to the order.
- Nothing is edited or deleted: a wrong entry is cancelled with a reason. A receipt is cancelled only
  while both stocks can bear it; a gate pass only while it has no live LC or packing slip.
- One change at a time per branch, principal and product (a transaction lock), so two trucks cannot
  both take the last of the stock.
- The agent's fee posts as a GST sales invoice to the principal through Common's sales and ledger
  engines; each receipt and LC is billed once. The goods themselves never touch the agent's stock or
  ledger (they are the principal's).
- Independent of H&T: no shared table. A receipt can name where it came from (H&T rake and challan,
  the principal's transfer note) as text.

## 4. Business defaults: demo only, pending Rajan's approval

1. Fee basis: receipt handling and dispatch handling a tonne, from an agreement with a start date; the
   dispatch fee is on lifting certificate quantity (what the principal recognises). No godown rent.
2. Backdating: vouchers may be dated back to their order or gate pass date; the stock (MT and bags) is
   checked on that date and every later day.
3. Short close: a gate pass closes short only when its lifting certificates and packing slips are equal;
   the unused quantity goes back to the order.
4. Book adjustments (the principal's own correction) need the same approve right as godown count
   adjustments.

## 5. Module rules built in (Duet's, change on Rajan's word)

- Voucher numbers `<branch>/<code>/<FY>/<n>`, a series per branch, code and financial year. **Demo codes**:
  WR stock receipt, GP gate pass, LC lifting certificate, PK packing slip, WA warehouse adjustment. PS and
  SA are Common's POS sale and stock adjustment, so they are not used. The standard 16-character number
  waits for Common (C-NUM-3 below).
- Stock is kept per principal, godown and product, in MT and bags, from the vouchers themselves; no
  voucher may take either stock below zero on its date or any later day. Goods received without bags give
  no bags to take out.
- One live receipt of a principal on one document (H&T challan, transfer note).
- A fee bill takes every unbilled entry up to its last day, each at the fee in force on its own date, so
  an entry entered late into a billed period goes on the next bill once; the posted bill is never changed
  (a billed receipt or certificate cannot be cancelled; corrections go by credit note). One bill at a time
  per branch and principal.
- Godown staff: a warehouse manager (the right to edit the warehouse masters at the branch) works every
  godown there; a gate or stock clerk works only the godowns assigned to them on the masters page: their
  choice lists, lists, reports and vouchers cover those godowns only. Orders belong to the branch.

## 6. Common dependencies (Cursor's side)

- C-INV-1: the fee invoice repeats H&T's plug-in invoice helper (sales invoice insert, numbering, ledger
  post); a shared plug-in invoice helper in Common would serve both.
- C-SRC-2: no journal source of its own is needed (the goods post nothing).
- C-NUM-3: standard 16-character numbering. Common's voucher type registry (codes.VoucherTypes) has no
  WR, GP, LC, PK or WA. Cursor to register them (or the codes Rajan picks) so the module can issue
  `<branch 4><code 2><FY 4><serial 6>` through codes.IssueNumber from the cut-over; until then the module
  keeps its demo numbers, which codes.RewriteLegacy's tagged pattern can convert.

## 7. Review corrections (1 Jan 2027, CNF-01 to CNF-04, reviewed head e882c210)

| Item | Result | Evidence |
| --- | --- | --- |
| CNF-01 fee bill and concurrent changes | **Fixed.** Reproduced with separate database sessions: while a bill was being made, a receipt saved in another session was linked to the bill without being invoiced, and a lifting certificate cancelled in another session stayed invoiced but unlinked (bill linked 5,600 of fee, invoiced 6,400). Now the bill locks the exact unbilled, live receipts and certificates first, prices only those, and links only those ids (every one must still be live and unbilled, or the whole bill rolls back). Receipt cancel reads its row under lock; LC/PS cancel locks the gate pass, then reads the voucher under its row lock, so a stale request cannot cancel a billed certificate. Zero-fee entries stay linked to the bill with no invoice line, as before (existing default, see below). | `TestCNFBillRace` (bill held by another session's table lock; late receipt saved and LC cancelled meanwhile; invoiced equals linked; late receipt goes on the next bill once, 472.00; stale cancel of a billed LC refused; failed invoice leaves no bill and no link) |
| CNF-02 receipt, Sale Order and child forms | No defect reproduced. | Existing `TestCNFWarehouse`, `TestCNFFocused`, `TestCNFSaleOrder` pass |
| CNF-03 book and physical stock | No defect reproduced; Rajan's example added as a test: Receipt 100 → GP 60 (no change) → LC 40 (book 60, physical 100) → PS 25 (physical 75, 15 pending) → PS 15 (both 60) → short close, order issued 40 (20 returned). Reverse order (PS 30 then LC 30) meets at 70/70. A backdated LC below zero is refused. No company journal or stock document is made. | `TestCNFBookPhysical` |
| CNF-04 access, billing and reports | No defect reproduced. Two godowns with a clerk assigned to one: pickers, lists, vouchers and reports are limited; bills not visible to the stock clerk; dated fee agreements and missing agreement handled. | Existing `TestCNFFocused` (access part), `TestCNFWarehouse` pass |

Checks run locally (PostgreSQL 16, synthetic data): `go test ./cmd/api -run 'TestCNF|TestRouteInventory|TestBusinessModules'` pass; go vet clean; CNF vitest 1 file / 9 tests pass (frontend not changed).

Not run: browser walkthrough (BLOCKED: no browser here can open the local app and there is no preview URL). Screens needing visual acceptance: Receipt, Sale Order, Gate Pass, Lifting Certificate, Packing Slip, Delivery Challan, Fee Bill, Stock and Reconciliation reports.

Open for Rajan (demo default, not a defect): an entry whose fee is 0 is marked billed on the next fee bill (no invoice line), so it can no longer be cancelled; confirm or ask for zero-fee entries to stay unbilled.

Cursor dependencies unchanged: C-INV-1, C-NUM-3 (section 6), C-NOTE-1 (credit note correction for a billed entry).

## 8. Round 2 review (2 Jan 2027, CNF-05 to CNF-07, reviewed head 10f2bf77)

Kept: exact source-id locking, `TestCNFBillRace` and `TestCNFBookPhysical` (both pass, now posting
from a preview).

| Item | Found on 10f2bf77 | Change | Evidence |
|---|---|---|---|
| CNF-05 post what was reviewed | Confirmed from the code: the POST sent only branch, principal and dates, and the bill took whatever was unbilled at post time, so a preview of 100 MT at ₹10 (₹1,000) could post ₹1,200 after another operator added 20 MT. | The preview answers a token: a fingerprint of the period and every source (kind, id, date, quantity, agreement and fee). The post must send it. Under the bill's existing locks the server recomputes the source set and token; if they differ it refuses with `preview_changed` and the refreshed preview (HTTP 409), and makes no invoice, journal or link. The screen then shows the fresh amounts with the reason ("₹1,000 then, ₹1,200 now") and the user posts again from them. A legitimate late entry is still taken by the next bill, once. | `TestCNFReviewedPost` (DB): a post without a preview is refused; 20 MT added, an entry cancelled, an entry replaced at an equal total, an agreement changed and a backdated receipt each refuse the stale post with the right fresh total and no record change; the fresh preview posts ₹1,534 (₹1,300 + GST). Two approvers from one preview: one bill, the other refused as changed (`TestCNFFocused`). A failed invoice links nothing (`TestCNFBillRace`). `feebill.test.tsx`: refused post shows the fresh preview and the second click sends the new token. |
| CNF-06 lock order | Yes. Editing a lifting certificate locked the certificate, then its gate pass; cancelling locked the gate pass, then the certificate. Held together behind a gate pass lock and released, they deadlocked: the edit failed with HTTP 500 in 3 of 3 runs. | One order everywhere: the gate pass first, then its voucher, re-read under its own lock after the wait (certificate edit, delivery challan edit and cancel now match every other voucher). | `TestCNFReviewedPost`: cancel and edit released from a deterministic barrier finish without a deadlock (cancel 204; the edit saves or is refused as cancelled), the certificate ends cancelled. |
| CNF-07 zero-fee transparency | Yes. The screen offered Post whenever the preview had lines, while the server needs a line with a fee; a zero-only period showed Post and then failed. | The preview says whether anything can be invoiced (`postable`) and lists the zero-fee sources. Zero-only: no Post, and "Nothing to invoice… the entries stay unbilled and can still be cancelled". Mixed: the no-charge entries the bill would link are listed with the note that they can no longer be cancelled once linked. The demo policy (zero-fee entries in a mixed bill are linked) is unchanged and still waits on Rajan. | `TestCNFReviewedPost`: zero-only preview is not postable and lists its certificate, and its post is refused with no record change; a mixed preview lists the certificate, the bill links it, and its cancel is refused. `feebill.test.tsx` (zero-only and mixed screens). |

Visual acceptance: NOT RUN here (no browser can open a local address; no reachable preview). On an
owner PC: `.\scripts\petro-demo.ps1` with Warehouse (CNF) on, then Warehouse > Receipt, Sale Order/DO
and its child screens, Gate Pass, LC, Packing Slip, Delivery Challan, Fee Bill, Stock and
Reconciliation: LC-first and packing-first (100 → GP 60 → LC 40 → pack 25 → pack 15, 20 back on
short close), MT and bags, two godowns with a restricted clerk.

Open for Rajan (unchanged): whether zero-fee entries should stay unbilled instead of being linked in
a mixed bill. Cursor dependencies unchanged: C-INV-1, C-NUM-3, C-NOTE-1.

## 9. Round 3 review (2 Jan 2027, CNF-08 and CNF-09, reviewed head 85f58e68)

| Item | Reproduced on 85f58e68 | Change | Evidence |
|---|---|---|---|
| CNF-08 one dataset | Yes. With another operator's 20 MT committed between the preview's two reads (the fee lines, then the sources), the preview showed 100 MT (₹1,000) while its token already covered 120 MT, so a post from it would bill ₹1,200. An LC renamed during review left the token unchanged and the post went through (invoice posted with the old review). | `backend/internal/cnf/bills.go`: `feeDataset` (line 151) reads every source once, in one statement, with its number, date, quantity, agreement, agreement date, item, fee and the principal's customer; `feeLinesOf` (line 183) groups that same dataset into the fee lines (and refuses an entry no agreement covers); `sourceToken` (line 231) now also covers the number, the item and the customer, so a renamed LC, a switched agreement or customer changes it. The post holds the principal and its agreements `FOR SHARE` (lines 321, 332) beside the locked entries, builds the check, the fee lines and the invoice from one dataset, and invoices the customer read in it. `AfterFeeRead` (line 149) is a seam for tests only (nil in the app). The preview also answers every source (`sources`). | `TestCNFOneDataset` (DB): a receipt committed at the barrier leaves a preview whose lines, total and sources agree (100 MT, ₹1,000); its post is refused with the refreshed preview (₹1,200) and no invoice, journal or link; the fresh post bills ₹1,416 (1,200 + GST); an agreement switched (same fee, another agreement) and an LC renamed during review each refuse the post; the fresh post then bills. On 85f58e68, with the seam placed between its two reads, the preview reads lines ₹1,000 against sources ₹1,200; the LC rename posts (201). |
| CNF-09 screen state | Yes. A refused post's message was kept when the principal or dates changed; the controls stayed editable while posting; after a refused post whose refresh failed, Post stayed live on the old preview; with equal totals the message gave no reason. | `frontend/src/components/cnf/cnf.tsx`: each post carries its branch, principal, dates and the preview shown; its answer shows only for those parameters. The controls sit in a fieldset disabled while the post is on its way (line 695). After a refused or unanswered post, Post waits for a preview read after it (line 688); a failed refresh says so and keeps Post disabled (line 717). `previewChanges` (line 625) names each change: added, cancelled or billed, renamed, date, quantity, fee or agreement; the total only when nothing else differs. An unanswered post is not retried; the list and preview are read again and the message says it may have made an invoice. | `cnf09.test.tsx` (4): an LC renamed and an entry swapped at an equal total are named; controls locked while posting and no stale message for another principal; a failed refresh keeps Post disabled (no second post); a lost answer whose post went through leaves nothing to post and no second post. All fail on 85f58e68. Two approvers at once: `cnf_focused_db_test.go` still gives one 201 and one 409 `preview_changed`. `feebill.test.tsx` expects the new, more specific reason (the same facts). |

Browser journeys: NOT RUN (no browser reaches the local app here). Owner-PC launch:
`.\scripts\petro-demo.ps1` with Warehouse (CNF) on (synthetic principal, godown, agreement), then
Warehouse > Fee Bill. Journeys: (1) open the preview; in another tab rename an LC; Post: refused,
"Lifting certificate … was renamed …"; (2) stop the server and Post: the message says it may have
made an invoice and Post waits; (3) change the principal while a post is on its way: the controls
stay locked until it answers.

Checks at this head: backend `go test ./cmd/api ./internal/cnf` pass; vitest 741 pass (77 files);
tsc, eslint and `next build --webpack` pass.

Compatibility with the latest #126: a disposable checkout of this branch (545b7f0b plus this handoff)
merged with duet-d3 at 0ae6340f merges with no conflict; in it `go vet`, the pump and Warehouse DB
tests, tsc and the pump and Warehouse component tests (54) pass. Nothing of #126 is copied here.

## 10. Round 4 review (2 Jan 2027, CNF-10 and CNF-11, reviewed head 599a68f1)

| Item | Reproduced on 599a68f1 | Change | Proof |
|---|---|---|---|
| CNF-10 status after an unanswered Post | Yes. A Post with no answer was shown as "Nothing was posted" with a note to check the list, and Post came back as soon as a later preview loaded; an empty preview or a bill of equal amount was the only evidence. There was no way to ask what that request did. | Backend: each Post may carry a `requestKey`; the bill records it (`migrations/00003_bill_request_key.sql`, unique per company; module version 0.3.0). The same key sent again returns that request's bill (200) and posts nothing more, even from a stale preview. `GET /cnf/bills/requests/{key}` waits for any post of the branch and principal still running (the post's own lock), then answers `posted` with the invoice number, total and status, or `not_posted`; a key is answered only for its own branch, principal and dates. Frontend (`cnf.tsx`): one attempt per branch, principal and dates, with its key, kept in page memory and browser storage. No answer: **Posting status unknown**, Post held, **Check status**; posted shows "Invoice N was posted, ₹T"; not posted offers **Retry post**, which sends the same key and token. A new preview, an empty preview or an equal amount never settles it. | `TestCNFPostStatus` (DB): not posted, then posted with its invoice; the same key again returns the same bill with no new bill, invoice or journal; a new key from the stale preview is refused as changed; other dates refused; malformed keys refused. `cnf10.test.tsx` (3): unknown held through an empty preview and an equal-amount bill, Check status shows the invoice, one post; not posted, Retry sends the same key and token; A, B, A dates, remount and reload keep the attempt. All 3 fail on 599a68f1. The CNF-09 lost-answer test now expects the unknown state instead of inferring from the empty preview. |

### CNF-11 against Cursor's #140 (disposable combination, not in this branch)

Combination: `/tmp/combo-fp` (#126 + #140 `40fbab9f`, Fixed Pump handoff section 23) merged with
`599a68f1`: `34fe77c5` (3 conflicts: docs and the ownership list; Common's side kept), this round's
changes `fca56481` and the consumer test `9ab15845`. Patch: `docs/handoffs/patches/CNF-11-combo-140.patch`.
All CNF DB tests pass in the combination (`go test ./cmd/api -run TestCNF`).

`TestCNFCommonConsumer` (combination only), by the menu flow (Warehouse > Receipts > Handling fee bills > Post):

- GST and rounding reconcile: 133.333 MT at ₹10 = ₹1,333.33, CGST ₹120.00, SGST ₹120.00, round off
  −₹0.33, total ₹1,573.00; the same line through `sales.PostPluginInvoice` gives the same total.
- No goods GL: the fee invoice moves no stock and posts no inventory or cost line; journals balance.
- Rows linked once: both receipts carry the bill; the next preview has nothing.
- Guarded cancel: Common's `sales.CancelPluginInvoice` refuses the CNF fee invoice (CNF's cancel guard).
- WR, GP, LC, PK and WA are not in Common's voucher registry at `40fbab9f`. #140's newer head
  `6da7b50e` adds them, and its handoff says Rajan approved them on 2 January 2027 (not seen in this
  thread). If that stands, CNF's `nextNo` has to issue them through `codes.IssueNumber`, continuing the
  serial across old tagged and new 16-character numbers; not wired here, and this assertion would then
  change.
- **Missing caller (Duet, once #140 is the base):** post the fee bill through `sales.PostPluginInvoice`
  (the figures already agree) with the request key as its idempotency key, and add a CNF bill cancel
  that calls `sales.CancelPluginInvoice` (skip guard) on the cancel date and frees the linked rows for
  rebilling. Not built here: today a wrong fee bill is corrected by a credit note and its rows stay
  linked (safe). Report notes and TDS: the fee bill carries notes; customer TDS on the receipt uses
  #140's receipt withholding, not wired here. Zero-fee policy unchanged (demo policy, CNF-07).

Browser journeys: NOT RUN (no browser reaches the local app here). Owner-PC route: Warehouse >
Handling fee bills. Journeys: (1) stop the server, press Post: Posting status unknown, Post held;
start it, Check status: the invoice and amount; (2) change the dates and back: the unknown stays
with its own dates; (3) reload the page: it is still held.

## 11. Round 5 review (2 Jan 2027, CNF-12 to CNF-14, reviewed head 2b84a74e)

| Item | Reproduced on 2b84a74e | Change | Proof |
|---|---|---|---|
| CNF-12 recovery after a reload | Yes. An attempt kept in storage as sending or checking, read after a hard reload, showed no alert (sending) or "Checking…" with no button (checking), and Post stayed hidden: the screen was stuck. The attempt was kept per company only, so another operator on the same browser saw it; another tab did not see it until a remount. | `cnf.tsx`: requests this page itself has on their way are tracked in memory; an attempt read as sending or checking that this page is not running reads as unknown, with Check status. Nothing is sent by itself. Attempts are kept per company, operator, branch, principal and dates, and read only for that operator; a `storage` event from another tab shows its attempt. | `cnf12.test.tsx` (CNF-12, 3): reload during the Post: unknown with Check status, no second Post; Check reads not posted, Retry sends the same request key; reload during the status check: Check status usable, it reads posted and shows the invoice; another operator sees nothing, a second tab sees it by the storage event. All 3 fail on 2b84a74e. |
| CNF-13 request bound to its preview; actual invoice status | Yes. The same request key sent with another preview token answered the first bill as if it were the same request; a request whose invoice was cancelled since was reported as posted. | Migration `cnf/migrations/00004_bill_request_payload.sql` (forward only, module 0.4.0): the bill keeps its preview token and a fingerprint of the request (branch, principal, dates, token). The same key with another preview is `request_conflict` (409), nothing posted. The status answers the invoice's actual status (posted, or cancelled after it was posted), and a replay carries `invoiceStatus`. Bills made before the migration have no fingerprint and are answered as before. `cnf.tsx`: a cancelled invoice is reported as such and the attempt is dropped; a conflict drops it with the server's words. | `TestCNFPostStatus` (DB): same key, other token: 409 `request_conflict`, nothing more posted; the token and a 64-character fingerprint are stored; after the invoice is cancelled, the status is `cancelled` and a replay answers it with `invoiceStatus: cancelled`, posting nothing. `cnf12.test.tsx` (CNF-13, 2). The backend case and the cancelled report fail on 2b84a74e. |
| CNF-14 numbering and Common checks | On this base Common's registry does not list the warehouse series; the module keeps its own `<branch>/<tag>/<FY>/<n>` numbers. | No change here. The real caller is in the integration patch below. | See below. |

### CNF-14 against Cursor's #140 (integration patch, not in this branch)

Refs and apply order: the Fixed Pump integration (Fixed Pump handoff section 24: #140 `e65d6e59` +
#126 `cc3a7d12` + `FP-27-combo-140.patch`), merge this branch's head (3 conflicts:
`archcheck/ownership.json`, `docs/API_ROUTES.md`, `docs/MODULES.md`; keep the combination's side),
then `git apply docs/handoffs/patches/CNF-11-combo-140.patch` and
`git apply docs/handoffs/patches/CNF-14-combo-140.patch`.

- `plugin.go` `nextNo`: WR, GP, LC, PK and WA (the approved series in #140's registry) are issued with
  `codes.IssueNumber` from Common's `number_series` (doc type `cnf.<tag>`), per branch and financial
  year, one at a time under the series row's lock. The series starts after any number the branch
  already issued that year in either form, so nothing is issued twice or renumbered. WO and WD are not
  in the registry and keep the module's own numbers. `peekNo` previews the same way.
- `bills.go` `postFee`: a fee bill on credit asks `sales.PartyCreditHold` in the post's transaction; a
  held customer posts nothing.

Tests in the combination (all `CNF` DB tests pass there, 26 s):

- `TestCNFCommonConsumer` (updated): a held credit customer: the fee bill is refused with nothing left,
  then posts once released; GST and round off reconcile to a whole rupee; no stock move or goods line;
  both receipts linked once and the next preview empty; Common's `PostPluginInvoice` gives the same
  total; Common's cancel is refused by the module's guard; WR/GP/LC/PK/WA are in the registry and
  WO/WD are not; receipts numbered `DIBRWR2627000001`, `…000002`; eight receipts posted at once get
  eight distinct numbers, ending at `…000010`; an issued number does not change.
- `TestCNFWarehouse` adapted to the 16-character WR number in the combination. The existing
  CNF-07 and CNF-09 tests (mixed zero-fee rows linked with the bill, an all-zero preview unposted,
  partial and cancelled entries) pass there unchanged. No cancel or unlink policy was added.
- Stable operation identity (CNF-10, CNF-13) and receipt TDS and partial notes (Common's
  `TestHandlingCommonContracts`, run in the H&T combination) pass.

Browser: NOT RUN (no browser reaches a local app here).

CI note (Round 5): the PR run started by this round's first push (53290724071) merged the old `duet-d3` head, whose new `pump_handover_requests` table (Fixed Pump FP-26) had no owner in archcheck. That is fixed on `duet-d3` (`e0b04b5a`), not copied here; this push starts a run on that base.

## 12. Round 6 review (2 Jan 2027, CNF-15 to CNF-17, reviewed head bbe7b72c)

Kept: CNF-12 to CNF-14 recovery, request binding and tests (all pass), the mixed zero-fee policy as
Rajan kept it, the tagged WO/WD numbers, the cancellation policy (correct a fee invoice with a credit
note; Sales cannot cancel it).

| Item | Found | Change | Evidence |
|---|---|---|---|
| CNF-15 cross-tab recovery | Yes. After a successful empty storage read the page fell back to its own memory, so an attempt another tab had cleared came back; a late answer for one attempt could clear or overwrite a newer one; Check status sat inside the preview loader and was gone while the preview failed. | `cnf.tsx`: storage is the shared record; memory is used only where storage cannot be read, or where a write failed for that key; an empty read drops the memory copy. Every finishing Post or Check settles only its own attempt (storage key, request key, token; the key already names company, operator, branch, principal and dates). Check status is outside the preview loader. The server's request record stays the authority and nothing is posted again by itself. | `cnf15.test.tsx` (6, **ON PR**): cleared in another tab stays cleared; late success and late failure of A leave B; reload while the preview fails still shows Check status, which reads not posted with no new Post; failed storage write keeps the attempt in memory; another account neither sees nor settles it; an already-posted-then-cancelled answer posts nothing more. The first 3 fail on bbe7b72c's `cnf.tsx`. |
| CNF-16 number continuity | Yes. `nextNo` and the sale order preview used count + 1, so a hole, a cancelled number's slot or a hand-made number gave a number already issued; CNF-14's Common series started from count + 1 too. | `plugin.go` `highestIssued`: the highest valid serial already issued in the series (branch, type, financial year; the branch is in one company) plus one, read from the numbers, in both forms for a registered series; a suffix that is not a serial is ignored. `peekNo` reads it the same way. | `TestCNFNumberContinuity` (**ON PR** and **COMBINED BUILD ONLY**, run with `-race` 3 times): first three at once get 1, 2, 3; a hole at 7 gives 8; a malformed suffix is ignored; eight at once are distinct and run on; a refused save issues nothing. |
| CNF-16 with Common's series | As above, and a higher next number already reserved in `number_series` was not kept. | Integration patch: `seriesNext` issues from `number_series` at `max(reserved, highest issued + 1)`, in the voucher's transaction, under the series lock; the preview shows the same. | `TestCNFFeeThroughCommon` (**COMBINED BUILD ONLY**): a higher number in the old form (`…/12`) gives `…000013`; reserved 30 gives `…000030`; another financial year's `…000099` does not move this year's series. |
| CNF-17 fee billing | The module wrote `sales_invoices` and `sales_invoice_lines` itself beside Common's `PostPluginInvoice` contract. | Integration patch: `postFee` posts through `sales.PostPluginInvoice` in the bill's transaction (Common numbers SI, GST, round off, billing hold, credit decision, ledger and request record); the module keeps the period wording, the SAC check, a service-item check and the approving business type. The archcheck write exceptions for those two tables are dropped. | `TestCNFFeeThroughCommon` and `TestCNFCommonConsumer` (**COMBINED BUILD ONLY**): credit refusal posts nothing; the same request again answers the same bill, one invoice; 1610.00 + CGST 144.90 + SGST 144.90 = 1900.00, taxable; no goods line, no stock move; Common recorded the request once; a late entry waits for the next bill (70.00); Sales cancel refused ("credit note"); a partial credit note reduces it; a receipt with 194C TDS 30.00 settles the rest once, 30.00 to TDS receivable. Mixed free/charged and all-zero previews: the CNF-07/09 tests pass there unchanged. |

### Integration patch CNF-17 (supersedes CNF-11 and CNF-14)

Apply order on #140 `25ab1d47`: merge #126 head, `git apply docs/handoffs/patches/FP-28-combo-140.patch`
(from #126), merge this branch's head (conflicts in `docs/API_ROUTES.md` and `docs/MODULES.md`: keep
the combination's side; `archcheck/ownership.json`: the combination's file plus this branch's
additions), then `git apply docs/handoffs/patches/CNF-17-combo-140.patch`, then
`go test ./internal/archcheck -run TestModulesDocDiagram -update` and
`go test ./cmd/api -run TestRouteInventory -update`. All `TestCNF*`, `TestPump*`, `TestBusinessModules`
and `TestModules*` pass there (87 s). Archcheck keeps only the known upward-call findings for plug-in
modules (#140's layer map, owner Cursor).

Not on the PR: without Common the PR keeps its own fee invoice path (GST, numbering and cancel guard
as before); the patch is not a usable PR feature. Browser: **NOT RUN** (no browser reaches a local
app here).

## 13. Round 7 review (2 Jan 2027, CNF-18 to CNF-20, reviewed head 1655a5bf)

Refs read first: this branch, `duet-d3` `4fb392f7` (merged in), #140 `25ab1d47`. Labels: ON PR,
COMBINED ONLY, BLOCKED, NOT RUN.

| Item | Label | Change | Evidence |
|---|---|---|---|
| CNF-18 a completed attempt stays completed | ON PR | `cnf.tsx` `attemptStore.settle(k, key, token, actor, next)`: settles only an attempt that is still stored and is this operator's with the same key and token. A storage read that succeeds and finds nothing means another tab settled it: nothing is written back, whatever the late answer says. Where storage cannot be read, this page's memory is the record. A status check starts only if it can claim the live attempt. | `cnf18.test.tsx` (CNF-18, 4): a late `not_posted` and a late lost answer after another tab cleared A leave it cleared, with no Retry; a late answer for A leaves the newer B; replies in reversed order (the reloaded page's check says posted, the old page's late one says not posted) leave it settled. 3 of the 4 fail on `1655a5bf`. |
| CNF-19 Retry bound to its preview | ON PR | Retry rereads the attempt as stored now and sends it only if it is still this operator's not-posted attempt and the preview on screen has the same token. With the entries changed, the old request is not sent with the new preview: the attempt (which the server said posted nothing) is set aside, the change is shown, the preview is read again, and a new Post is a separate, deliberate press. An unknown attempt offers only Check status, outside the preview. | `cnf18.test.tsx` (CNF-19, 2): with the preview now ₹1,200, Retry sends nothing, shows the change and offers Post; a Retry for an attempt another tab replaced sends nothing. Both fail on `1655a5bf`. |
| CNF-20 regression coverage | ON PR (numbering, standalone invoice path); COMBINED ONLY (Common invoice path) | `TestCNFWarehouse` now checks every series it issues: WR, GP, LC, PK, WA and the module's own WO and WD hold distinct numbers whose serials run from 1 with no gap or repeat, in whichever form the build issues. `TestCNFNumberContinuity` (Round 6) covers holes, malformed suffixes, the first issue three at once, eight at once and a refused save. | Standalone fee path (the module's own invoice, this branch): `TestCNFBillRace`, `TestCNFBookPhysical`, the CNF-07 and CNF-09 tests (mixed free and charged slips, all-zero preview unposted, cancellation of unbilled zero-fee entries), `TestCNFOneDataset` (late entries), `TestCNFPostStatus` (same request once) all pass; credit hold, partial credit note and receipt TDS are not on this branch's path. Common path (`CNF-17-combo-140.patch`, PostPluginInvoice): `TestCNFFeeThroughCommon` and `TestCNFCommonConsumer` in the combination (credit hold refusal, one invoice, GST, no stock move, partial credit note, 194C TDS receipt, Sales cancel refused). |

Browser: NOT RUN (no browser reaches a local app here).

## 14. Round 8 review (2 Jan 2027, CNF-21 and CNF-22, reviewed head ae4a096c)

Refs read first: this branch `ae4a096c` (no commits since), `duet-d3` `4991b4ae` (merged in), #140
`25ab1d47`. Labels: ON PR, COMBINED ONLY, BLOCKED, NOT RUN.

| Item | Label | Change | Evidence |
|---|---|---|---|
| CNF-21 a stale Retry never touches another attempt | ON PR | `cnf.tsx` `retry(p, rendered)`: the Retry button passes the attempt it was drawn for (storage key, which names company, operator, branch, principal and dates; request key, token and state). Before any clear or send it is compared with the attempt stored now; a mismatch only redraws the screen. The preview-change flow (set the attempt aside, show the change, Post as a new step) stays for the very attempt Retry was drawn for. | `cnf21.test.tsx` (CNF-21, 3): another tab's not-posted B with another token, not yet known to this page: Retry for A clears nothing (B unchanged) and sends nothing; B with the same token and another key: nothing is submitted; A itself is sent again with its own key and token. The first two fail on `ae4a096c` (A's click cleared B, or submitted B). |
| CNF-22 the move into sending | ON PR | `attemptStore.reserve`: an attempt goes into sending only while the slot holds what the operator acted on, nothing for a first Post or that not-posted attempt for a Retry (same key, token and operator); a replacement written meanwhile is never overwritten and nothing is sent. The write no longer happens in `onMutate`. Post and Retry need APPROVE at the selected branch; Post needs a preview read now, postable, with its current token and no change pending. Server locking, the status lookup by key, cancelled-invoice handling and one invoice per source set are unchanged. | `cnf21.test.tsx` (CNF-22, 4): two presses at once send one Post; another tab's attempt stored before the press (no event) is kept and nothing is sent; with storage writes refused the first Post is still held once; APPROVE only at another branch offers no Post. The branch test fails on `ae4a096c`. Standalone: `TestCNF*` (numbering WR, GP, LC, PK, WA, WO, WD from Round 7, mixed and zero fees, late entries, one post per request) pass. Common path (GST invoice, credit note, receipt TDS, credit hold): COMBINED ONLY, see the final verification. |

Browser with two tabs and branch rights: NOT RUN (the remote browser cannot reach a local app here).

## 15. Round 9 (3 Jan 2027, CNF-23 and CNF-24, reviewed head 940d5b60)

Base `duet-d3` now `834eaa68`, merged in (generated `docs/API_ROUTES.md` regenerated). Labels: ON PR,
COMBINED ONLY, BLOCKED, NOT RUN.

| Item | Label | Change | Evidence |
|---|---|---|---|
| CNF-23 Retry follows Post's readiness | ON PR | `previewReady` is one check for Post and Retry, at the button and in the handler: APPROVE at the selected branch now, the preview of these branch, principal and dates read successfully after any refusal (`freshEnough`), not being read again, without error, and the preview the button was drawn for. Retry with a confirmed changed token (a preview read now) sets the attempt aside and sends nothing; a zero-fee preview sends nothing. Check status for an unknown Post stays available on its own. | `cnf23.test.tsx` (CNF-23, 6): same key and token while the preview is read again: Retry disabled, a press sends nothing; a failed re-read offers nothing to press; zero-only fees with the same token send nothing; late entries (another token read now) set the attempt aside with the change shown, nothing sent; the same token on a preview read now sends the same request once; with APPROVE withdrawn Retry is not offered and Check status stays. |
| CNF-24 another tab's attempt survives a storage failure | ON PR | `slotOf` is the one ownership rule for read, reserve, settle and clear: a readable stored attempt is the shared record; where this page could not write its own (A) and another tab stored B, B is answered and survives A's late answer; A is kept only as local uncertainty (a note says so) and dropped when its own answer ends; the shared slot is removed only on a verified match. | `cnf23.test.tsx` (CNF-24, 3): A's write fails, storage recovers, another tab stores B, A's answer leaves B exactly as stored; reversed replies (A refused after B was stored) leave B; a remove that fails leaves the slot and Check status settles it from the server with one POST. 4 of the 9 new tests fail on `940d5b60`; the other five confirm behaviour that already held. Server locking and invoice idempotency are unchanged: `TestCNF*` pass. |

Kept: numbering, cancellation, credit notes and receipt TDS as in sections 13 and 14 (their tests pass
unchanged). Checks on this head: vitest 843 (full run), eslint and tsc clean, `go test ./...`, DB
`TestCNF*`, `TestPump*`, `TestBusinessModules`, `TestModules*` pass (102 s). The CNF-17 patch is
checked over #140 in the final integration (Fixed Pump handoff, Round 9). Browser with two real tabs:
NOT RUN (no local browser here; its download is refused by this environment's network policy).
