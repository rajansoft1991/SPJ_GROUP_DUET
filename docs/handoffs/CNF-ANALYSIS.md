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
