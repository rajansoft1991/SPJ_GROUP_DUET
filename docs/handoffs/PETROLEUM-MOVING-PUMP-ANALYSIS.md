# Petroleum Moving Pump (Fuel On Call Delivery)

Rajan's prompt "DUET — PETROLEUM MOVING PUMP (FUEL ON CALL DELIVERY)" (31 Dec 2026), after the hold
was lifted, built in his four stages on branch `duet-petroleum-moving-pump`, its own Draft PR, stacked
on the Fixed Pump branch `duet-d3` (PR #126 is still open; this PR is retargeted to `demo` once #126
is merged). Synthetic data only; nothing was entered on the live ERP or on app.spjlive.com.

## Design in one paragraph

The Moving Pump is a plug-in business module of its own: code `mpump`, package `internal/mpump`,
tables `mpump_*` (its own version table), routes under `/c/{companyID}/mpump`, rights `mpump.setup`,
`mpump.day`, `mpump.shift`, `mpump.stock`, its own switch per company and branch. It needs no other
plug-in module and shares no table with the Fixed Pump (`pump_*`), whose bowser delivery is unchanged.
A branch that runs the Fixed Pump is refused: the two businesses never share a branch's stock (G5).

## Stage status

| Stage | Scope | State |
| --- | --- | --- |
| 1 | Masters (RO, products, units with own charts, staff roles, rates), unit stock, Day Start with Past Days Records, Tank Position, Morning Meter Reading, MIS | Done |
| 2 | Shift, Tanker Detail, Pump Test, Transfer Qty, Net Sale Qty (actual and billed), Shortage/Excess, Total Transfer Breakdown | Done |
| 3 | Sales By MOP, fleet sales, Apna Card, DSM shortage, expenses, credit receipt, payment made, Net Loading, accounting | Done |
| 4 | Shift Final Reconciliation, shift close with posting, day close, Day and Shift Correction Mode, full regression | Done |

## Stage 1

### Masters

- **Units.** Four kinds, modelled by purpose, never inferred from a name: tanker (a vehicle, holds
  stock, may have a meter), storage tank (such as a yard tank: stock, may have a meter), metered point
  (a meter and a product, no stock, such as a fleet sale meter) and logical unit (no stock, no meter).
  The database enforces each kind's fields. A unit with stock moves keeps its kind and product.
- **Calibration.** Each tanker and storage tank has its own chart (dip in mm to litres, rising, the
  last point at most its capacity); a moving tanker never uses a fixed tank's chart.
- **Staff roles.** Day Manager, Supervisor, DSM and Driver per branch, from the Common employees.
- **Products and rates.** The branch lists its products (HSD and MS where both are sold); rates are set
  over time on the rate master, never back into a closed day.

### Unit stock

The branch's Common stock of a product is the pool. A unit is filled from the part no unit holds yet
(a purchase or stock transfer into the branch is booked in Common first; Purchase Fuel stays outside
this screen scope), within its capacity; litres can be taken back with a reason. Units never hold more
than the branch has. A move between two units (stage 2) changes no Common stock.

### Daily Update

| Screen | Rules |
| --- | --- |
| Day Start | EOD number unique at the branch; EOD date up to today and after the last day; day manager of the branch working on the date; one full-day shift unless the owner sets more on the branch; each product's rate equal to the rate master's at the start; 06:00:01 to 05:59:59 next date (read-only); previous day must be closed; reference `BRANCH/MDU/FY/NNNN`; edits audited with previous values |
| Past Days Records | Status, ref, EOD no., date, start, end, manager, total shift, each product's rate, entry and modified user and time; search, sort, pages, export |
| Tank Position | Tankers and storage tanks only; ATG stock from the ATG height and manual stock from the dip, by the unit's own chart (typed only where it has no chart yet); beyond the chart or capacity refused; morning density required (600 to 1100); the book stock kept beside it; audited with previous values |
| Morning Meter Reading | Metered units only; before the day's first shift; an opening that differs from the last closing needs its event (correction, reset, replacement, rollover) and reason, kept as meter history; a meter never runs back as a correction |
| MIS Report | RO code and name, previous day's customer sale per product (deliveries only, no transfer or test), today's opening stock from the tank position (book where a unit has no position), today's rates; narration and remark up to 250 characters, audited; Save & Generate PDF prints |

### Evidence

- `TestMovingPumpStage1` (synthetic): unit kinds and their fields, charts, fills against the pool and
  capacity, unfill with a reason, unit off with stock refused, Day Start checks, one open day, Past Days
  Records, day update audit, Tank Position by chart (dip 59.4 cm reads 2,970 L, ATG 600 mm reads
  3,000 L), meters, MIS opening stock and module off at another branch.
- `mpump.test.tsx` (screens) and `menu-mpump.test.ts` (menus only in a build with the module, apart
  from the Fixed Pump).
- Readiness, release, roles, regression and backup suites pass with the module compiled in.

### Duet defaults (not Rajan's words), easy to change

1. Day Start keeps the Fixed Pump rule: the rate is set on the rate master; Day Start shows it and refuses another.
2. One shift a day by default; the owner may set up to 5 on the branch (prompt item 32.5 stays open).
3. Units take stock from the branch's Common stock; a Moving Pump branch is never a Fixed Pump branch.

## Stage 2

Pump migration `00002_tanker_shift.sql` (forward only, module version 0.2.0): `mpump_shifts`,
`mpump_shift_meters` (Tanker Detail) and `mpump_lines` (the four tanker vouchers in one table, each
kind's columns checked by the database; a line is never deleted, a cancelled line keeps its reason).

### Shift and Tanker Detail

- A shift opens on an open day with a supervisor of the branch; the day's last shift ends with the day.
  Every active metered unit opens at the morning meter reading (first shift) or the last closing.
- Shift Sale Records: status, EOD, shift, date, start, end, supervisor, sale litres per product (from
  deliveries, never a rate), nozzle sale amount, entry and modified user and time.
- Tanker Detail per metered unit, all from the lines:
  - Total Dispensed Qty = Closing Meter − Opening Meter
  - Net Sales Qty = Total Dispensed − Pump Test − Total Transfer
  - Difference Qty = Net Sales − Delivered − Shortage + Excess (Duet's proposed sign: positive is
    metered fuel not yet accounted for; the shift closes only at zero in stage 4; for the owner to confirm)
- A closing never falls below the opening or below a line already measured; the driver comes from the
  branch's drivers. Transfer stays open on a row with lines even at zero dispensed, so a recorded
  transfer can always be corrected.

### The four tabs

| Tab | Rules | Stock |
| --- | --- | --- |
| Pump Test | From and To are the same unit; within the unit's meter on the shift; no overlap with another measured line; quantity from the meter, a different quantity needs a reason; no invoice or revenue | Returned to the unit: no change. Flush (used up): leaves the unit at cost to Pump Expenses at close (rule 3, allowed since stage 3) |
| Transfer Qty | To another active tanker or storage tank of the same product (never a meter or logical unit); within the source's available stock and the receiver's capacity; meter interval rules as above; no revenue | Both units at once (two moves sharing the line); a cancel reverses both, only while the receiver still holds it |
| Net Sale Qty | Category (customer, day manager, supervisor, DSM, driver, employee) and its Particular; vehicle no. up to 15; product from the unit; actual rate type and rate (manual needs approve) and amount = metered qty × rate; billed rate type, rate, quantity and amount (either drives the other, to 0.001 L and the paisa); Difference Amount = Actual − Billed; challan up to 50 | Out by the actual litres when the shift closes (stage 4) |
| Shortage/Excess | Physical litres with a reason; never charged to a person by itself; a shortage never more than the unit holds, an excess within its capacity | Moves the unit's stock when the shift closes (valuation is an open owner decision) |

Total Transfer Breakdown lists every unit's groups with their lines, actual and billed amounts, and a
product summary; it posts nothing.

### Evidence

`TestMovingPumpStage2`, the prompt's scenario on synthetic data: tanker A 1,000 to 1,500 (500 L), 5 L
test, 200 L to tanker B (cancelled and recorded again, both units back as they were in between), 295 L
delivered on three lines (customer at day rate billed at ₹110 manual: −₹950; driver billed 98 L: +₹200;
employee at ₹105 manual billed ₹10,000: +₹500), shortage and excess of 2 L; difference 0; tanker B
holds the 200 L as stock with no sale; no invoice; breakdown and Shift Sale Records agree.
`shift.test.tsx` checks the legacy figure: 10 L at ₹100 billed at ₹110 shows −₹100.

## Stage 3

### Masters (Moving Pump money masters)

- Transaction modes: kind (cash, UPI, card, fleet card, account, adjustment, allocation), the screen an
  allocation mode is filled from, its account, and whether it takes receipts or makes payments. "Add
  standard modes" adds the 22 generic modes of the legacy Sales By MOP list; branch-specific cash ledgers
  are added by each branch. A mode left out of a saved list is switched off, never deleted.
- Expense heads with particulars and their account; fleet cards (customers' and the business's own).
- Summary party, cash and bank accounts, and the posting accounts: fleet card clearing, own fleet cards,
  Invoice Rate Difference, tanker shortage (expense), tanker excess (income), Pump Expenses (flush), TDS
  receivable (Net Loading). Saving the RO settings keeps them.

### The nine shift vouchers

| Voucher | Checks |
|---|---|
| Sales By MOP | A tender or adjustment mode; Cash Loading (a customer topping up a fleet card) is entered here; any other allocation mode is refused (filled from its own screen); an adjustment mode needs its account |
| Fleet Sale Customer | Card no. up to 20, name up to 50, vehicle up to 15, product, rate type, qty × rate = amount, challan up to 50; a card in the master must match its name and be a customer's card; a line may name the Net Sale it settles, never above its billed amount |
| Fleet Sale Own Party | As above, and the card must be one of the business's own cards |
| Apna Card Reconcile | Against an own-card line of the shift, split over customer, mode or people; never more than the own-card line; that line cannot be cancelled while reconciliations stand |
| DSM Shortage | Day manager, supervisor, DSM, driver or employee of the branch; money short, never a tanker shortage; no payroll deduction |
| Shift Expenses | Expense head and particular |
| Credit Receipt | Customer or person, by a mode that takes receipts |
| Payment Made | Customer or person, by a mode that makes payments |
| Net Loading | Card no. and name, mode, amount; kept apart from Cash Loading |

Every entry is cancelled with its reason while the shift is open; cancelled entries stay listed. No
entry moves stock.

Monetary summary: Nozzle Sale = the Net Sale lines' actual amount (Amount As Company); billed amount and
Invoice Rate Difference beside it; Collection Total = Nozzle Sale + Cash Loading + Dues Receipt; Shift
Grand Total = Collection Total − Payment Made; Net Loading shown on its own.

### Posting rules (Rajan's yes, 31 Dec 2026)

1. A Net Sale is invoiced at billed quantity × billed rate (to the customer, or to the summary party for a
   cash sale or fuel to staff); the unit's stock leaves by actual litres (litres apart from the invoice as
   a stock adjustment at cost); actual − billed amount moves between Sales and Invoice Rate Difference, so
   Sales stands at the actual amount (Amount As Company).
2. Tanker shortage and excess: stock adjustment at cost, shortage to expense, excess to income; no person
   charged automatically.
3. A test returned to the unit moves no stock; a flush test (now allowed) leaves at cost to Pump Expenses.
4. Net Loading as at the Fixed Pump: oil company credits next day less 0.10% TDS, through fleet card
   clearing.
5. One shift a day (branch default).
6. Net Sale is the sale; Sales By MOP and fleet vouchers only show how its money came in.

The posting preview (Shift money, Posting preview) lists every voucher a shift will post and any account
still to set; the close posts exactly that plan.

### Evidence

`TestMovingPumpStage3` on synthetic data: 22 standard modes (none twice); allocation mode and an
adjustment mode with no account refused; card name unlike the master refused; a Net Sale settled twice
refused; a customer card as own refused; Apna above its own-card line refused, and the own line cannot
be cancelled under it; customer as DSM shortage refused; payment by a receipt-only mode refused. Summary:
Nozzle ₹10,000, billed ₹11,000, difference −₹1,000, Cash Loading ₹2,000, dues ₹700, collection ₹12,700,
payments ₹200, grand ₹12,500, Net Loading ₹1,000. Preview names missing accounts, none after they are
set; no entry moved stock; a cancelled entry stays listed and leaves the totals. `money.test.tsx` checks
the summary, the mode list and the preview.

## Stage 4

### Shift Final Reconciliation and close

The Final Reconciliation (on the shift screen) lists what stops the close:
- a tanker or metered unit with no closing meter, or a Difference Qty that is not zero;
- an account the plan needs that is not set (money masters);
- the summary party's balance from the shift not zero: everything billed to it (cash sales, fuel to
  staff) must be accounted for by Sales By MOP, fleet, Apna Card, DSM Shortage, Shift Expenses or Net
  Loading; an excess is booked with an adjustment mode such as Rounding Off. A credit customer's Net Sale
  is billed to the customer and is not part of it.

Close shift (mpump.shift APPROVE, on the shift's current version) then, in one transaction and dated
the shift's day:
1. moves each unit's stock: Net Sale and shortage out by actual litres, flush out, excess in;
2. posts each Net Sale as an approved sales invoice through Common's invoice, stock and ledger engines
   (series SI, total to the rupee with its round off, billing holds and negative stock rules applied);
3. posts each litres-apart, shortage, excess and flush as a stock adjustment at cost (series SA), and
   moves its value from Stock differences to the rule's account;
4. posts one shift journal (source mpump.shift): money vouchers, fuel to staff, Invoice Rate Difference
   and the reclasses.
Every document is kept in mpump_postings with its round. A closed shift takes no lines or entries.

Close day (mpump.day APPROVE): every shift of the day closed, at least one.

### Day and Shift Correction Mode

- Day: a closed day opens as Correction with a reason (mpump.day APPROVE); no other day of the branch
  may be open. Its shifts stay closed until each is opened for correction; the day recloses once its
  shifts are closed again.
- Shift: a closed shift in an open or correcting day opens as Correction with a reason (mpump.shift
  APPROVE). Every document its round posted is reversed on the correction date (invoices cancelled the
  way Common's cancel does, stock adjustments cancelled, the journal reversed); its unit moves are
  reversed; nothing is deleted. The reclose posts afresh as the next round (journal number ending /C1).
- Each correction is kept in mpump_corrections with its reason, who opened it, what it reversed and
  when it was reclosed; the screen lists every posting of every round, posted or reversed.

### Evidence

`TestMovingPumpStage4` on synthetic data: 100 L to a credit site at ₹100 actual billed ₹110, a 5 L
flush, 5 L to the cash party, 2 L to the driver. Close refused while accounts are missing, then while
₹500.00 is not accounted for, then on a stale version; after ₹400 cash and a ₹100 DSM shortage it closes
with 3 invoices (the credit site's ₹11,000), 1 adjustment and the shift journal; branch stock 6,000 →
5,888, tanker A 3,000 → 2,888; every journal balanced; a closed shift refuses entries. Day close, shift
correction refused in a closed day, day correction (reason required), shift correction reverses 3
invoices, 1 adjustment and 1 journal (stock back to 6,000 and 3,000), day close refused while a shift is
in correction, reclose posts 5 documents afresh (journal /C1), stock 5,888 and 2,888 again, day recloses.
`money.test.tsx` checks that Close shift stays off while the reconciliation lists a blocker.

### Duet defaults (not Rajan's words), easy to change

- Rule 1's difference is moved between Sales and Invoice Rate Difference, so Sales shows the actual
  amount; the invoice's rupee round off stays on the invoice.
- A cash sale is a Net Sale to the summary party; the money vouchers account for what is billed to it.
- A correction reverses on the correction date (Rajan's D1 rule for wrong entries: cancel date).

## Owner decisions (prompt section 32)

Decisions 1 to 6 were settled by Rajan's yes on 31 Dec 2026 to the six posting rules above.

## Independent review corrections (review of 76849c5d, 1 Jan 2027): MP-01 to MP-05

All four stages (`internal/mpump`, `components/mpump`) were checked, not only stages 1 and 2.
The module stays independent of Fixed Pump and its bowser screens.

| Item | Result | Evidence |
|---|---|---|
| MP-01 unsaved tanker edits | **Fixed.** Reproduced: a changed closing meter or driver left Close enabled (Final Reconciliation read the saved shift). Now the shift does not close while Tanker Detail, a tanker line (any tanker, any tab) or a money entry holds unsaved input, while a save runs, or while the edit is stale; the reason shows by the button and the click sends nothing. Typed lines and entries are drafts kept across switching tanker, tab or voucher. Tanker Detail sends the version the edit was typed against; PUT `/shifts/{id}/tankers` now answers `{"version": n}` and only that confirmed version is adopted. A late answer clears only the fields it confirmed; newer typing stays. | `mpclose.test.tsx` (4 tests: meter and driver, draft across voucher switch, typing during a slow save, another user's save) |
| MP-02 Day Start and continuity | No defect reproduced. EOD uniqueness, manager and supervisor roles, meter reading before the shift, meter events, unit kinds and stock capability are covered. | `TestMovingPumpStage1`, `TestMovingPumpStage2` (pass) |
| MP-03 Tanker Detail and four tabs | No defect reproduced. Owner's numbers proved: 1,000 to 1,120 = 120 L; 5 L returned test and 15 L transfer leave 100 L net; 98 L delivered + 2 L shortage = 0 difference; an unexplained 2 L excess leaves 2 L and holds the close. Transfer moves 15 L A to B at once, no sale, no branch move; stock conserved (A 2,885, B 915 after close). Overlap, self or meter transfer, beyond-meter and atomic cancel of both sides stay covered. | new `TestMovingPumpReview`; `TestMovingPumpStage2` |
| MP-04 nine money vouchers | No defect reproduced. Net Sale is the only sale; MOP and fleet lines only show money; actual minus billed, collection and grand total from source lines. | `TestMovingPumpStage3`, `money.test.tsx` (pass) |
| MP-05 close and correction | No defect reproduced. Missing accounts, unaccounted money, tanker difference and stale version refuse the close. A close whose posting fails part way (synthetic trigger on the stock adjustment) leaves no invoice, no stock move and the shift open; put right, it closes once. Two correction cycles each reverse and repost; after each, one live invoice, branch stock down 100 L, tankers 2,885 / 915, journals balanced, cancel reasons kept. | new `TestMovingPumpReview`; `TestMovingPumpStage4` |

Open for the owner (not changed): the Moving Pump reclose cancels the round's documents and posts
afresh (its approved stage 4 workflow, Rajan's "Yes, use them" of 31 Dec 2026). Rajan's same-voucher
rule (correct a posted sale in place) was given for Fixed Pump; whether it also applies here is his
decision, and in-place correction waits on Cursor's C-AMEND-1 either way. The sign convention
Difference = Net - Delivered - Shortage + Excess is Duet's documented default, not yet confirmed.

Checks: Moving Pump DB tests 5/5, pump and route inventory suites, vitest 733/733, tsc, eslint.
Browser walkthrough: BLOCKED here (no browser can open a local address).

## Round 2 review (review of f7fbe67f, 2 Jan 2027): MP-06 and MP-07

Kept: Tanker Detail stale-save protection, saved versus unsaved handling, stock rollback and the two
correction cycle tests (all still pass).

| Item | Reproduced on f7fbe67f | Change | Evidence |
|---|---|---|---|
| MP-06 hidden drafts, discard | Yes. The line form's Clear blanked some fields only, so a destination picked then changed, or a changed Shortage/Excess status, stayed as an unsaved draft holding the close; the money form had no discard at all (an abandoned MOP choice held the close); the blocker named the draft but could not open it. | Each tanker line form and money form has **Discard**: it drops exactly that draft and returns the form, dependent fields included, to its baseline (what the last confirmed Add left, or the defaults). It never cancels a saved line or entry and never touches another draft. The close blocker lists each draft with an **Open …** button that shows its tanker and tab, or its money voucher (the shift screen now holds the voucher tab and the money tab). | `mpdrafts.test.tsx`: transfer destination and shortage/excess discarded one at a time from the blocker; abandoned MOP choice discarded, the saved ₹300 entry kept, no request sent. |
| MP-07 late answers after switching | Yes. After switching away and back before an Add answered, the same entry was shown ready to Add again; when the first answer came, the old form wrote its own stale values over the shared draft, so the newer ₹700 stayed on screen with Close enabled. A retry after a lost answer saved a second entry (server test: 201 twice). | Drafts, baselines, Adds on their way and cancels on their way are kept by the shift screen, keyed by shift, unit and tab (or shift and voucher), so nothing moves between tankers or shifts. An answer works on what the store holds now: only fields still holding what was sent are cleared, newer typing stays. While an Add is on its way its button reads "Adding…" and is disabled, also after switching back, and the close is held. Each logical Add sends one `Idempotency-Key`; a network or server failure leaves it "Not confirmed" with **Retry**, which resends the same values with the same key. The server (`addLine`, `addEntry`) uses Common's request-key store: the same key and body answers the first id (200) and saves nothing twice; the same key with another body is refused; no key saves as before. | `mpdrafts.test.tsx`: newer entry kept and close held after a late answer; A → B → A across two tankers with a delayed answer; lost answer retried with the same key and body, then an equal entry on purpose gets a new key. `TestMovingPumpIdempotentAdds` (DB): entry retry is one entry, mismatched body refused, invalid key refused, keyless and new-key equal entries saved, transfer retry moves stock once. |

Open for the owner (unchanged): the Moving Pump reclose reverses and reposts (stage 4 workflow,
Rajan's yes of 31 Dec 2026); whether the Fixed Pump same-voucher rule applies here is his decision,
and in-place correction waits on Cursor's C-AMEND-1 either way. The difference sign convention
(Difference = Net − Delivered − Shortage + Excess) is still Duet's default, not confirmed.

Visual acceptance: NOT RUN here (no browser can open a local address; no reachable preview). On an
owner PC: `.\scripts\petro-demo.ps1` with the Moving Pump module on, then Moving Pump > Daily Update >
a day > a shift: Day Start, unit calibration, morning reading, MIS, Tanker Detail, the four tabs, the
nine money vouchers and Shift Final Reconciliation.

## Round 3 review (review of 52e87af3, 2 Jan 2027): MP-08 and MP-09

| Item | Reproduced on 52e87af3 | Change | Proof |
|---|---|---|---|
| MP-08 stale close after a balanced replacement | Yes. Adding or cancelling a tanker line did not move the shift's version (`an added line moved the version 2 to 2`), so a close sent from a reconciliation read before a shortage was replaced still matched the version and posted. The reconciliation answered no revision. | `backend/internal/mpump/lines.go`: `addLine` (line 379) and `cancelLine` (line 488) call `bumpShift` (line 395) inside the transaction that holds the shift row lock (`shiftOf` with lock), once per change; a replayed add (same Idempotency-Key) returns before it, so it moves nothing. `close.go` `shiftReconciliation` (line 176) reads the version `FOR SHARE` before the figures, so no line or entry lands between them, and answers it as `version`. Close still compares the sent version under `FOR UPDATE` (line 205) before any stock, invoice or journal. `money.tsx` `MpShiftClose`: Close is disabled while the reconciliation and the shift answer different revisions (line 407, both are read again until they match) and the close names the reconciliation's revision. | `TestMovingPumpStaleClose` (DB): add +1, replay +0, cancel +1; reconciliation version equals the shift's each time; A's close from the reviewed revision is 409 `version_conflict`, no invoice, journal, stock move or stock doc, shift still open; a close at the current revision posts once, a second is refused. Fails on 52e87af3. `mpretry.test.tsx` (MP-08): no close while revisions differ; then one close with version 3. |
| MP-09 Retry and late answers | Yes. Retry kept the alert's button live while its request was on its way (two presses, two requests); `confirm` and `fail` acted on whatever was pending for the form, so a late answer to an older send could clear or mark a newer one; a cancel with no answer released the close at once, whatever the server had saved. | `shared.tsx`: `useDraft.submit` (line 158) claims the form synchronously (`inflight`, held by the shift's store) and refuses a second send while one is on its way; each send has its own `attempt`, and `confirm`/`fail` change the form only for the send still pending; `retry` (line 167) resends the same values with the same key as a new attempt. A lost cancel (`settleCancel`, line 125) stays held (Close waits) while the line or entry is read back from the server, then says "was cancelled; nothing more to do", "still active; cancel it again if it is wrong", or that it could not be read. | `mpretry.test.tsx` (MP-09, 4): two quick Retry presses send one request and the close waits for it; a late error or success of the first send leaves the retry pending; a lost entry cancel keeps Close disabled during the read-back and reports cancelled or active. All fail on 52e87af3. |

Browser journeys: NOT RUN (no browser reaches the local app here). Owner-PC launch: `.\scripts\petro-demo.ps1`
with the Moving Pump module on (synthetic branch, tankers, fleet meter, supervisor), then Moving Pump >
Daily Update > a day > its shift. Journeys: (1) user
A opens Final Reconciliation; user B replaces the shortage line; A presses Close: refused, the screen
reads the new revision; (2) stop the server, press Add then Retry twice: one request when the server
is back; (3) stop the server during an entry Cancel: Close waits, then the saved status is reported.

Checks at this head: backend `go test ./cmd/api ./internal/mpump` pass; vitest 751 pass (80 files);
tsc, eslint and `next build --webpack` pass. Existing component fixtures now give the reconciliation's
`version` (the server always sends it); no assertion was removed or loosened.

Compatibility with the latest #126: a disposable checkout of this branch (3433f6a7 plus this handoff)
merged with duet-d3 at 0ae6340f merges with no conflict; in it `go vet`, the pump and Moving Pump DB
tests, tsc and the pump and Moving Pump component tests (64) pass. Nothing of #126 is copied here.

## Round 4 review (review of 4bfb7b91, 2 Jan 2027): MP-10 and MP-11

| Item | Reproduced on 4bfb7b91 | Change | Proof |
|---|---|---|---|
| MP-10 cancel with an unknown result | Yes. `settleCancel` could answer unknown, but both callers released the hold in `finally`, so the close opened with the cancel's outcome unknown; the hold lived in the shift screen's state and was lost on a remount; the Ready banner showed while a draft, cancel or other revision held the close. | `frontend/src/components/mpump/shared.tsx`: `useGuardedCancel` (one cancel per row, single-flight): a definite refusal releases; a lost answer reads this shift's row back; cancelled releases and refreshes once; confirmed active releases so Cancel is offered again; a failed read stays **Cancel not confirmed** with **Check status** and keeps holding the close. Cancel holds are kept outside the screen (`useSyncExternalStore`), so a tab change or remount keeps them and a late answer still settles them; a reload starts from the saved rows. Used by money entries (`money.tsx`) and tanker lines (`shift.tsx`). | `mp10.test.tsx` (cancel, 4): failed read holds across a remount, Check status settles cancelled with one cancel request; retry only after confirmed active, a double press sends one; a reload starts afresh; a tanker line cancel holds the same way. All 7 MP-10 tests fail on 4bfb7b91. |
| MP-10 close with an unknown result | Yes. A close that timed out showed **Not closed**, though it may have committed. | `MpShiftClose`: a 4xx is **Not closed** with the reason; a network error or 5xx reads this shift: closed is reported as closed; still open or in correction says so; a failed read is **Close status unknown**, with the close held and Check status, kept by shift across a remount. **Ready to close** shows only when nothing holds the close and the reconciliation is this shift's revision. | `mp10.test.tsx` (close, 3): lost reply of a committed close is reported closed with one close request and no Not closed; unknown survives a remount, then Check status reports still open; a 409 is Not closed with the server's reason. |
| MP-11 Common cancel of a Moving Pump posting | Yes. The Sales screen cancelled a bill a closed Moving Pump shift posted (HTTP 204); the shift still showed the sale. | `backend/internal/mpump/cancel_guard.go` and its registration in `plugin.go`: the Sales and Inventory screens refuse to cancel an unreversed invoice or stock adjustment of a Moving Pump close, and say to open the shift for correction or use a credit note. The shift's own correction (reversal, then a fresh posting at reclose) is unchanged. | `TestMovingPumpStage4` (DB): both cancels refused with the shift named, the bill stays posted. Fails on 4bfb7b91 with 204. |

### MP-11 against Cursor's #140 (disposable combination, not in this branch)

Combination: `/tmp/combo-fp` (#126 `0ae6340f` + #140 `40fbab9f`, see the Fixed Pump handoff section 23;
#140 is now at `6da7b50e`, which only adds the CNF voucher codes and notes)
merged with `4bfb7b91`: `dca9943c` (3 conflicts, all docs or the ownership list; Common's side kept),
then this round's changes `ea0bab72` and the consumer test `d0816931`. Patch:
`docs/handoffs/patches/MP-11-combo-140.patch`. Moving Pump's own migration 00004 is safe on #140
(it skips when the CHECK is gone; #140's `00117` already registers `mpump.shift`). All Moving Pump
DB tests pass in the combination (`go test ./cmd/api -run TestMovingPump`).

`TestMovingPumpCommonConsumer` (combination only), on a real close by the menu flow (Daily Update >
Day Start > Shift > Tanker Detail > Net Sale Qty, Pump Test, Transfer Qty > shift money > Shift Final
Reconciliation > Close shift):

- Agrees: the shift journal posts through #140's source registry; stock out is by actual litres
  (6,000 less 107 L sold and the 5 L flush = 5,888); the credit site is billed at billed rate
  (₹11,000 for 100 L at ₹110 against ₹100 actual, difference to Invoice Rate Difference); Common's
  `sales.CancelPluginInvoice` refuses the Moving Pump bill through this branch's cancel guard.
- **Missing caller 1 (Duet, once #140 is the base):** the close does not ask the credit hold; with the
  credit site blocked, its ₹11,000 credit bill still posted. #140 offers `sales.PartyCreditHold`, which
  the close can call on each credit bill without moving to `PostPluginInvoice` (#140's handoff at
  6da7b50e lists this call site). It is not in this branch's base, so it is not wired here.
- **Missing contract 2 (Cursor, only if the module moves to PostPluginInvoice):** `sales.PostPluginInvoice` moves stock by the invoiced quantity. A
  98 L bill for 100 L delivered moved 98 L (DIBRSI…, ₹10,780). Rajan's approved rule 1 bills the
  billed quantity and moves stock by actual litres, so the module cannot move to `PostPluginInvoice`
  until it offers a stock quantity apart from the billed quantity (or a "no stock move" flag with
  the module's own adjustment). Safe current behaviour: the module keeps its direct posting, with
  reversal and a fresh posting on correction.
- **Owner decision (tax class):** the fuel item reads `nil` on #140 (00122 turns a 0% item into
  nil-rated). Petrol and diesel are outside GST (VAT deposited by the OMC, Rajan 27 Dec), which
  would be `non_gst`; which class the fuel items carry is an item master decision, not coded here.
  Delivery charges: Moving Pump bills none today; when added they are taxable services, separate
  from the fuel line.
- Sign: the Net Sale difference (actual less billed) posts to Invoice Rate Difference, positive when
  actual is above billed. VAT: no dealer VAT line (OMC deposits it). Fixed Pump semantics are not
  copied: Moving Pump keeps its own six rules.

Browser journeys: NOT RUN (no browser reaches the local app here). Owner-PC route: Moving Pump >
Daily Update > a shift. Journeys: (1) stop the server, press Cancel on a money entry: Cancel not
confirmed, Close held, Check status; (2) stop the server, press Close shift: Close status unknown,
never Not closed; (3) Sales > invoices > a Moving Pump bill > Cancel: refused, names the shift.

## Round 5 review (review of 1ea068bd, 2 Jan 2027): MP-12 to MP-14

| Item | Reproduced on 1ea068bd | Change | Proof |
|---|---|---|---|
| MP-12 CI on the right base | The Backend job failed gofmt on a Fixed Pump test file: the PR run merged this branch with the old `duet-d3` head (104d2f0d), and a rerun reuses that merge. | No change here: the Fixed Pump fix is on `duet-d3` (21b6e17c, now a16dae29) and is not copied. This round's push starts a new PR run on the current base. | New PR run on this push (see the PR checks). |
| MP-13 close status across navigation | Yes. The close hold was read from a module map once, when the close panel mounted. The panel unmounts while a tanker's voucher (Tanker Detail > Transfer) is open, so a close on its way was not held when the panel came back (the new panel's mutation is idle), and an unknown result set while it was away was not seen by a mounted view. | `shared.tsx`: a per-shift close store (`useMpClose`, `setClose`, `readClose`) read with `useSyncExternalStore`: sending, checking or unknown, the note and the attempt. `money.tsx` `MpShiftClose` holds the close from the press (`sending`) until the answer or read-back, and only the latest attempt settles it. `shift.tsx`: while a close is held, Tanker Detail inputs are disabled on every view, with a note, even when the close panel is not shown. | `mp13.test.tsx` (3): a close on its way stays held in the Tanker Detail grid and in the remounted panel, a second press sends nothing, its late answer (arriving while the panel is not shown) settles it; an unknown result stays unknown across navigation and Check status settles it; two views of one shift share one close. All 3 fail on 1ea068bd. |
| MP-14 credit hold and in-place correction | On this base Common has no party credit decision and no amendment of a posted voucher. | No business change here: the close posts as before and a correction reverses and reposts (the safe behaviour on this base). Zero-only close gate and the fuel tax classification unchanged. The real callers are in the integration patch below. | See below. |

### MP-14 against Cursor's #140 (integration patch, not in this branch)

Refs and apply order: the Fixed Pump integration (`docs/handoffs/PETROLEUM-FIXED-PUMP-CORRECTION-MODE.md`
section 24: #140 `e65d6e59` + #126 `cc3a7d12` + `FP-27-combo-140.patch`), then merge this branch's
head (3 conflicts: `docs/API_ROUTES.md`, `docs/MODULES.md`, `archcheck/ownership.json`; keep the
combination's side), then `git apply docs/handoffs/patches/MP-14-combo-140.patch` (supersedes
`MP-11-combo-140.patch`).

- **Credit hold in the close's transaction** (`close.go` `postInvoice`): each credit bill (a customer
  other than the branch's summary party) asks `sales.PartyCreditHold(..., consume=true)` before it is
  written. A held customer stops the whole close (`party_credit_hold`, the customer and the reason),
  so no invoice, stock move, unit move, posting record or journal is left; a one-time override lets
  that one bill through and is used by it (bound to the invoice); concurrent closes for one customer
  are serialised by Common's row lock on the customer.
- **In-place correction** (`amend_round.go`): a reopen reverses nothing; the postings and unit stock
  stay, and the litres the shift moved are kept as a stock signature (by line content, so a delivery
  cancelled and entered again keeps its invoice). The reclose amends the same invoice
  (`sales.AmendSalesInvoice`) and the same shift journal (`ledger.AmendJournal`), shift id and round on
  each, in its own transaction. A correction that changes litres is refused (`stock_amend_missing`)
  with nothing changed, because Common cannot amend a posted stock adjustment or unit stock yet.
  The old reverse-and-repost path remains only for rounds opened before. The correction text on the
  screen says so.

Tests in the combination (all `MovingPump` DB tests pass there, 21 s):

- `TestMovingPumpCreditHoldAmend` (new): held credit site, close refused twice with nothing left
  (invoices, postings, unit moves, stock and journals unchanged); one override, the close posts and the
  override is used by that bill, none left unused; 100 L delivered, 98 L billed: invoice 98 L
  ₹10,780, stock out 100 L exactly once (invoice 98 plus the 2 L apart), branch stock 5,888; reopen
  reverses nothing; billed rate 110 to 105: same invoice number, ₹10,290, stock unchanged, one invoice
  amendment and one journal amendment with shift and round; a billed-quantity change is refused with
  nothing changed.
- `TestMovingPumpCommonConsumer`: the close of a held credit site is now refused; `TestMovingPumpStage4`
  and `TestMovingPumpReview` adapted to the kept-posting correction in the combination only.

Not covered, still open:

- A parallel two-close test for one override: NOT RUN in the module (Common's lock covers it).
- Litre corrections in place need a Common contract for amending a posted stock adjustment and the
  module's unit stock (Cursor).
- `sales.PostPluginInvoice` still moves stock by the invoiced quantity (Round 4 note); the module keeps
  its direct posting.
- Browser: NOT RUN.

CI note (Round 5): the first PR run of this round (53288682312) failed only in archcheck, `pump_handover_requests has no owning module`, a table the Fixed Pump base added (FP-26). It is fixed on `duet-d3` (`e0b04b5a`), not copied here; this push starts a run on that base.

## Round 6 (2 Jan 2027): MP-15 to MP-17

Refs: #137 `cd15a9c0` (base `duet-d3`), merged with `duet-d3` `2012c082` (Fixed Pump Round 6); #140
`25ab1d47` read only. Evidence labels: ON PR, COMBINED BUILD ONLY, BLOCKED, NOT RUN.

| Item | Label | Change | Proof |
|---|---|---|---|
| MP-15 real values kept | ON PR | Reopen reverses nothing any more (`reverseRound` removed): the shift's invoices, journal, stock and unit moves stay posted and linked, and the round records two signatures, the litres moved and everything posted (`correction_mode.go` `keepRound`). Every change to a shift in a kept round runs `checkKept` before commit (from `h.tx`): a change of litres is `409 stock_amend_missing`, any other change of what was posted is `409 amend_pending` on this branch; nothing is kept. `POST /mpump/lines/{id}/correct` changes a posted delivery's rates and billed figures on the same line in one step (so its key, litres and invoice stay). The reclose of a kept round posts nothing here. The shift answers `correctionSave {supported, reason}`; the screen shows it and offers Correct rate only where supported. A stock-out the stock engine refuses now answers `409 short_stock` (was 500). Rounds opened before this change keep their reversed postings and post afresh. | `TestMovingPumpCorrectionKept` (DB): 100 L actual, 98 L billed at ₹110 is one invoice of 98 L for ₹10,780; 100 L (+20 L of two other bills) leave stock once; ₹220 rate difference on the shift journal; every tanker's Net Sales − Delivered − Shortage + Excess is 0; reopen keeps the 3 invoices and stock; cancel of the delivery, a new shortage, a money entry, a rate correction and 98 → 90 L billed are each refused with no line changed; reclose posts nothing, no invoice cancelled, journals balanced. `TestMovingPumpReview`, `TestMovingPumpStage4` updated (correction keeps postings). `mp15.test.tsx` (2): guard shown and no Correct rate without support; with support, one request with the corrected rates. |
| MP-15 in place over Common | COMBINED BUILD ONLY | Patch `MP-15-combo-140.patch`: `amendSupported` true; the reclose amends the same invoices (`sales.AmendSalesInvoice`) and the shift journal (`ledger.AmendJournal`) in place (`amend_round.go`). An invoice is compared by its posted line (litres and line amount), not the rounded total; after amending, the stored line must equal the shift's bill to the paisa, or nothing is kept (`invoice_amend_mismatch`). A correction that would leave a posted journal with no lines is refused at once (`journal_amend_empty`; Common refuses an empty journal). A change of litres is refused at once (`stock_amend_missing`); Common has no contract to amend a posted stock adjustment or a unit's stock. | `TestMovingPumpCreditHoldAmend`: 110 → 105 on the same line gives ₹10,290 on the same invoice id and number, stock unchanged, one invoice and one journal amendment; cancel of the posted delivery and 98 → 90 L are refused at once with nothing changed, and the shift recloses. `TestMovingPumpAmendInPlace`: 1 L at ₹100.10 → ₹100.40 (both ₹100): same invoice, line ₹100.40, one amendment, stock unchanged; the empty-journal correction refused, the shift recloses with the same invoice. Journals balanced throughout. |
| MP-15 98 → 90 → 95 | BLOCKED | Needs Common to amend a posted stock adjustment and unit stock (owner: Cursor, #140). Refused at the first step, before anything changes. | As above. |
| MP-16 credit and payment terms | ON PR (due date); COMBINED BUILD ONLY (credit decision) | A credit customer's bill is due after its credit days (customer master); the branch's summary party and zero-day customers are due the same day. In the patch the close asks `sales.PartyCreditHold` per credit bill in its own transaction, after locking the credit customers' rows in one order, so a close and another credit bill wait for each other instead of deadlocking, and one one-time override is used once. Actual litres leave stock and billed litres are invoiced (unchanged rule). | ON PR: 15-day bill due +15, zero-day and summary party +0. COMBINED: a held customer's close refused twice with nothing posted; with one override the shift's close and a Common credit bill to the same customer run at once: exactly one passes (both orders seen over 3 runs), one override used, the refused one posts nothing and closes after a second override. |
| MP-17 close confirmation | ON PR | A closed answer reads the shift back and a closed or newer read-back is put into the shift's cache at once (`put`); the close stays held (`confirming`) until the screen shows that revision; `useMpCloseRelease` in the shift screen releases it on every tab; Close and Ready still wait for the reconciliation of the same revision. | `mp17.test.tsx` (5): closed answer with a slow refresh (no second Close, no Ready, one POST); lost answer read back closed with failing refreshes; 409 frees the close with its reason; a newer open revision holds Close until shift and reconciliation are both that revision; another shift is not held. `mp13`, `mp10` (late answer, remount, unknown) still pass. |

Apply order for the combined build: `git checkout 25ab1d47`; `git merge <#137 head>` taking #140's side
in the Common files and joining `ownership.json`; `git apply docs/handoffs/patches/FP-28-combo-140.patch`;
`git apply docs/handoffs/patches/MP-15-combo-140.patch`; regenerate `docs/API_ROUTES.md` and
`docs/MODULES.md` (`go test ./cmd/api -run TestRouteInventory -update`, `go test ./internal/archcheck
-run TestModulesDocDiagram -update`). Checked locally on tree `686703b6`. In the combination all
`TestMovingPump*`, `TestPump*`, `TestBusinessModules` and `TestModules*` DB tests pass (70 s); pump and
Moving Pump screen tests 100/100; archcheck keeps the three known `upward-call` findings (Cursor).

NOT RUN: browser walkthrough (the remote browser cannot reach a local server).

## Round 7 (2 Jan 2027): MP-18 to MP-20

Reviewed head `5f641ca1`; refs read first: this branch, `duet-d3` `4fb392f7` (merged in), #140
`25ab1d47`. Labels: ON PR, COMBINED ONLY, BLOCKED, NOT RUN.

| Item | Label | What changed | Proof |
|---|---|---|---|
| MP-18 serialized line correction | ON PR (locking, version, round, key, refusals); COMBINED ONLY (a correction that saves, its replay and the race) | `correction_mode.go` `correctLine`: reads only the line's shift id, locks the shift (`shiftOf … FOR UPDATE`, the order every shift change uses), then rereads the line `FOR UPDATE` with `shift_id` = that shift. The request must name `version`, `round` and `requestKey`; a version or round that moved is `409 changed_meanwhile`; a cancelled or non-delivery line `not_correctable`; a round whose postings were reversed (legacy) `not_kept_round`; a closed shift `not_in_correction`. The key is bound to the operator and a SHA-256 of the payload in `mpump_line_corrections` (module migration `00005`, module 0.5.0, RLS like the other module tables): the same retry answers the stored result once (`replay: true`, no version step); another payload or operator `409 request_conflict`. The line update must touch exactly one row (`row_changed`), and the line, the version step, the key record and the audit commit in one transaction. | ON PR: `TestMovingPumpCorrectionKept`: no key, an older version and another round refused with no record and no line change; a reversed round `not_kept_round`; the reclosed shift `not_in_correction`. COMBINED: the same test continues (`combinedLineCorrection`): two corrections at once on one version, exactly one 200 and one 409; the winner sent again answers `"replay":true` with the version unchanged; the same key with another rate is `request_conflict`. |
| MP-19 UI matches authorization | ON PR | `shift.tsx` `DeliveryCorrect`: offered on `mpump.shift` EDIT (not CREATE); the rate type lists Manual only with APPROVE; the line's own rate types (day, up, down) are kept and sent as such, with the rate only for Manual; billed litres shown locked with the reason; the body carries `version`, `round` and a key kept for Send again after a lost answer and dropped after a refusal. | `mp19.test.tsx` (4): create-only sees no Correct rate; EDIT without APPROVE keeps Up/Down, has no Manual, litres locked, sends day with no manual rate; lost answer then Send again with the identical body; a stale version refused and the next Save uses a new key. `mp15.test.tsx` updated. |
| MP-20 save matches reclose | ON PR (read errors); COMBINED ONLY (the dry run) | `amendedJournalExists` returns its read error instead of false. Combination: `checkKept` runs the reclose's own amendment (`amendRound`) on the final plan inside a savepoint and rolls it back, so a change the reclose would refuse (an invoice that cannot read the billed amount, a journal the first close did not post, a journal left with no lines, a reclass Common refuses) is refused at save with nothing kept, and a saved change always recloses. | COMBINED: `TestMovingPumpAmendInPlace`: billing ₹100.00 for 1 L sold at ₹100.40 is refused at save ("journal the first close did not post"); 1 L at ₹100.10 → ₹100.40 on the same invoice; the empty-journal case still refused at save. `combinedLineCorrection`: 100 L actual, 98 L billed, ₹110 → ₹105: the same invoice id and number now ₹10,290 for 98 L, due in 15 days, one amendment, stock unchanged, Net Sales − Delivered − Shortage + Excess 0, journals balanced. `TestMovingPumpCreditHoldAmend` (concurrent credit bill) passes with the key. |

Integration patch `docs/handoffs/patches/MP-18-combo-140.patch` supersedes MP-15. Apply order: #140
`25ab1d47`, merge #126 head, apply `FP-31-combo-140.patch`, merge this branch's head (keep both
sides' keys in `ownership.json`; keep the combination's `API_ROUTES.md` and `MODULES.md`), apply this
patch, then regenerate with `go test ./internal/archcheck -run TestModulesDocDiagram -update` and
`go test ./cmd/api -run TestRouteInventory -update`. COMBINED ONLY: `TestMovingPump*`, `TestPump*`,
`TestBusinessModules`, `TestModules*` pass (123 s).

BLOCKED (owner Cursor): a litre correction (billed or actual quantity, flush, shortage, excess) needs
a Common contract to amend a posted stock adjustment and the unit's stock; until then it is refused
(`stock_amend_missing`). Browser: NOT RUN.

## Round 8 (2 Jan 2027): MP-21 and MP-22 (reviewed head d2cb9baa)

Refs read first: this branch `d2cb9baa` (no commits since), `duet-d3` `4991b4ae` (merged in).
Labels: ON PR, COMBINED ONLY, BLOCKED, NOT RUN.

| Item | Label | Change | Evidence |
|---|---|---|---|
| MP-21 one snapshot per delivery correction | ON PR (form, voucher version, request identity); COMBINED ONLY (the saved replay) | `shift.tsx` `DeliveryCorrect`: the correction captures the shift version, round and the line's figures when editing starts, in page memory by shift and line (`shared.tsx` corrections store), and the voucher read now carries its version and round (`lines.go`), which must agree with the shift before a correction starts. A first Save on a shift saved since sends nothing. The first send freezes the whole request (body, version, round, key); Send again sends it exactly, also after a refresh, a tab change or a remount; a double press sends once. Editing, sending and unknown corrections are listed with the shift's unsaved work, so they hold the close; Back drops only an unsent one; nothing changes while a close is held. `correction_mode.go`: the request identity is what the correction changes, without the version and round, so a retry of a saved correction answers its result instead of `request_conflict`; the version and round are still checked for a correction not yet saved. | `mp21.test.tsx` (MP-21, 5): stale first Save blocked with no POST; lost answer, refresh to v5 and remount, Send again with the same body (version 4) and key, one press one POST; unsaved and unknown corrections hold the close, Back refused while unknown; close held freezes Send again; voucher and shift at different versions offer no correction. Combination: the saved correction sent again with a newer version answers `replay` with the version and the audit count unchanged; the reclose amends the same invoice to 98 L × ₹105 = ₹10,290, no stock move, one amendment, difference 0 (MP-18/MP-20 checks kept). |
| MP-22 manual pricing and branch rights | ON PR | Rights are read for the shift's branch in rendering and on submit. Without APPROVE a manual rate already on the line is kept and shown locked (both sides, or the manual side of a mixed line while the day side may change); day pricing is never put in its place. The server accepts a manual rate sent back unchanged without APPROVE and refuses a new or changed one; APPROVE at another branch does not count. Billed litres stay locked until Common amends stock. | `mp21.test.tsx` (MP-22, 3): manual/manual ₹110 kept in the body; mixed line keeps manual ₹110, billed side Upward; APPROVE only at branch B leaves the manual side locked at A, EDIT only at B offers nothing at A. `TestMovingPumpCorrectionKept`: EDIT only, manual ₹110 kept → passes pricing (refused as `amend_pending` on this branch); manual changed to ₹105 → 422; APPROVE at a second branch → 422. Combination: EDIT only, manual ₹105 kept → 200. All 8 new UI tests fail on `d2cb9baa`, the server test fails on it with 422. |

Integration patch `docs/handoffs/patches/MP-21-combo-140.patch` supersedes MP-18. Apply order: #140
`25ab1d47`, merge #126 head, `FP-33-combo-140.patch`, merge this branch (keep both sides' keys in
`ownership.json`), `git apply`, then regenerate the module diagram and the route inventory. Checked
with `git apply --check` on that merge. COMBINED ONLY: `TestMovingPump*`, `TestPump*`,
`TestBusinessModules`, `TestModules*` pass (125 s).

Browser with two tabs and branch rights: NOT RUN (the remote browser cannot reach a local app here).

## Round 9 (3 Jan 2027, MP-23 and MP-24, reviewed head 06dcb9ae)

Refs read first: `duet-petroleum-moving-pump` `06dcb9ae`, base `duet-d3` now `834eaa68` (FP-35, FP-36),
merged in (`Merge duet-d3 834eaa68`, one conflict in the generated `docs/API_ROUTES.md`, regenerated).
Kept from Round 8: the frozen first request, the branch-specific manual-rate protection, the locked
billed quantity and the voucher/shift snapshot check. Labels: ON PR, COMBINED ONLY, BLOCKED, NOT RUN.

| Item | Label | Change | Evidence |
|---|---|---|---|
| MP-23 a held delivery correction is reachable and isolated | ON PR | `shared.tsx`: `MpCorrection` records company, branch, tanker, tab and line; `correctionKey` scopes it by shift, tanker, tab, line, company, operator and correction round; `ownCorrections` keeps another operator's kept correction out of this operator's close hold and view (it stays in memory as it was, and starting one never replaces it). `shift.tsx`: Open from the close list goes to the tanker, the Net Sale Qty tab and the row (focused). `CorrectionRecovery` lists this operator's corrections that cannot be reached on screen (earlier round, no answer, edit right withdrawn, shift no longer in correction) and settles each by its exact key with the new `GET /mpump/lines/{id}/correction-status` (view right at the shift's branch, the operator's own record): found says saved (and in which round); a moved version or round or an inactive line says not saved and cannot be; otherwise not known yet and the hold stays; a correction never sent is discarded. Tanker edits (`CREATE`), close and reopen (`APPROVE`) and the correction (`EDIT`) use the rights at `shift.branchId`. | `mp23.test.tsx` (6): another operator's unknown round-2 correction neither holds nor shows for a second operator in round 3 and survives the second operator starting one; two tankers with a pending line each, Open goes to TB, Net Sale Qty and row l2; an earlier round's unknown correction settled as not saved by key, close freed; edit right withdrawn, settled as saved by the status read; a line no longer active settles as not saved and one never sent is discarded, nothing sent; rights only at another branch give no tanker edit, no correction, no reclose and nothing sent. All six fail on `06dcb9ae` (the key helper and the recovery do not exist there). `TestMovingPumpCorrectionKept`: the status endpoint finds the operator's record, answers not found with the shift's version and round for an unknown key, and shows another operator nothing. |
| MP-24 round and replay semantics | ON PR (checked with synthetic stored records); COMBINED ONLY (real save, reclose, reopen) | `correction_mode.go`: the current round is read, under the shift's lock, before the replay check. A retry is the same request only for the same operator, line, figures and the round it was saved in (`request_conflict` otherwise); a key saved in an earlier round answers `409 earlier_round` naming both rounds, with nothing changed, and the screen drops that correction with the message. A record stored before Round 8 (identity with version and round) is still recognised by that legacy identity, so its genuine retry is a replay, not a conflict. | `TestMovingPumpCorrectionKept` (ON PR): a synthetic record with the Round 7 identity is replayed once (200, `replay: true`) with no new audit row, version or record (fails on `06dcb9ae` with `request_conflict`); with the shift emulated in round 2 the round-1 key answers `earlier_round` and, sent as round 2, `request_conflict`; nothing changes. COMBINED ONLY (`combinedLineCorrection`): after the reclose that amends the same invoice to 98 L × ₹105 = ₹10,290 (kept), the shift is reopened into round 2 and the saved round-1 key answers `earlier_round` with no version, audit, amendment or invoice change; its status shows saved in round 1, now round 2. Same-round replay after a newer version still answers the saved result once. |

### Integration patch `docs/handoffs/patches/MP-23-combo-140.patch` (supersedes MP-21)

Apply order: #140 `25ab1d47`, merge #126 head, `FP-35-combo-140.patch`, merge #137 head (union of
`ownership.json` keys; take the merged side of the generated docs), `git apply`, regenerate the module
diagram and the route inventory. Checked with `git apply --check`. COMBINED ONLY: `TestMovingPump*`,
`TestPump*`, `TestBusinessModules`, `TestModules*` pass (133 s).

Checks on this head: vitest 839 (full run), eslint and tsc clean, `go test ./...`, DB `TestMovingPump*`,
`TestPump*`, `TestBusinessModules`, `TestModules*` pass (100 s).
