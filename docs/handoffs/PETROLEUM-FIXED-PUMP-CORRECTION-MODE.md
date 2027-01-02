# Petroleum Fixed Pump: Correction Mode rework

Rajan's prompt "DUET — PETROLEUM FIXED PUMP COMPLETE CORRECTION MODE REWORK" (31 Dec 2026), after a
second read-only inspection of the old Shivagro ERP with a shift opened in Correction Mode, and his
instruction to verify on four levels: screens and forms, business logic, accounting integration and
the correction lifecycle. Demo only: PR #126, branch `duet-d3`, base `demo`. Synthetic data only;
nothing was entered on the live ERP or on app.spjlive.com.

Earlier work stays as it was (see PETROLEUM-FIXED-PUMP-ANALYSIS.md for the 16 screens and decisions
1 to 7, A to G). Everything here is forward only: pump migration `00005_correction_mode.sql`,
module version 1.4.0; rows saved under schema 4 keep their values.

## 1. Gap closure matrix

| # | Gap in the review | What #126 has now | Level |
|---|---|---|---|
| 1 | Shift Details editable in correction, four totals typed by the corrector | Day fields read only; supervisor, start and end in Shift Details (supervisor required to close on a Day Start day); the four totals keep the calculated figure, a declared figure needs a reason and approve right, is audited with the value it replaced and blocks the close until the entries meet it; Collection and Grand Total always calculated; Update, Cancel, Clear | L1, L2 |
| 2 | One status across screens; Correction against Closed | States Open, Closed, Correction, Reclosed, Reversed on the shift, the reconciliation and the history; every screen reads `status`/`state` from the server | L1, L4 |
| 3 | Nozzle Sale editable in correction | A shift in correction edits closing, test, company amount and DSM like an open one; meter continuity and test limits are the existing checks; the history keeps totals before and after; stock posts once per round (the reopen returns it) | L1, L2, L4 |
| 4 | Sales By MOP entry form and 26 modes | Transaction modes per branch: tender (cash, UPI, card, fleet, ledger), adjustment (income or expense account) and allocation (filled from its own screen), with receipt and payment flags; "Add the standard list" adds the generic modes; an allocation mode typed in Sales By MOP is refused; an adjustment mode saves as its adjustment | L1, L2, L3 |
| 5 | Four rate types; qty and amount both ways | Day Rate, Upward Rounding, Downward Rounding, Manual Rate (needs the approve right) on Credit Customer, Fleet Sale Customer, Own Party and Apna Card Reconcile; the rate is read only unless manual; litres (3 dp) or amount (2 dp) works out the other; old `pump`/`customer` slips keep their type | L1, L2 |
| 6 | Credit sale to manager, supervisor, DSM, driver, employee | Credit Customer has six categories; the Particular is a dependent list (staff roles), off until a category is chosen and cleared when it changes; vehicle max 15, challan max 50 | L1, L2, L3 |
| 7 | Fleet card number and name typed freely | Card number (20) and printed name (50) typed on the shift; a new customer card is recorded in Fleet cards as not yet checked (audited, flagged on the master); a name that differs from the master is refused; an own card must already be an own card | L1, L2 |
| 8 | Own Party and Apna Card Reconcile | Each reconcile line names its own draw, a category (six plus Transaction Mode) and its particular, same product; drawn, reconciled and remaining shown; over-reconcile refused; a draw not fully reconciled stops the close; no extra stock or sale | L1, L2, L3 |
| 9 | DSM Shortage categories, remarks 250 | Five person categories; remarks optional up to 250; no payroll deduction (C-PAY-1) | L1, L2 |
| 10 | Shift Expenses two levels | Expense head and its particulars as a company master, each particular with its active expense account; dependent dropdown on the shift | L1, L2, L3 |
| 11 | Credit Receipt categories | Six categories plus a receipt-eligible transaction mode; a customer's receipt is a Common receipt (allocation through Common), a staff member's comes off Salary advances | L1, L2, L3 |
| 12 | Payment Made not suppliers only | Customer, supplier and the five staff categories plus Mode of Payment (payment-eligible modes); posts to the party's own account | L1, L2, L3 |
| 13 | Net Loading entry against accounting | Net Loading lines: card from the fleet sale, amount the oil company records (no more than the sale), transaction mode, remarks 250; linked to the source sale; settlement status and difference shown; no posting of its own | L1, L2, L3 |
| 14 | Shift Final Reconciliation | Read only: four totals, ten groups shown side by side (never summed into one figure), product and nozzle totals, cash into the drawer against non-cash, company against calculated, expected and counted cash, open problems, vouchers posted, history, Close or Reclose when nothing stops it, Print or save as PDF | L1, L2 |
| 15 | Correction lifecycle | Reopen with a reason (day approve right): receipts, invoices with their stock and the shift journal are cancelled on today's date, links cleared; corrected; reclosed under the next round's keys; audit and history of each round | L4 |
| 16 | Rounding threshold configurable | `rounding_limit` on the branch setup (₹10 unless set) | L2 |

## 2. Implementation summary

- Backend (`backend/internal/pump`): `lifecycle.go` (reopen, snapshots, history), `declared.go` (declared
  totals), `masters.go` (staff roles, people lists, expense heads, standard modes, `fuelCalc`),
  `correction.go` (`takeBack` shared by take back and reopen), `fleet.go` (typed cards, linked lines,
  Net Loading), `mop.go` (mode kinds, reconciliation), `journal.go` (new postings, round-aware source),
  `posting.go` (round keys, staff slips, mode accounts), `shifts.go` (categories, rate types, states).
- Frontend (`frontend/src/components/pump`): `correction.tsx` (rate fields, person pick, declared
  totals, history, staff roles and expense head pages, expense pick), `shared.tsx` (calls), `pump.tsx`
  (shift forms, transaction modes, fleet sections, Final Reconciliation, reopen and reclose actions).
- New pages: `pump/staff-roles`, `pump/expense-items`; menu "Petroleum masters" lists them.
- New routes: `POST /pump/shifts/{id}/reopen`, `PUT /pump/shifts/{id}/declared`, `POST /pump/mops/standard`,
  `GET|PUT /pump/staff-roles`, `GET /pump/people`, `GET|PUT /pump/expense-items`.

## 3. Migration summary (pump 00005, forward only)

| Change | Old rows |
|---|---|
| `pump_shifts.status` adds `correction`; `correction_round` | unchanged (round 0) |
| `pump_shift_corrections` (round, reason, before, after, who, when) | new |
| `pump_shift_declared` (field, amount, reason, who, when) | new |
| `pump_staff_roles` (branch, employee, role) | new |
| `pump_expense_items` (head, particular, expense account) | new |
| `pump_mops` kinds `adjustment`, `allocation`; `source`, `receipt`, `payment` | tender modes take receipts |
| `pump_branches.rounding_limit` | ₹10 |
| `pump_adjustments.mop_id`, kind `mop` | unchanged |
| `pump_credit_slips` rate types day/up/down/manual, `category`, `employee_id`, customer optional, challan 50 | category `customer` |
| `pump_fleet_cards.verified` | true |
| `pump_fleet_lines` kind `netload`; `rate_type`, `category`, `customer_id`, `employee_id`, `mop_id`, `source_id`; remarks 250, challan 50 | new rules on reconcile lines added NOT VALID |
| `pump_cash_lines` `category`, `mop_id`, `expense_id`; remarks optional up to 250; party payment to customer or staff | unchanged |

The down migration restores schema 4 and drops only rows schema 4 cannot hold (Net Loading lines,
adjustment and allocation modes, staff credit slips, staff receipts and payments).

## 4. Accounting posting matrix

| Entry | Posts at close | Notes |
|---|---|---|
| Nozzle and summary sale | Sales invoice to the summary party (Common engine), stock out | as before |
| Credit Customer, customer | Sales invoice to the customer | as before |
| Credit Customer, staff | Sales invoice to the summary party; journal Dr Salary advances, Cr summary party | Duet default |
| Tender (cash, UPI, card, fleet, ledger) | Common receipt into the mode's account (or the branch setup account) | as before |
| Sales By MOP adjustment mode | Journal Dr/Cr the mode's income or expense account against the summary party | positive: collected less |
| Fleet Sale Customer | Common receipt into fleet card clearing | as before |
| Fleet Sale Own Party | Journal Dr fleet card clearing, Cr own card account | counts as tendered for the sale |
| Apna Card Reconcile | Journal Dr mode account / customer receivable / Salary advances, Cr summary party | settles the own-card fuel's sale; no stock |
| Cash Loading | Journal Dr cash, bank or the mode's account, Cr fleet card clearing | as before |
| Net Loading | nothing | the fleet sale's receipt already counts the fuel |
| Credit Receipt, customer | Common receipt (allocation through Common) | mode's account when named |
| Credit Receipt, staff | Journal Dr drawer or mode account, Cr Salary advances | |
| Payment Made | Journal Dr supplier payable / customer receivable / Salary advances, Cr drawer or mode account | |
| Shift Expenses | Journal Dr the particular's expense account, Cr drawer | |
| DSM Shortage | Journal Dr Salary advances, Cr drawer (after a second person approves) | no payroll deduction (C-PAY-1) |
| Reopen | Superseded by FPR-01 (section 16): a reopen cancels nothing; the posted invoices, receipts, stock and journal stay | — |
| Reclose | Superseded by FPR-01: posts nothing; checks first that the recorded postings still stand (FPR-04) | no duplicate voucher |

## 5. Common master dependency matrix

| Need | Common master used | Gap |
|---|---|---|
| Customers, suppliers | Common `customers`, `suppliers` | none |
| Staff for categories | Common `employees` + pump `pump_staff_roles` | Common has free-text designation only; a Common role master would replace the pump list |
| Expense ledgers | Common chart (`accounts`, nature expense) | pump keeps the head and particular names only |
| Transaction mode accounts | Common chart (cash and bank group; income or expense for adjustments) | none |
| Receipts, invoices, journals | Common engines (`postReceipt`, invoicer, `ledger.PostJournal`) | cancel inside another transaction still through the C-REV-1 adapter |
| Staff receivable | Common Salary advances key | journal lines carry no employee party (Common journal parties are customer or supplier only) |
| Payroll deduction of shortages | none | C-PAY-1 open |
| Party credit holds | Common C-HOLD-1 | as before |

## 6. Validation matrix (server)

| Field or rule | Check |
|---|---|
| Reopen reason | 3 to 250 characters |
| Reopen allowed | closed, day open, latest standing shift, cash not yet taken by the day manager, today's period open |
| Declared total | amount, reason 3 to 250, approve right; close waits until it meets the entries |
| Rate type | day, up, down, manual; manual needs approve right; litres 3 dp, amount 2 dp; both given must agree within 0.001 L at the rate plus a paisa |
| Vehicle / challan | 15 / 50 characters; challan once per branch |
| Card typed | number 4 to 20, name up to 50; name must match the master; own card must be in the master as own |
| Category and particular | category offered by that screen; particular in that category's list on the shift day |
| Apna Card Reconcile | linked to an own draw, same product, no more litres or amount than the draw; full reconcile to close |
| Net Loading | linked to a fleet sale, receipt-eligible mode, no more than the sale |
| Transaction modes | receipt or payment flag for the screen; allocation not typed in Sales By MOP; adjustment needs an income or expense account |
| Remarks | up to 250 on fleet and cash lines |
| Expense particular | active, its account an active expense account |
| Rounding off | up to the branch's limit |

## 7. Unit test results

- `go test ./internal/pump` : `TestFuelCalc` (17 cases: rate types, rounding, litres from amount, manual right, rate change), reconcile and density tests: pass.
- Frontend: `correction.test.tsx` (rate helpers; reopen with reason; shift in correction recloses; Particular waits for its category), `pump.test.tsx`, navigation: 71 files, 710 tests pass; `tsc` and `eslint` clean.

## 8. Integration test results (synthetic data, isolated PostgreSQL)

- `TestPumpCorrectionMode`: masters (standard modes once, staff roles, people lists, expense heads), credit to a driver at a manual rate from an amount, Sales By MOP with an adjustment mode, an allocation mode refused, Credit Receipt from a driver, Payment Made to a customer by PhonePe, a Shift Expense by particular, declared totals blocking then allowing the close, journal lines checked one by one.
- `TestPumpFleetCards` (updated): typed cards, unknown own card, name mismatch, over-reconcile, reconcile linked to the wrong line, Apna Card Reconcile postings, Net Loading without posting.
- `TestPumpSalesMOP` and the earlier pump suites: pass.

## 9. Correction lifecycle evidence (`TestPumpCorrectionMode`)

1. Close: 3 invoices posted (summary, customer slip, staff slip); journal lines as in section 4; ledger balanced.
2. Reopen without a reason: refused. Reopen with "Customer slip c-2 was 12 L, not 10 L": state Correction, round 1; all 3 invoices cancelled; tender receipt cancelled; links cleared; no live shift journal; stock back to 5,000 L; ledger balanced; history row with the 3 invoice numbers before.
3. Reopen again while in correction: refused.
4. Correct the slip to 12 L and the summary to 78 L; reclose: state Reclosed; 3 invoices posted again and 3 stay cancelled (no duplicates); the slip billed at ₹1,080; one live shift journal; stock 4,900 L; ledger balanced; history row with "after".
5. Audit trail: two declared-total changes, the reopen and the reclose.
6. A later shift opened: reopen refused ("opened after this one").

## 10. Screenshots

Not taken: this environment has no headless browser and the cloud browser cannot open a local
address. The screens are covered by the component tests in section 7; Rajan's walkthrough on his PC
(synthetic company) is the visual check.

## 11. Assumptions and owner decisions

Duet defaults (not Rajan's words), each easy to change:

1. Own-card draws count as tendered for the sale; Apna Card Reconcile lines settle the summary party (cash portion into the drawer).
2. Credit to staff, and receipts from staff, go through Salary advances; payment to staff too.
3. A declared total never posts; the close waits until the entries meet it.
4. (Revised with the Day-level round, section 13) A shift reopens even after the day manager has taken its cash: that handover is kept in the round's record, removed from the shift, and the cash is handed over and counted again before the day closes.
5. Superseded (FPR-01, section 16): a correction neither reverses nor reposts; the posted vouchers stay until C-AMEND-1 amends them in place on the pump day.
6. A credit slip's amount rounds to the rupee like every invoice; litres keep 3 decimals.
7. Upward and Downward Rounding go to the next or previous whole rupee; after a rate change inside the shift, the rate in force now is rounded.
8. Adjustment modes are not capped; only Rounding Off without a mode keeps the branch limit.
9. The standard list holds generic names; branch-specific modes (Cash Hariharganj Office, Cash Loading BPCL) are added by each branch.

Owner decisions still open: none new. C-PAY-1 (payroll deduction), C-HOLD-1 and bill-wise allocation of Payment Made stay with Common.

## 12. Handoff

- Run: `SPJ_REQUIRE_DB_TESTS=1 go test ./cmd/api -run 'Pump'` and `go test ./internal/pump`; frontend `npx vitest run src/components/pump`.
- Masters to set per branch before a walkthrough: Transaction modes (Add the standard list, then accounts for adjustment modes), Pump staff roles, Expense heads, Fleet cards (own card account).
- Day boundary: 06:00:01 to 05:59:59 is stored to the second; first and last shift take the day's start and end, so there is no one-second gap.
- Moving Pump stays on hold and untouched; H&T and Warehousing code unchanged.

## 13. Day-level screens in Correction Mode

Rajan's yes of 31 Dec 2026 ("Haan, karo") to reviewing the four Day-level screens (Day Start, Tank
Position, Meter Reading, MIS Report) the same way. Forward only: pump migration
`00006_day_correction.sql`, module version 1.5.0; days saved under schema 5 keep their values.

### Gap matrix

| Level | Gap found | Closed by |
| --- | --- | --- |
| L1 Screens & Forms | A closed day's message said "open a correction" but no day correction existed | Day Start (Past Days Records) has Reopen for correction on the latest closed day, Correct on a day in correction, and the day's correction history |
| L1 | Day state not shown beyond Open or Closed | Every Daily Update screen and Shift and day closing show Open, Closed, Correction (round n) or Reclosed |
| L1 | MIS narration and remark editable on a closed day, with no audit | MIS is locked on a closed day and opens in correction; each save is audited with the previous text |
| L2 Business Logic | No way back into a closed day | Reopen needs a reason (3 to 250 characters), Day Approve right, the latest day only (refused when a later day exists), an open accounting period |
| L2 | A day in correction could take new shifts | No new shift opens on it; its shift count stays; meter openings stay on the shift once it has opened |
| L2 | Day Start header and tank position edits kept no previous values | Their audits now hold the previous values and the day's status |
| L3 Accounting | Day screens post nothing; an approved tank dip keeps its own stock adjustment; day close posts nothing | Unchanged; a shift's correction round keeps its posted vouchers (FPR-01) |
| L4 Correction Lifecycle | A shift could not be reopened after the day closed: day close needs the day manager's count, and shift reopen refused once cash was counted | Day reopen, then shift reopen with the day handover kept in the shift round's record; reclose needs a fresh closing dip and a fresh count by the day manager |

### Lifecycle evidence (`TestPumpDayCorrection`, synthetic data)

1. Day with one shift, 100 L at ₹90 all cash; reopening an open day is refused ("still open").
2. Shift closed, closing dip, density, measure check, day manager counts ₹9,000; day closed (state Closed).
3. On the closed day: MIS, tank position and meter reading refused ("reopen it for correction"); shift reopen refused ("reopen the day").
4. Reopen without a reason: 422. Reopen: state Correction, round 1, history holds the day before. Second reopen refused; new shift refused ("opens no new shift").
5. Day Start header corrected to another manager (audit with previous values, status correction); a second shift refused; MIS corrected (audited).
6. Shift reopened though its cash had been counted: the day handover leaves the shift and stays in the round's record.
7. Day close refused while the shift is in correction; shift reclosed; day close refused without a new closing dip, then refused until the day manager counts the cash again; then closed: state Reclosed, history holds before and after.
8. Ledger balanced; one posted summary invoice; stock 4,900 L. A later day stops another reopen ("started after this one").

Frontend: `daycorrection.test.tsx` (state names, reopen only on the latest closed day with its reason, correct a day in correction with its history, MIS locked when closed and open in correction).

Checks run locally: `go test ./cmd/api -run 'Pump|Module|Plugin'`, readiness, release, roles, regression and backup suites; route inventory and module diagram regenerated; `tsc`, `eslint`, `vitest src/components/pump`. Recovery runs in CI only.

## 14. Deep correction pass (Rajan's review of 31 Dec 2026)

Branch `duet-d3`, PR #126 (Draft, base `demo`). Synthetic data only; no live ERP data touched.
Status words: **Verified** = implemented and covered by a DB integration or frontend test that
passes; **Awaiting environment** = implemented, but the check needs a browser or device this
environment does not have; **Blocked** = waits on an owner decision or on Common work.

### 14.1 Traceability matrix

| # | Requirement (review section) | Code | Test | Status |
|---|---|---|---|---|
| 3 | Shift Details editable in Correction (pump.tsx ShiftHeaderCard) | `pump.tsx`, `shiftrec.go` | `pump_daily_db_test` header save; vitest pump | Verified |
| 3 | One state name: Open, Closed, Correction, Reclosed, Reversed with round | `shiftStateName`, Shift Sale Records `state (round n)` | `TestPumpCorrectionMode` (State = Reclosed, round 1) | Verified |
| 3 | No duplicate reopen; reason; who/when; version bump | `lifecycle.go` (row lock, status check) | reopen twice → 409; reason < 3 → 422 | Verified |
| 4.1 | Day 06:00:00 start-inclusive, next 06:00:00 exclusive; first shift at day start, next at previous end | `daystart.go`, `shifts.go` | `pump_daystart_db_test` | Verified |
| 4.1 | Day close refuses gaps or overlaps between shifts | `dayCoverage` (`shiftrec.go`), `closeDay` | Pump DB suite | Verified |
| 4.1 | Protected Day Start fields refused (not ignored) once shifts exist; rate snapshot kept | `lockedHeader` (`daystart.go`), form `locked` | Pump DB suite | Verified |
| 4.2 | Checked or approved morning dip: new dip or stock refused, ATG and density still editable | `tankpos.go` | `TestPumpDailyUpdate` | Verified |
| 4.3 | MIS follows reclosed shifts | `dayMIS` reads closed shifts live | existing MIS tests | Verified |
| 4.4 | Day close: no shift in Correction, closing dip after the reclose | `closeDay` | `TestPumpDayCorrection` | Verified |
| 5.1 | Register Nozzle Sale uses rate-change intervals | `readingAmountSQL` shared by shift, register | Pump DB suite | Verified |
| 5.2 | Cash MOP with its own account is not drawer cash; staff journal books it to that account | `mopsAwayFromDrawer`, `journal.go` | Pump DB suite (no regression); dedicated case not yet written | Implemented, test pending |
| 5.3 | Credit slip shows pump rate and rounding or manual difference apart | `slipRounding`, slip badge | `TestPumpCorrectionMode` (₹890 manual vs ₹900 → −10.00) | Verified |
| 5.4/5.7 | Net Loading: gross, TDS at branch % (0.10 default), expected credit, confirmed, pending, status; confirmed is not settled; no bank receipt | `fleet.go`, `pump_branches.net_loading_tds` | `TestPumpFleetCards` (1800 → TDS 1.80, expected 1798.20) | Verified |
| 5.5 | Own Party drawn vs reconciled litres and amount, both remainders | `fleetLineView.LinkedLitres/RemainingLitres` | `TestPumpFleetCards` | Verified |
| 5.6 | Apna Card: money matching is not enough, litres must match (10 L ₹1,000 vs 5 L ₹1,000 does not pass) | close check in `shifts.go` | `TestPumpFleetCards` (30 L vs 15 L at ₹180) | Verified |
| 5.6 | Stable fleet line ids; link by source id, not array place | `saveFleetLines` | `TestPumpFleetCards` (ids and link kept after reorder) | Verified |
| 5.6 | Vehicle and challan on Apna Card Reconcile lines | `pump.tsx` FleetLinesCard | tsc, vitest | Verified |
| 5.10 | DSM shortage employee-wise | `shortages` report (charged per employee) | existing | Verified for charged amounts; outstanding after recovery **Blocked** on C-PAY-1 (Common payroll recovery) |
| 7 | Cash Handover editable in Correction | `pump.tsx` CashHandovers | vitest | Verified |
| 8 | Superseded by FPR-01: nothing is reversed or posted again; the posted vouchers are corrected in place on the pump day once C-AMEND-1 exists (Rajan, 31 Dec: "Asli pump din par"); a pump day in closed books refuses the reopen before anything changes | `lifecycle.go`, close posts with the pump day | `TestPumpCorrectionMode` (closed books → 409; invoices dated on the pump day, which in the test is also today) | Verified |
| 9 | A settlement that took the shift's UPI, card or fleet money blocks reopen until reversed | `settlementDependency` (`correction.go`) | `TestPumpCorrectionMode` (UPI-SET-C1) | Verified |
| 9 | Fleet clearing outstanding counts fleet sales, own draws and Cash Loading | `modeTenderedSQL` | Pump DB suite | Verified |
| 10 | Field-wise record per round: rows added, deleted, changed, with before and after, voucher refs | `snapshotRows`, `rowChanges` | `TestPumpCorrectionMode` (slip 10→12 L, summary 80→78 L, UPI tender deleted) | Verified |
| 11 | Totals formulas unchanged | `shiftTotals` | `TestPumpFleetCards` reconciliation | Verified |
| 12 | Registers show Reclosed and round | `shiftrec.go`, `daily.tsx` | Pump DB suite | Verified |
| — | A rate cannot reach into a shift in correction; reclose keeps the first close's time | `handler.go` createRate, `shifts.go` close | `TestPumpCorrectionMode` | Verified |
| 13 | Browser screenshots | — | no headless browser here | Awaiting environment |

### 14.2 Migration

Pump `00007_deep_correction.sql` (forward only, module version 1.6.0): `pump_branches.net_loading_tds numeric(5,3) NOT NULL
DEFAULT 0.100` (0 to 10%). No other schema change; the field-wise record lives in the existing
`pump_shift_corrections.before/after` JSON (`rows`, `changes`).

### 14.3 Duet defaults (not Rajan's words; change on his word)

- Apna Card litre tolerance 0.005 L (half of what two decimals show).
- A reconcile at a rate other than the draw's: litres still have to match; a rule for selling own-card
  fuel at another rate is not set, so it is refused at close.
- Net Loading status: confirmed within ₹1 of the expected credit, partial below, over above.
- Rows other than fleet lines are compared by line number in the correction record (their ids change
  on save); fleet lines by id.

### 14.4 Open

1. C-AMEND-1 (Common, Cursor): Rajan's rule of 31 Dec is to correct the old sale in place, not
   reverse it. #126 keeps the posted vouchers and refuses changes to them until Common can amend a
   posted invoice, journal and stock in place; see `C-AMEND-1-CORRECT-POSTED-SALE-IN-PLACE.md`.
2. C-PAY-1 (Common): employee-wise shortage outstanding after payroll recovery.
3. Browser screenshots of Day Start, Shift Details, fleet sections and correction history on a
   machine with a browser.

## 15. Review round 2 (review of 3220c3a6, 31 Dec 2026)

| Gap ID | Priority | Screen or module | Original problem | Source file | Correction implemented | Backend test | Frontend test | Accounting verification | Browser verification | Remaining dependency | Status |
|---|---|---|---|---|---|---|---|---|---|---|---|
| R2-01 | P0 | Shift correction | Old sale cancelled and a new voucher issued, against Rajan's rule to correct the same voucher | lifecycle.go, correction.go | Interfaces and pump plan written for Cursor (`C-AMEND-1-CORRECT-POSTED-SALE-IN-PLACE.md`); since FPR-01 the posted vouchers stay and changes to them are refused until then | — | — | — | — | C-AMEND-1 (Cursor) | Blocked |
| R2-02 | P1 | Day Correction | Day reopen did not check the pump day's books | daycorrection.go | Pump day in closed books refuses the day reopen; the day is left closed | TestPumpDayCorrection | — | No posting on refusal | Pending | — | Verified |
| R2-03 | P1 | Correction history | Rows matched by place, so a reorder read as changes | lifecycle.go | Rows matched by section keys (slip no, nozzle, tank, mode, field, salesman, id); older records still read | TestPumpCorrectionMode (reordered slips) | — | — | Pending | Rows other than fleet lines have no row id across saves; keys stand in | Verified |
| R2-04 | P1 | Correction history | Declared totals, salesman settlement, handovers not in the record | lifecycle.go | Added declared, settlement, handovers, rate changes | TestPumpCorrectionMode (handover 7195 → 7115, tendered 7195 → 7015) | — | — | Pending | — | Verified |
| R2-05 | P1 | Sales by MOP | No dedicated test for a cash MOP with its own account | shifts.go, journal.go | Test: ₹500 to office cash account, ₹4,000 to drawer; drawer expects ₹9,500 | TestPumpFleetCards | — | Receipts into their own accounts | Pending | — | Verified |
| R2-06 | P1 | Posting dates | Pump day and correction day were the same date in the test | lifecycle.go, shifts.go | Test moves the closed day back one day; (superseded by FPR-01: the vouchers stay on the pump day, nothing reversed or reposted) | TestPumpCorrectionMode | — | Trial balance balanced after reclose | Pending | — | Verified |
| R2-07 | P1 | Concurrency | Concurrent correction not tested | lifecycle.go | Two reopens at once: one 200, one 409; a stale form during correction 409 | TestPumpCorrectionMode | — | Nothing reversed twice | Pending | — | Verified |
| R2-08 | P1 | Concurrency | Settlement and reopen at once | correction.go, settlement.go | Both take the same per-branch, per-mode lock | Settlement block test (sequential) | — | — | Pending | A parallel test of the two is not written | Pending |
| R2-09 | P1 | All 16 screens | Browser walkthrough | frontend | — | — | vitest 72 files | — | No browser in this environment | Browser on a machine with one | Pending |
| R2-10 | P2 | DSM Shortage | Payroll recovery | — | — | — | — | — | — | C-PAY-1 | Blocked |
| R2-11 | P2 | Credit Customer | Credit hold | — | — | — | — | — | — | C-HOLD-1 | Blocked |
| R2-12 | P2 | Payment Made | Bill-wise allocation | — | — | — | — | — | — | Common bill-wise payment | Blocked |
| R2-13 | P1 | Shift correction | Correcting an earlier shift with later shifts after it | lifecycle.go, shifts.go, pump.tsx | Rajan (31 Dec): "Haan, pehle ki bhi" and "Meter changes nhi hoti paise ka sudhar hota hai". An earlier shift reopens alone; its meter readings, testing, meter change and tank allocations are locked (server refuses, screen disables); later shifts are not touched | TestPumpCorrectionMode (shift 2 stays closed, meter and tank change refused, ₹100 → ₹50 expense, shift 2 meters unchanged, stock unchanged, ledger balanced) | tsc, eslint | Live journal shows ₹50 only | Pending | — | Verified |

Migration version: pump 00007 (module 1.6.0); no new migration in this round.

## 16. FPR-01 (review of d1d374eb, 31 Dec 2026)

| Gap ID | Priority | Screen or module | Original problem | Source file | Correction implemented | Backend test | Frontend test | Accounting verification | Browser verification | Remaining dependency | Status |
|---|---|---|---|---|---|---|---|---|---|---|---|
| FPR-01.1 | P0 | Shift correction | Reopen cancelled the posted sale and reclose issued replacement vouchers, against Rajan's rule (same voucher, pump day) | lifecycle.go, shifts.go, correction.go, pump.tsx | Reopen cancels nothing: invoices, receipts, stock and journal stay posted and linked. A change to the shift's entries in correction is refused before anything changes (`amend_pending`, names C-AMEND-1). The reclose posts nothing. The screen locks the entries and says why. Shift Details, declared reasons and handovers can still be corrected | TestPumpCorrectionMode: 10 L → 15 L refused, vouchers (ids, numbers, totals, dates), receipts and journal identical before and after reopen, refusal and reclose; stock 4,900 L; ledger balanced | correction.test.tsx (entries disabled, no Save, notice shown) | No reversal entries; one live shift journal | Pending (no browser here) | C-AMEND-1 (Cursor): the 10 → 15 L amend itself | Verified (refusal); amend Blocked |
| FPR-01.2 | P1 | Correction history | Two unchanged rows of one mode by two salesmen, swapped, showed two changes | lifecycle.go | Unchanged rows paired first by key and content, then the rest by key | TestRowChangesRepeatedKeys (swap, edit, delete, older record) | — | — | — | — | Verified |
| FPR-01.3 | P1 | Shift actions | New shift and reopen of the shift before it at once; settlement and reopen at once | lifecycle.go, settlement.go | Reopen no longer changes meters, cash or vouchers, and an earlier shift's meters are locked, so a new shift opening meanwhile reads final figures. Both pairs run at once in the test | TestPumpCorrectionMode (new shift opens from 1100 while shift 1 reopens; settlement posts once while the shift reopens; its UPI receipt stays posted) | — | Ledger balanced after each | — | — | Verified |
| FPR-01.4 | P1 | Evidence | — | — | Synthetic DB evidence above; the pump day is yesterday and the correction today | TestPumpCorrectionMode, TestPumpDayCorrection | vitest | Balanced; stock 4,900 L | Pending: no headless browser in this environment | Browser on a machine with one | Pending |

The whole take-back of a shift (Take back) still cancels on its own rules; its journal is found
under whichever round posted it.

## 17. FPR-02 (review of 274f3779, 1 Jan 2027)

Current mode, in one place: a reopen keeps every posted voucher; a shift in Correction is still a
posted shift; changes to its posted entries are refused until C-AMEND-1; the reclose posts nothing;
Take back (whole) still cancels on its own rules.

| Gap ID | Priority | Screen or module | Original problem | Source file | Correction implemented | Backend test | Frontend test | Accounting verification | Browser verification | Remaining dependency | Status |
|---|---|---|---|---|---|---|---|---|---|---|---|
| FPR-02.1 | P1 | Posted status | Code read status = 'closed' as posted, so a shift in Correction dropped out of settlement, tank book, next-shift meters and cash, orders and reports | settlement.go, shifts.go, tankpos.go, dsr.go, report.go, margin.go, bills.go, density.go, statement.go, orders.go, posting.go, correction.go, shiftrec.go | Posted means closed or in Correction in every such query. Operational gates stay as they were: one active shift a day, day close, module off, day handover | TestPumpCorrectionMode: posted reports, stock check, DSR, margin, statement, salesmen, shortages and the day's voucher list identical before reopen, during Correction and after reclose | — | Stock 4,900 L, ledger balanced throughout | Not run | — | Verified |
| FPR-02.2 | P1 | Settlement | Correction shift's money left the outstanding | settlement.go | Counted as posted | UPI outstanding ₹100 during Correction; one settlement posts, a second is refused | — | Settlement journal once | Not run | — | Verified |
| FPR-02.3 | P1 | Voucher provenance | Snapshot and day voucher list looked only at the current round's journal key | lifecycle.go, vouchers.go | Both look under every round's key, live entries only | Two rounds: the second round's record names the same journal as the first; the voucher list keeps it | — | Same journal id throughout | Not run | — | Verified |
| FPR-02.4 | P1 | Next shift | Later shifts must never take older meter openings | shifts.go, tankpos.go | Last closing reading includes the shift in Correction | New shift opens from 1100 whether it opens before or after the reopen; its meters never change | — | — | Not run | — | Verified |
| FPR-02.5 | — | Evidence | — | — | Browser proof and pending evidence kept apart: no browser walkthrough has been run in this environment; every "Verified" above rests on DB and component tests only | — | — | — | **Pending** | Browser on a machine with one | Pending |

## 18. FPR-03 (review of 17e1142b, 1 Jan 2027): upgrade guard for legacy reopened shifts

Up to schema 7 (d1d374e and before) a reopen cancelled the shift's receipts and invoices, reversed
its journal, cleared the links and kept them in the round's record under `before.cancelled`; the
reclose posted again. From FPR-01 a reopen keeps every posting (`before.vouchersKept`), the reclose
posts nothing, and a shift in Correction counts as posted. A shift still in Correction from the old
reopen, carried across the upgrade, would therefore count as posted with nothing posted, and could
reclose without postings.

Migration 00008 (pump module 1.7.0, schema 8) tells the two apart by the round's own audited record:
only a round whose record says `vouchersKept` is a retained-posting correction. Any other shift in
Correction reads **Recovery required** (`status = 'recovery'`, `recovery_cause` = `legacy_reversed`
when the record shows the old cancellation, `unproven` when it shows neither, `recovery_since`). A
trigger applies the same rule to a reopen made later by an older build against schema 8 (rolling
deploy or binary rollback). The step back to schema 7 is refused while such a shift stands.

A shift in recovery is kept out of every posted total (settlement outstanding, tank book, reports,
next-shift meters and cash, voucher counts), and is refused with `409 recovery_required` for:
reclose, save, reopen, take back, a settlement of a mode it holds up to its day, a new shift at the
branch, the day's close, and switching the module off at the branch or company. Nothing is changed:
the shift, its day, rows, round history, voucher numbers, cancelled documents and reversed journals
stay as they are. Putting its postings back is a financial change and waits on the approved Common
contract (C-AMEND-1); nothing is cancelled, reissued, renumbered or posted meanwhile.

Operational effect to know: like any shift in Correction before, a shift in recovery keeps its day
open, so the branch opens no new shift or day until it is recovered.

| Gap ID | Priority | Screen or module | Original problem | Source file | Correction implemented | Backend test | Frontend test | Accounting verification | Browser verification | Remaining dependency | Status |
|---|---|---|---|---|---|---|---|---|---|---|---|
| FPR-03.1 | P0 | Upgrade | A shift reopened under schema 7 (postings cancelled) counted as posted under FPR-02 | migrations/00008_posting_recovery.sql | Recovery required status, from the round's own record; trigger for older builds; step back refused | TestPumpLegacyReopenUpgrade: old reopen's effects (takeBack, unlink, before.cancelled), on schema 8 (trigger) and on schema 7 then upgrade (migration); cause legacy_reversed; unproven case | correction.test.tsx: Recovery required notice, no reclose, reopen or save | Invoices, receipts, journals (reversals included), stock and round history identical across the upgrade and every refused step; ledger balanced; stock 5,000 L | Not run | C-AMEND-1 for the recovery itself | Verified |
| FPR-03.2 | P0 | Reclose | Reclose of such a shift would post nothing | shifts.go | Refused for recovery; a correction whose round lacks vouchersKept is refused too | Same test: 409 recovery_required | Same | Nothing posted | Not run | — | Verified |
| FPR-03.3 | P0 | Settlement | Its tenders could be settled though their receipts were cancelled | settlement.go | Out of outstanding; a settlement of a mode it holds up to its day refused | Same test: UPI outstanding 0, settlement 409, no settlement row | — | No settlement journal | Not run | — | Verified |
| FPR-03.4 | P1 | Reports, tank, next shift | Totals implying postings | queries counting closed and correction | Recovery is neither, so it is out of them; new shift and day close refused | Same test: report has no row or tender for it; new shift and day close 409 | — | — | Not run | — | Verified |
| FPR-03.5 | P1 | Retained flow | Must still work | — | Unchanged | TestPumpCorrectionMode on schema 8 with the trigger: reopen stays Correction, settles once, same journal across two rounds | correction.test.tsx | Same as FPR-02 | Not run | — | Verified |
| FPR-03.6 | — | Evidence | — | — | No browser walkthrough has been run in this environment | — | — | — | **Pending** | Browser on a machine with one | Pending |

## 19. Correction follow-up (review of f405393a, 1 Jan 2027): FPR-04 to FPR-08

Commits, each testable alone: FPR-04 posting evidence (dc9c9e91), C-AMEND-1 handoff (205301a6),
FPR-05 cash handover (70f038af), FPR-06 overnight times (a2c41fa2), FPR-07 history (edc2bab0),
FPR-08 stale saves (108c6e4d).

| Gap ID | Priority | Screen | Original problem | Source file | Correction | Backend test | Frontend test | Accounting verification | Browser verification | Remaining dependency | Status |
|---|---|---|---|---|---|---|---|---|---|---|---|
| FPR-04.1 | P0 | Reclose, settlement, shift screen | vouchersKept alone trusted; a cancelled, missing, foreign or reversed posting still recloses and settles | evidence.go, lifecycle.go, shifts.go, settlement.go | Round record keeps invoice, receipt, journal ids and allocations; before reclose and settlement the links must be live, have their journal and stock, belong to this shift only and match the record (ids; numbers for older rounds); shift journals under every round's key must match; otherwise 409 recovery_required with the reasons, nothing changed; zero-document rounds valid | TestPumpPostingEvidence: missing reference, cancelled receipt, stock mismatch, link not recorded, reversed journal, missing round, record without vouchersKept; zero-document round; two recloses close once; other branch's settlement not held | correction.test.tsx (recovery notice) | Records identical across every refused step; reclose posts nothing | Not run | — | Verified |
| FPR-04.2 | P0 | In-place amendment | 10 L to 15 L only refused | C-AMEND-1 handoff | Checked main 5fe469e6: no amendment engine. Smallest interface and test contract for Cursor; the pump keeps refusing | — | — | — | — | C-AMEND-1 (Cursor) | Blocked |
| FPR-05.1 | P0 | Day Summary | One day total summed every shift | handover.go, pump.tsx | Every shift listed with its state; posted total (closed, retained correction with standing postings, once), open shifts apart, reversed and recovery in neither; same rule for litres, tender, cash, counted, accepted | TestPumpHandoverEligibility: reversed original plus replacement, open shift, retained correction, legacy recovery; totals equal the register's litres and tenders and the UPI waiting for settlement | — | Reconciled to report and settlement | Not run | — | Verified |
| FPR-05.2 | P0 | Accept, resolve | Parent shift and day not enforced at write time | handover.go | Day then shift locked; closed day, reversed shift, recovery or inconsistent correction refused; resolve enforces the open day before posting | Same test: closed day, reversed shift, recovery shift refused with no journal; accept racing a reopen and a day close: no partial write, accepted once | — | One cash-difference journal | Not run | — | Verified |
| FPR-05.3 | P0 | Handover actions | Actions offered on !open | pump.tsx | Take cash, Hand over, Accept, Resolve and Name employee only for the stage, user, shift and day | — | correction.test.tsx: none in Recovery required; Accept for the receiver, Resolve and Name employee for another manager | — | Not run | — | Verified |
| FPR-05.4 | P0 | Recovery from employee | UI sent a name; recovery needs an employee id | pump.tsx, handover.go | Acceptance picks the employee (name-only kept, no payroll recovery); Name employee: another manager, reason, audited, never inferred from a name; counts in paise | Same test: name-only recover refused; receiver refused; named once, audited; one journal under Salary advances; retry refused, no duplicate | correction.test.tsx: 8800.00 = 8800 asks nothing; a difference shows the picker | One journal | Not run | C-PAY-1 (payroll deduction) | Verified |
| FPR-06.1 | P1 | Shift Details | 06:00 end of a reopened final shift read on the start date and refused | daystart.go, shiftrec.go | End resolves to the first instant after the start | TestPumpShiftTimes; TestClockAfter (single shift, midnight, equal clock, legacy 06:00:01 to 05:59:59, bad clock) | — | — | Not run | — | Verified |
| FPR-06.2 | P1 | Open shift | Blank start defaulted to now, leaving a gap | shifts.go | Follows the day's start or the previous end; a start leaving a gap is refused | Same test (gap refused; blank start at 14:00) | — | — | Not run | — | Verified |
| FPR-06.3 | P1 | Reclose | Cleared end replaced by now | shiftrec.go, shifts.go | A correction never clears an end; reclose keeps the end it closed with | Same test (earlier shift keeps 14:00; next shift unchanged) | — | — | Not run | — | Verified |
| FPR-07 | P1 | Correction history | Before and after labelled cancelled and posted regardless | correction.tsx, lifecycle.go comments, handoff | Kept, legacy-cancelled and unproven rounds apart; changes by section and row with old and new values, additions, deletions, declared, settlement, handovers; day details (hours, MIS, tanks, meters, rates); older and open rounds said so | — | correction.test.tsx (no kept voucher shown as cancelled), daycorrection.test.tsx | — | Not run | — | Verified |
| FPR-08 | P1 | Shift screen | Remount lost unsaved edits; header, declared and close unversioned | shiftrec.go, declared.go, shifts.go, pump.tsx, correction.tsx | Header and declared require the version (409 changed_meanwhile or version_required); close refuses another version; editor keeps unsaved edits, adopts its own section saves, warns when saved elsewhere, keeps Close off while unsaved | TestPumpStaleWrites | pump.test.tsx (nozzle edit kept across a header save and a save elsewhere; Save sends the adopted version); correction.test.tsx (close sends its version) | Nothing changed by a stale write | Not run | — | Verified |
| FPR-08.1 | — | Evidence | Browser walkthrough | — | No browser in this environment (no Chromium; the cloud browser cannot open a local address) | — | — | — | **Pending** | A machine with a browser | Pending |

Separate Common dependencies remain: C-AMEND-1 (in-place amendment), C-PAY-1 (payroll recovery of a
shortage), C-HOLD-1 (credit hold at credit slips), bill-wise Payment Made allocation.

## 20. Second independent review (review of 25340e19, 1 Jan 2027): FPR-09 to FPR-15

Owner decision applied: Rajan, 1 Jan 2027 ("Nahi, khulne dein"): a shift that needs recovery does
**not** stop the branch opening a new shift or a new day. It stays out of every posted money total,
is never reclosed, settled against or handed over, and waits for recovery under C-AMEND-1.

### What changed

| Item | Code | Result |
|---|---|---|
| FPR-09 one close | `pump.tsx` `closeBlock`, `CloseButton`, `closeAction`; `shifts.go` `closeShift` | The header's and the Final Reconciliation's Close/Reclose are one action: one permission (shift APPROVE), one list of checks (recovery, running saves, unsaved main form, unsaved Shift Details or Shift totals, stale or loading version, server problems, reconciliation not loaded, of another version or not allowing the close). Disabled with the reason shown; the request is sent only when nothing blocks it, with the form's saved version. The server refuses a close with no version (`version_required`) or a stale one (`changed_meanwhile`). Callers checked: app (both buttons), `cmd/petrodemo play` (now sends the version), tests (`closeBody` helper). |
| FPR-10 versions | `pump.tsx` `ShiftEditor`, `ShiftHeaderCard`, `PumpShiftView`; `correction.tsx` `DeclaredTotalsCard`; `shiftrec.go` | No predicted `version + 1`. Each form keeps the version it was read at and follows the newest shift only while it holds no unsaved change. A section save adopts only the version the server answered for it (Shift Details now answers `{"version": n}`; Shift totals answer the shift), and the main form adopts it only if the save started from its own version. A refused save adopts nothing and keeps every value. Main Save waits until Shift Details and Shift totals are saved or cancelled, so a remount never drops them; after its own save the editor starts from the saved shift the server answered. |
| FPR-11 product-wise evidence | `evidence.go` `productEvidence`, `shiftStockMoves`, `moveNames`; `lifecycle.go` snapshot `stockMoves`, `postingsKept` | Each summary sale, credit slip and counter sale against its invoice (linked, same company and branch, its product at its quantity), goods lines no row accounts for, and each invoice's stock moves against its goods lines by product, branch, godown and direction. A reopen now records the moves product by product, and a later check compares them. Equal totals with the wrong product or split (Petrol 95 + Diesel 205 for 100 + 200) fail. A record that is not a JSON object no longer errors (500) and reads as not kept. |
| FPR-12 recovery | new `recovery.go` (`shiftRecovery`, `recoveryOf`, `recoveryShifts`, `closableCorrections`); `shifts.go`, `mop.go`, `handover.go`, `handler.go`, `report.go`, `margin.go`, `bills.go`, `statement.go`, `settlement.go`, `tankpos.go`, `dsr.go`, `shiftrec.go`; UI | One rule: status recovery (legacy_reversed, unproven), or a correction whose record does not show postings kept (unproven) or whose postings do not stand (inconsistent, with each reason). Used by Shift Update, Final Reconciliation (`recovery`, `canClose`, `version`), Day Summary (per shift), days list (no Close/Reclose link), handover gate and close. Money registers and reports (MIS rows, tanks and tenders, margin, salesman register, shortages, customer statement, settlement outstanding) leave these shifts out and say which (`recovery`, `recoveryNote`, shown on screen). Meter, time and tank continuity keep them (their litres left the tank), so the next shift opens from their readings. New shift and day close are not refused by them. |

### Tests (synthetic data only)

- Backend DB (PostgreSQL 16 here; CI runs 17): new `TestPumpCloseVersion`, `TestPumpProductEvidence` (95/205 split, wrong product, other branch, inward move, row without invoice, line of another quantity, recorded move no longer standing, malformed record, genuine zero-document shift), `TestPumpRecoveryProgression` (legacy and inconsistent separately; next shift opens with meters 100/200 from the recovery shift; reconciliation, days list, Day Summary, MIS, salesman register, outstanding; day close not held). Updated: `TestPumpPostingEvidence` (emptied links under sale rows now need recovery), `TestPumpLegacyReopenUpgrade` (new shift and day close no longer refused), all close calls send the version. `go test ./...`: all packages pass locally; route inventory regenerated.
- Frontend: new `closing.test.tsx`: zero close requests from either button with an unsaved nozzle, Shift Details or Shift totals edit, or while a save runs; after a valid save and fresh reconciliation exactly one close with version 3; two tabs at v2, B saves v3, A's stale header save refused, A keeps its values and its main Save still names v2. Vitest 723/723, `next typegen` + `tsc`, eslint, `next build`.
- API walkthrough (local, `cmd/petrodemo`): reset, release, stage, flow 1 through the admin API (install, release, types, company, both branches), masters, `play`: all expected results matched with the required close version. Web on 127.0.0.1:3091 served all 19 Petroleum pages (HTTP 200) after sign-in.

### FPR-13 browser acceptance: BLOCKED

No browser can open the local app here: the cloud browser refuses local addresses and no browser
is installed in this environment, and there is no reachable preview URL. What ran instead is listed
above (DB/API tests, component tests, API walkthrough, page HTTP checks). Screen-wise visual
acceptance is still needed on an owner PC: `.\scripts\petro-demo.ps1` then the screens below.

The 12 Shift Update functions and where they are (Pump days and shifts > a shift):

| # | Function | Screen label / entry point |
|---|---|---|
| 1 | Nozzle Sale | card "Nozzle Sale" |
| 2 | Sales By MOP | card "Sales MOP"; tenders list "Tenders for summary and counter sales (Sales MOP)"; masters "Transaction modes (Sales By MOP)" |
| 3 | Credit Customer | list "Credit slips" ("Deliveries" on a delivery branch) |
| 4 | Fleet Sale Customer | fleet card section "Fleet Sale Customer" |
| 5 | Fleet Sale Own Party | fleet card section "Fleet Sale Own Party" |
| 6 | Apna Card Reconcile | fleet card section "Apna Card Reconcile" |
| 7 | DSM Shortage | list "Credit Receipt, Shift Expenses, Payment Made, DSM Shortage and other cash", kind DSM Shortage |
| 8 | Shift Expenses | same list, kind Shift Expenses (head and particular from Expense items) |
| 9 | Credit Receipt | same list, kind Credit Receipt |
| 10 | Payment Made | same list, kind Payment Made |
| 11 | Net Loading | fleet card section "Net Loading" (Cash Loading beside it) |
| 12 | Shift Final Reconciliation | card "Shift Final Reconciliation" (same Close/Reclose as the header) |

Four of the twelve (7 to 10) share one list by kind, and 4 to 6 and 11 share the fleet card, so the
screen shows fewer cards than functions; each function has its own kind, fields and checks.

### FPR-14 Common dependencies

- **C-AMEND-1 (Cursor): Blocked.** main 5fe469e6 (29 Dec 2026) still has no posted-voucher
  amendment. Posted sale, money and meters stay protected in correction ("amend_pending"); the 10 to
  15 to 8 L same-voucher proof waits on it. No cancel-and-repost is used instead.
- C-PAY-1 (Cursor, payroll reads Salary advances), C-HOLD-1 (Cursor, party credit hold), bill-wise
  Payment Made (Cursor, Common allocation): unchanged, still open.

### FPR-15 CI

At 25340e19: 10 passed, 1 failed, 1 skipped. Failed: INFRA-01 "Shell and compose checks", at
`deploy/production/tests/offsite-tests.sh` "a locally rotated file keeps its remote confirmation
while the remote copy is still present". `deploy/` on this branch is identical to main; main last
passed it on 29 Dec 2026 and the test uses fixed December 2026 dates. Owner: Cursor (infrastructure);
not changed here. Skipped: "Deploy, failure and rollback scenarios" (runs only on main).

## 21. Round 2 review (review of 6dbcda71, 2 Jan 2027): FP-16 to FP-18

Owner decision kept: Rajan, 1 Jan 2027 ("Nahi, khulne dein"): a shift that needs recovery does not
stop another shift or day; it stays out of posted totals, settlement, handover and reclose, and its
reason shows on every screen that names it (section 20, unchanged here).

| Item | Reproduced on 6dbcda71 | Change | Proof |
|---|---|---|---|
| FP-16 typing during the main Save | Yes. A nozzle closing of 1100 was saved; `5` typed before the delayed PUT answered (11005) was dropped when the editor started again from the saved shift, with nothing shown. | `pump.tsx`: while the main Save runs, the entries, Shift Details and Shift totals sit in one disabled fieldset with a line "Saving the shift: editing waits until the server answers." (explicit lock for the request's length). A refused (409) or failed (500) save unlocks with every value kept. The shift view moves the editor only forward in version, so an older answer landing after the save never takes the form back. Shift Details and Shift totals already kept a change typed during their own save (checked, now covered). | `fp16.test.tsx` (5): the later entry cannot be typed while saving and closing stays blocked, the next Save names the answered version 3; 409 and 500 keep 1100 and block the close; a late older refetch does not take the form back (React Query already cancelled it here; kept as a guard); a Shift Details change typed during its own save stays unsaved, blocks the close, and its next save names version 3. The first test fails on 6dbcda71. |
| FP-17 evidence inside a valid object | Yes. On 6dbcda71 these all read as a clean correction, or gave another reason: receipt ids of the wrong type, receipt ids holding a number, both receipt keys missing, allocations that are not a list, stock moves omitted, a duplicate invoice id, a recorded number changed under the same id, an invoice's amount or date changed in Common since the reopen (allocations `["garbage"]` only read as "allocations differ"). | `evidence.go`: every list in the record must be a list of distinct, non-empty text; a record that names neither ids nor numbers of invoices, receipts or the journal is incomplete; where both are recorded, ids are compared and then numbers, so a renumbered document is named; allocations must read "receipt>invoice:amount". The record now has a generation (`evidence: 2`) and `docs` (each invoice's and receipt's id, number, party, date and amount from Common); in generation 2 every list is required, and each document's party, date and amount are checked against Common. Older records (numbers only, or ids without stock moves) stay legitimate as written and are checked on what they hold; nothing is filled in for them. | `TestPumpEvidenceRecord` (DB): 12 broken records each read Recovery (inconsistent) with the reason, refuse the reclose and change no record, and read clean again when put right; a numbers-only legacy record stands, is still caught when its numbers are wrong, and is incomplete when it names no invoices; a zero-document correction records generation 2 with empty lists and recloses. |
| FP-18 C-AMEND-1 | — | None. origin/main is still 5fe469e6 (29 Dec 2026) with no posted-voucher amendment, and no open Cursor PR adds one. **Blocked (Cursor).** Posted sale, money and meters stay protected in correction; no cancel-and-repost is used. C-PAY-1, C-HOLD-1 and bill-wise Payment Made: Cursor, still open. | — |

CI on 6dbcda71: 10 passed, 1 failed, 1 skipped. Failed: INFRA-01 "Shell and compose checks"
(job 164614393030), the offsite case "a locally rotated file keeps its remote confirmation while the
remote copy is still present"; `deploy/` is untouched here. Skipped: "Deploy, failure and rollback
scenarios" (main only). Owner: Cursor.

Visual acceptance: NOT RUN here. No browser can open the local app in this environment and there is
no reachable preview. The screen map of section 20 (12 functions) is the owner-PC checklist:
`.\scripts\petro-demo.ps1`, then Pump days and shifts > a day > a shift, in the states Open, Closed,
Correction, Reclosed and Recovery.

## 22. Round 3 review (review of 2d58ad0e, 2 Jan 2027): FP-19 to FP-21

| Item | Reproduced on 2d58ad0e | Change | Proof |
|---|---|---|---|
| FP-19 approval of reviewed figures | Yes. Approver A read the shift with a 5 L variance; B then saved a 7 L variance and a ₹50 salesman shortage; A's approval (which sent no version) answered 200 and approved B's figures. | `backend/internal/pump/variance.go` `approveVariances` (line 30 on): the body names the version reviewed; under the shift row lock `versionCheck` (lifecycle.go) refuses no version (409 `version_required`) or a stale one (409 `changed_meanwhile`) before any flag, journal or audit is written; a successful approval moves the version on once, so an approval made from before it is stale too, and the audit names the version. The entrant-cannot-approve and higher-approval rules are unchanged. Every proposal change (readings, testing, meter changes, counter rates, cash lines, resolutions) goes through the main PUT, which already moves the version. `pump.tsx` (line 1195 on): Approve sends `{version}` of the form, shows only with `pump.shift` APPROVE (handler.go line 78), and is disabled with its reason while the form is unsaved, stale or behind, saving, closing, approving or needing recovery; a refused approval reads the shift again and the form then shows the new figures. Take back shows only with `pump.day` APPROVE (handler.go line 84), like Reopen. `cmd/petrodemo/play.go` and the pump DB tests send the version. | `TestPumpApprovalVersion` (DB): A's approval from the old version is 409, no version is 409, neither writes an approval or an audit; B cannot approve B's own figures; A's fresh approval approves exactly the 7 L variance and the shortage, one audit, version + 1; an approval from before it is refused. Fails on 2d58ad0e (200). `fp19.test.tsx` (5 of 9): version sent and a 409 never approves; disabled when stale or unsaved; no Approve without the right; no Take back without the day right. All fail on 2d58ad0e. |
| FP-20 handover and Close | Yes. A handover typed and not taken, or on its way, did not hold Close; a close with no answer left Close offered again with no check. | `pump.tsx` `CashHandovers` (line 828 on): reports unsaved (anything typed in its form, with a Discard) and saving (its request in flight) to the editor as the section "Cash handover", which holds Save's Close and Reclose (open and correction) until it is taken or discarded; a failed handover stays unsaved. While Save, Close or Approve runs, the editor's fieldset is disabled. A close that fails with no clear answer (network or 5xx) reads the shift straight from the server (`read` in shared.tsx): closed means "was closed; nothing more to do" and Close is not offered again; still open says so and Close is offered again; unreadable says to open the shift again. A 4xx shows the server's own reason only. | `fp19.test.tsx` (4 of 9): zero close requests with a handover typed (open and correction) and Discard clears it; zero with a handover delayed, then failed; a 502 close that actually closed is read back, shows closed, and no second close is sent. All fail on 2d58ad0e. |
| FP-21 document facts | Yes, each read as a clean correction on 2d58ad0e: docs `[]`, a receipt's fact missing, an extra fact for an unlisted document, the same id twice with another amount, an invoice's fact recorded as a receipt, generation `"2"`, `3`, `2.5`, a bad marker hiding a missing list, a wrong journal number under the right journal id. | `evidence.go`: `evidenceGeneration` (line 526) accepts only no marker (before FP-17) or exactly `2`; any other marker is named and the record is read as generation 2 (every list required). `docFactChanges` (line 605): exactly one readable fact per recorded document (invoice and receipt ids), of the recorded kind, none for an unlisted document, no id twice; each fact matches Common's kind, number, party, date and amount, both ways (record changed or Common changed). Journals: where ids and numbers are both recorded, numbers are compared too (line 270). | `TestPumpEvidenceRecord` (DB): 11 new cases each read Recovery (inconsistent), refuse the reclose and change no record, and read clean again when put right; 10 of them are missed by 2d58ad0e (the recorded-amount case was already caught). |

Existing tests: `pump_db_test.go` approvals send the version; its `save` helper and the later saves of
shift 2 name the shift's current version, because an approval now moves it (no assertion was removed
or loosened). Checks at this head: backend `go test ./cmd/api ./internal/pump` pass; vitest 737 pass
(75 files); tsc, eslint and `next build --webpack` pass.

C-AMEND-1 (checked 2 Jan 2027): origin/main is still 5fe469e6 (29 Dec 2026) with no posted-voucher
amendment. Open Cursor PRs: #138 (a63c12c5, channel setup and sales invoice UI; its
`sales/invoices.go` change widens who may create, no amendment of a posted invoice) and #139
(b28a4456, master menu). **Still blocked (Cursor).** Posted sale, money and meters stay protected.

Infrastructure job for Cursor: at 2d58ad0e "Shell and compose checks" failed (job 164916481676, step
"Off-server copy, retention and upload failures"): `deploy/production/tests/offsite-tests.sh` "FAIL: a
locally rotated file keeps its remote confirmation while the remote copy is still present", 72
passed, 1 failed. `git diff origin/main...duet-d3 -- deploy/ .github/` is empty; the same job passed on
main 5fe469e6 (check run 162593057605, 29 Dec 2026). Not changed here.

Browser journeys: NOT RUN (no browser reaches the local app here). Owner-PC launch: `.\scripts\petro-demo.ps1`
(synthetic seed: branch, tanks, nozzles, supervisors, day 1 with shift 1). Routes: `/c/{company}/pump`
> Pump days and shifts > the day > Shift 1. Journeys: (1) two users: user A opens a shift with a
pending variance, user B saves another variance, A presses Approve: refused, the screen shows B's
figures; (2) type a salesman handover, Close stays disabled with "Cash handover" named, Discard
enables it; (3) in Correction the same with Reclose; (4) a user without day approve sees no Take
back on a closed shift.

## 23. Round 4 review (review of 0ae6340f, 2 Jan 2027): FP-22 to FP-24

| Item | Reproduced on 0ae6340f | Change | Proof |
|---|---|---|---|
| FP-22 close confirmation | Yes. A close sent at open v2 whose read-back found the shift in correction at v3 reported "was closed"; a failed read cleared the wait in `finally`, so Close, Save and approval were offered again with the outcome unknown; a 409 said only the server's words; the wait was lost on a remount. | `frontend/src/components/pump/pump.tsx` `ShiftEditor`: one close state for both Close buttons. A 4xx is a definite refusal (409 explained: someone saved meanwhile, entries kept). A network error or 5xx reads **this** shift (`read`, never the cache): closed only when it answers this shift id with status closed; still open or in correction, in correction now (someone else's change), or needing recovery are each said as such. A failed read keeps **Close status unknown**: Save, approval and both Close buttons stay disabled and **Check status** reads again. The unknown state and its note are kept per shift id (`unresolvedCloses`, `closeNotes`), so a remount keeps them and another shift's reply changes nothing. | `fp22.test.tsx` (FP-22, 6): lost reply of a committed close reads closed with one close request; a 409 explains and keeps the typed closing; a failed read holds both buttons and Save, survives a remount, and Check status ends it as still open; a delayed read holds everything, then reports closed; a newer correction state is never read as closed; the recovery guard is reported. 4 of 6 fail on 0ae6340f (the delayed read and the lost reply were already right and stay as guards). |
| FP-23 handover in flight | Yes. A handover's answer cleared the whole form, so a note typed for the next handover while the first was on its way was lost; two quick presses could send twice. | `CashHandovers`: each send carries the form as sent; its answer clears only the fields still holding what was sent; a failed send keeps all; one send at a time (`sending`), for Take cash, Hand over, Accept, Name employee and Resolve difference. The handover's unsaved and saving state already holds Save, approval and Close (FP-20). | `fp22.test.tsx` (FP-23, 2): a double click sends one handover and the note typed meanwhile stays; a failed send keeps the form and Close stays held. The first fails on 0ae6340f. |
| FP-24 correction and recovery | On this base Common cannot amend a posted voucher, so the safe behaviour stays: every change to posted sale, money or meters in correction is `amend_pending`. | No business change on this branch. | `TestPumpCorrectionScope` (DB): in correction, a change through each of the 12 Shift Update functions (Nozzle Sale, Sales By MOP, Credit Customer, Fleet Sale Customer, Fleet Sale Own Party, Apna Card Reconcile, DSM Shortage, Shift Expenses, Credit Receipt, Payment Made, Net Loading; Shift Final Reconciliation only reads and answers the shift's version) is refused `amend_pending` with nothing changed, a stale version is refused first, and a closed shift is read only. |

### FP-24 against Cursor's #140 (disposable combination, not in this branch)

Combination: `0ae6340f` (#126) merged with `40fbab9f` (#140, newer than a8f0e3fc), merge commit
`b726b5c4`, then `5c4df4e1` and `7d0a0cb5`; tree `/tmp/combo-fp`, nothing pushed. Conflicts: 18 files
(Common's own plug-in, ledger, modguard, moduleadmin, release, finance, sales, inventory, admin,
backup, archcheck, readiness files and two docs), resolved by taking #140's side, since Common owns
them; Duet's core `00113_plugin_registry_business.sql` removed in the combination because #140's
`00116` is the same shape and adopts a database that recorded 00113 by name and checksum
(`d35f4200…7b624`, matches this branch's file). Two more fixes were needed to run anything:

1. **Blocker (owner decision, then Cursor):** on a fresh install of the combination, the pump module's
   own `migrations/00001_fixed_pump.sql` (line 648) drops and rewrites `journal_entries_source_check`,
   which #140's `00117` has removed: `plugin pump: partial migration error … constraint
   "journal_entries_source_check" … does not exist`. `00002` is safe (it skips when the CHECK is gone).
   00001 was applied by Duet demo releases (e828fd6, 622c4d1), so it is not edited here. In the
   combination it is guarded (skip the rewrite and register `pump.shift`, `pump.settlement`,
   `pump.claim` in `journal_sources` when that table exists). Missing contract: either Rajan allows
   that guarded 00001 to replace the applied one (goose records module versions only, no checksum),
   or Common's module runner provides a supported shim for known module migrations. Safe current
   behaviour: #126 stays on its demo base, where the rewrite is valid.
2. `cmd/api/router.go`: the merge mounted `moduleadmin` twice (chi panic); one mount kept.

Tests in the combination (`backend/cmd/api`, patch in `docs/handoffs/patches/FP-24-combo-140.patch`):

- `TestPumpCommonAmendCombo`: a real pump close (10 L summary sale, cash receipt) corrected with
  `sales.AmendSalesInvoice` 10 L to 15 L to 8 L on the same invoice id, number, date and party; stock
  out 10, 15, 8; two histories with reason, actor, shift and round; a retry with the same key returns
  the first; a stale version refused; a rate-only change moves no stock; a forced failure (trigger on
  `voucher_amendments`) changes nothing; lowering the invoice below what its receipt settles is refused
  until `finance.AmendReceipt` corrects the receipt first (same number) with its allocation; an
  allocation above the invoice is refused. `ledger.AmendJournal`: NOT RUN, this shift posts no
  `pump.shift` journal. Then the missing wiring shows: the pump's round record does not know the
  amendments, so the shift reads "Its postings do not stand … amount 1000.00 to 880.00", and the
  pump screen still refuses the change (`amend_pending`).
- `TestPumpCommonRecoveryCombo`: the pump's own DSM shortage, by employee id and the source
  `pump.cash_line:<id>`, through `hr.RecordRecoveryCharge`: unapproved is kept and not recoverable; the
  same source returns the same charge; approved, ₹50 recoverable; a partial settlement of ₹20 leaves
  ₹30 and more than that is refused; the 5 L stock variance makes no charge; a charge with no employee
  (a free-text name) is refused.
- Existing pump tests (`TestPumpApprovalVersion`, `TestFixedPumpShift`, `TestPumpEvidenceRecord`) pass
  in the combination.

Missing pump caller (Duet, once #140 is the base): in correction, save the changed summary-sale,
tender and cash rows against their existing voucher links, then at reclose call
`AmendSalesInvoice` (receipts first when an amount goes down), `AmendReceipt` and `AmendJournal` with
`Shift` = shift id, `Round` = correction round and a request key per voucher and round; record each
amendment in the round's evidence so it is not read as an unexplained change. Shortage and handover
recovery: call `hr.RecordRecoveryCharge` on approval, source `pump.cash_line:<id>` or
`pump.handover:<id>`. Until then the branch keeps `amend_pending` and the Salary advances path.
Bill-wise supplier payment, refund and employee advance (`finance.PostPaymentMade`): the pump's
Payment Made posts through its own cash receipt path today; not rewired, NOT RUN against #140.

Browser journeys: NOT RUN (no browser reaches the local app here). Owner-PC launch:
`.\scripts\petro-demo.ps1`; route Pump days and shifts > a day > Shift 1. Journeys: (1) stop the
server after pressing Close: "Close status unknown", Save and both Close buttons disabled, Check status;
(2) type a salesman handover, press Take cash twice quickly: one handover; (3) reopen a closed shift:
"Posted entries stay as posted", a change to a sale is refused.

## 24. Round 5 review (review of 21b6e17c, 2 Jan 2027): FP-25 to FP-27

| Item | Reproduced on 21b6e17c | Change | Proof |
|---|---|---|---|
| FP-25 close decision matches the screen | Yes. After a lost close answer, the read-back found the shift still open at a newer revision and put it in the cache, but the open editor still held the older revision; when the refresh was slow or failed, Close was offered again against the old revision and a second close could be sent. | `frontend/src/components/pump/pump.tsx` `ShiftEditor`: the read-back revision is kept per shift (`verifiedCloses`) and written into the shift's query (`put`); while the screen shows an older revision than the one read back, Save, approval and both Close buttons stay disabled with a note saying why; a stale read-back attempt is ignored; the hold ends when the screen reaches that revision. | `fp25.test.tsx` (FP-25, 3): a slow refresh and a failing refresh (with the reconciliation refresh also slow or failing) leave no enabled Close and one close request; the next close is sent only with the read-back revision. All 3 fail on 21b6e17c. |
| FP-26 salesman handover retries | Yes. A lost handover answer and a retry could insert a second handover; a correction replaced whatever salesman row stood, even one changed meanwhile. | `handover.go` `salesmanHandover`: the request carries `requestKey` and `replaces`. The same key with the same values answers the first row (`replay: true`); the same key with other values is `request_conflict`; a key whose row was replaced meanwhile is `handover_replaced`. A correction must name the row it replaces (`handover_changed` otherwise); a resolved row is `handover_settled`. Answer is now 201 with `{id, replay}`. Pump migration `00009_handover_requests.sql` (forward only), module version 1.8.0. Frontend sends the key, reuses it only for an unconfirmed send of the same values, and names the row it replaces; a 409 keeps the form. | `TestPumpHandoverRetry` (DB): A to B correction, A's retry refused, B's retry replays, naming none or an older row refused, key reuse with other values refused, resolved row refused, two audits. Fails on 21b6e17c (400, unknown fields). `fp25.test.tsx` (FP-26, 2): a lost answer resends the same key, changed values get a new key, `replaces` is sent, a 409 keeps the form. |
| FP-27 correction with Common | On this base Common cannot amend a posted voucher. | No business change here: `amend_pending` stays, and `TestPumpCorrectionScope` still proves it for the 12 Shift Update functions in correction and the closed state. The real caller is in the integration patch below. | See below. |

### FP-27 against Cursor's #140 (integration patch, not in this branch)

Refs: #126 `cc3a7d12` (this round's standalone fixes) merged with #140 `e65d6e59` (newer than
7cda4ebe). Apply order:

1. `git checkout e65d6e59` (or #140's head if it is still `e65d6e59`), `git merge <#126 head>`.
2. The same 18 Common-owned files conflict as in Round 4; take #140's side in each.
3. Keep Duet core `00113_plugin_registry_business.sql` (this time it is kept: #140 `00116` adopts it).
4. `git apply docs/handoffs/patches/FP-27-combo-140.patch` (supersedes `FP-24-combo-140.patch`).

What the patch holds:

- **Real caller** `backend/internal/pump/amend_correction.go`: the correction save
  (`PUT /pump/shifts/{id}` with `corrections`: `requestKey`, `reason`, `summarySales` by invoice id
  with litres and rate, `receipts` by receipt id with amount, `expenses` by shift expense id with
  amount, and the meters, tank allocations and counted cash that go with them). In one transaction:
  the round's evidence must stand first (an unexplained change stops it, nothing amended); receipts
  come down first with their allocations cut to the new invoice totals (`finance.AmendReceipt`); then
  `sales.AmendSalesInvoice` (same id, number, date, party; Common moves stock by the difference);
  then receipts go up; the shift's own journal is rebuilt from its rows (`shiftJournalDraft`) and
  amended in place (`ledger.AmendJournal`). Each voucher gets a request key derived from the save's
  key, the voucher and the phase, and the expected version it was read at. Each amendment is kept in
  `pump_shift_amendments` (round, voucher, request key, Common's amendment id, prior version, before,
  after, actor, reason); the round's evidence as it now stands is kept in
  `pump_shift_corrections.amended`; the save itself in `pump_shift_amend_requests` (a retry answers
  the first result, the same key with another body is `request_conflict`). Pump migration
  `00010_correction_amendments.sql`, module 1.9.0. Meters stay refused when a later shift follows them.
- **Evidence**: `postingEvidence` reads the amended lists in place of the reopen's, after checking that
  every amendment the round lists is one Common holds; any other change is still named.
- **Integration-only fixes**: one `moduleadmin` mount in `router.go`; pump `00001` guarded where
  `journal_sources` exists (see the blocker below); `SettleRecoveryOther` now called with its
  settlement ref.

Tests in the combination (all `Pump|FixedPump` DB tests pass there, 74 s):

- `TestPumpCorrectionAmendFlow` (new, through the pump's own save and reclose): 10 L to 15 L (invoice
  and receipt up, same numbers, stock 15), retry of the same save unchanged, same key with other values
  refused; 15 L to 8 L (receipt and allocation down first, stock 8, meter and tank allocation
  corrected); rate only (no stock move); shift expense ₹100 to ₹120 on the same `pump.shift` journal
  entry; at least 7 amendment records with round, request, prior version, actor and reason, one of
  them the journal; a forced failure (trigger) leaves pump rows and Common's vouchers as they were; an
  invoice cut below its unchanged receipt is refused with nothing changed; evidence clean; the
  salesman's handover corrected by naming the row it replaces; reclose succeeds; after a second
  reopen, a change made directly to the invoice is named and the next save is refused.
- `TestPumpCommonAmendCombo`, `TestPumpCommonRecoveryCombo` (settlement ref, a replay keeps the
  balance), `TestPumpCorrectionScope` (no `corrections` body is still `amend_pending`),
  `TestPumpHandoverRetry`, `TestFixedPumpShift`, `TestPumpApprovalVersion` pass there.
- **Upgrade**: a database released at this branch (core 113 with Duet's `00113`, pump 9) upgraded to
  the combination: core 116 to 125 applied (00124 operation keys, 00125 recovery settlements), pump
  10 applied, `pump.shift`, `pump.settlement`, `pump.claim`, `pump.cashdiff` registered in
  `journal_sources`. Fresh install passes with the guarded 00001. One `moduleadmin` mount
  (`router.go:195`), one `modguard.PurchaseBill` (`modguard.go:54`). Ownership checks unchanged.

Not covered, still open:

- The correction **screen** still sends no `corrections` body: the API path is real and tested, the
  form to enter a corrected sale in correction mode is not built (frontend, Duet, next).
- Credit slip, fleet and Net Loading lines in correction, bill-wise supplier payment, refund and
  advance, and approved employee recovery through the correction save: NOT RUN; they stay
  `amend_pending` in the combination too.
- `TestBusinessModules` in the combination: #140's admin refusal no longer names "pump" (wording).
- Browser: NOT RUN (no browser reaches a local app here).

### Blockers for Cursor (reported separately, not changed here)

1. **Pump `00001` on a fresh install with #140.** Reproducer: fresh database, #140 `e65d6e59` core
   migrations, then the pump module's unguarded `00001_fixed_pump.sql`: it fails near line 648 with
   `constraint "journal_entries_source_check" … does not exist`, because #140 `00117` removed that
   CHECK in favour of `journal_sources`. 00001 was applied by released demo builds, so it is not
   rewritten. Ask: a supported compatibility path in Common's module runner (for example, a known-module
   pre-step that registers the module's sources and lets 00001's CHECK rewrite be skipped), or Rajan's
   word that the guarded 00001 may replace it.
2. **#138 `00113_channel_settings`** uses the same core number as Duet's `00113`.
3. **INFRA-01, run 53281944364** ("Shell and compose checks", offsite fixture): Cursor's
   infrastructure; not a business failure; retention rules and checks not changed.

## 25. Round 6 (2 Jan 2027): FP-28 to FP-30

Refs read before the work: #126 `e0b04b5a` (base `demo`), #140 `d1fbfa21`, then `25ab1d47` (docs only,
`docs/handoffs/DUET-COMMON-FOUR.md`; no code change). Evidence labels: ON PR, COMBINED BUILD ONLY,
BLOCKED, NOT RUN.

| Item | Label | What changed | Proof |
|---|---|---|---|
| FP-28 correction screen | ON PR (form, guard, row ids); COMBINED BUILD ONLY (the save) | `frontend/src/components/pump/correctionform.tsx`, shown in `ShiftEditor` for a shift in correction. It names each posted row by id (summary sale by `invoiceId`, tender by `receiptId`, expense by cash line `id`, nozzle, tank), shows posted and corrected values side by side, the summary sales, receipts and expenses totals and each product's meter, billed plus summary, and tank litres worked out again, and sends only the changed rows: `PUT /pump/shifts/{id}` with `version` and `corrections {requestKey, reason, summarySales, receipts, expenses, readings, allocations, countedCash}`. A refusal is shown next to the row it names (the server's `list.index.field` is mapped back to the row sent) and keeps what was typed; `changed_meanwhile` says nothing was saved. A save whose answer did not arrive is kept (by shift, across a remount) with its key, version and body, the form is frozen, and Send again sends it unchanged; the answer's `amended.replay` says whether the server had already saved it. A double press sends one save. Server: `shiftView.correctionSave {supported, reason}`; `tenderView.receiptId`, `cashView.id`; `shiftInput.corrections`. On this branch alone `correctionSave.supported` is false with the reason (C-AMEND-1 not in this build): the form is read only and sends nothing, and a correction sent anyway is `409 amend_pending` with nothing changed; an open shift refuses a correction (`422 not_in_correction`). | ON PR: `fp28.test.tsx` (6): guard read only, no PUT; 10 L to 15 L then to 8 L through the screen with the exact bodies (only changed rows, version 7 then 8, new key); lost answer, remount, Send again with the identical body, "Already saved"; field error next to the expense row; `changed_meanwhile`; meters, tanks and litres locked on an earlier shift. `TestPumpCorrectionSaveGuard` (DB). COMBINED: the same form with `supported: true`, pump frontend tests 57/57. |
| FP-29 lost answer with the original version | COMBINED BUILD ONLY | `saveShift` looks up the committed request (company, shift, key) before the version check. It answers the first result only for the same operator, the same correction round and the same body (payload hash); otherwise `409 request_conflict` (another operator, another round, other values). The answer carries the latest view and `amended {replay: true, result}`. | `TestPumpCorrectionRetryAndRows`: two identical saves at once give one amendment, one stock effect (15 L) and one version step; the same save resent with the old version answers 200 replay with the newest version and changes nothing; same key with other values, another operator's key and a round-1 key in round 2 refused; a new key at an old version is `changed_meanwhile`. |
| FP-30 lock and row checks | COMBINED BUILD ONLY | `amendInPlace` checks every row before it changes anything: each nozzle and tank must be this shift's, each id once; with later shifts following, readings, allocations and any change of litres are refused; each UPDATE must touch exactly one row (`row_changed` otherwise); after a change of litres the meters, bills plus summary sales and variances, and tanks must agree for every product (`422 litres_unbalanced`). | Same test: a missing nozzle id, a tank of no shift, a nozzle twice, a receipt twice and a bad last expense line after valid lines are each 422 naming the field, with no amendment, audit, request, version, allocation or reading changed; a tank-only change is `litres_unbalanced` with nothing kept; on the locked shift allocation-only, reading-only and litre changes are refused and a money-only correction (rate 110, receipt ₹1,650) saves. `TestPumpCorrectionAmendFlow` adapted: its 10 to 15 L save now carries the meter and tank, as FP-30 requires. |

The twelve Shift Update functions, by state (PR = this branch; COMBINED = with the patch below):

| Function | Open | Closed | Correction, PR | Correction, COMBINED | Earlier-shift lock |
|---|---|---|---|---|---|
| 01 Nozzle Sale | edited | read only | `amend_pending` | closing by `nozzleId`; litres must reconcile | refused |
| 02 Sales By MOP | edited | read only | `amend_pending` | receipt amount by `receiptId` (same receipt, allocations cut or grown) | money allowed |
| 03 Credit Customer | edited | read only | `amend_pending` | refused first (`correction_lines_unsupported`) | refused |
| 04 Fleet Sale Customer | edited | read only | `amend_pending` | refused first | refused |
| 05 Fleet Sale Own Party | edited | read only | `amend_pending` | refused first | refused |
| 06 Apna Card Reconcile | edited | read only | `amend_pending` | refused first | refused |
| 07 DSM Shortage | edited | read only | `amend_pending` | refused first (no employee charged from a correction) | refused |
| 08 Shift Expenses | edited | read only | `amend_pending` | amount by cash line `id`, same journal entry | money allowed |
| 09 Credit Receipt | edited | read only | `amend_pending` | refused first | refused |
| 10 Payment Made | edited | read only | `amend_pending` | refused first | refused |
| 11 Net Loading (and Cash Loading) | edited | read only | `amend_pending` | refused first | refused |
| 12 Shift Final Reconciliation | read only | read only | read only | read only, worked out again after a save | read only |

Summary sales (litres and rate by `invoiceId`, same invoice id and number) and counted cash are
corrected in the combination as well. Shift Details, declared totals and handovers are corrected on
both builds. Role permissions are unchanged: `pump.shift` EDIT saves, `pump.day` APPROVE reopens.

Lines the correction does not take (credit slips, fleet and Own Party, Apna card, Net Loading, cash
loading, credit receipts, bill-wise supplier payment, refund, advance, recovery): the form does not
offer them, and in the combination a correction sent with any of them is refused before anything
changes (`422 correction_lines_unsupported`, proved for slips, fleet and payment lines in
`TestPumpCorrectionRetryAndRows`). BLOCKED on Common: #140 has no contract to amend a posted credit
slip invoice with its customer, a posted fleet or Own Party receivable, a posted party payment, refund
or advance, or an approved employee recovery (owner: Cursor, #140). A new-post API cannot amend them.

### Integration patch `docs/handoffs/patches/FP-28-combo-140.patch` (supersedes FP-27)

Apply order, from the repository root:

1. `git checkout 25ab1d47` (#140; `d1fbfa21` gives the same tree but its handoff doc).
2. `git merge <#126 head>`. Take #140's side in the 17 Common-owned files that conflict. For
   `backend/internal/archcheck/ownership.json` keep both sides' keys (Duet's module tables and
   #140's entries).
3. `git apply docs/handoffs/patches/FP-28-combo-140.patch` (checked with `git apply --check` on that
   merge, tree `a663c1c9` locally).

It holds FP-27 (the real caller over `sales.AmendSalesInvoice`, `finance.AmendReceipt`,
`ledger.AmendJournal`; pump migration `00010`; module 1.9.0), FP-29, FP-30, `correctionSaveOf`
answering supported, the ownership rows for `pump_shift_amendments` and `pump_shift_amend_requests`
and the pump calls into accounting, sales and organisation, one `moduleadmin` mount, the guarded pump
`00001`, and `modules_db_test.go` at 1.9.0 / schema 10 reading #140's "That module is not installed"
refusal.

Integration checks (COMBINED BUILD ONLY, 2 Jan 2027, synthetic databases):

- All `TestPump*`, `TestBusinessModules` and `TestModules*` DB tests pass (50 s).
- Fresh install: core to 00126, pump to 10, `pump.shift`, `pump.settlement`, `pump.claim`,
  `pump.cashdiff` in `journal_sources`, `pump_handover_requests` and `pump_shift_amend_requests` present.
- Upgrade: a database released at this branch (core 110 to 113 with Duet's `00113`, pump 9) upgraded
  with the combination: core 116 to 126 applied, 113 kept, 114 and 115 not applied, pump 10 applied.
- One `moduleadmin` mount (`router.go:195`); one `modguard.PurchaseBill` constant (`modguard.go:54`).
- `internal/archcheck`: three findings remain, `upward-call: inventory (layer 4) -> accounting`,
  `-> organisation`, `-> sales`. #140's layer map places plug-in modules (ownership `inventory`) at
  layer 4 beside the modules they call. Owner: Cursor (#140 layer map). Not disabled.

Still BLOCKED:

- Pump `00001` rewrites `journal_entries_source_check`; on #140 (`00117` replaces it with
  `journal_sources`) an unguarded fresh install of the pump module fails. The patch guards it where
  `journal_sources` exists. Changing the released `00001` itself needs Rajan's word (it is applied on
  demo databases). Reproduce: fresh database at #140, apply pump `00001` from this branch.
- Browser walkthrough of the form: NOT RUN (the remote browser cannot reach a local server).

## 26. Round 7 (2 Jan 2027): FP-31 and FP-32

Reviewed head `2c523548` (base `demo`). Refs read first: `duet-d3` `2c523548`, `demo` `4acfc140`,
`main` `0ffbc9f1`, #140 `25ab1d47`. Evidence labels: ON PR, COMBINED ONLY, BLOCKED, NOT RUN.

| Item | Label | What changed | Proof |
|---|---|---|---|
| FP-31 unsaved correction vs a refresh | ON PR | `correctionform.tsx`: the form keeps a baseline (row ids, posted values, version, correction round, and the shift it was read from) and `correctionBody(baseline, values, …)` diffs against it, never against the latest read. A row the baseline lacks is not sent (no TypeError for a missing invoice). A newer version or round read while the form holds changes shows "Saved by someone else meanwhile": the changes stay visible, Save is disabled, and the operator picks Discard my changes or Review my changes on the newer figures (`reconcile`): untouched rows take the newer figure, rows both changed keep the operator's figure and are named, a changed row that is gone is dropped and named. Nothing adopts a newer version silently. Server: `shiftInput.correctionRound`; a correction whose round is missing or moved is `409 changed_meanwhile` before the guard (the version check was already there). | `fp31.test.tsx`: the reproduction (v7 rate 100 → 105, operator B's v8 expense 65): the old diff sends expense 40; after review the body is the rate only, version 8, round 1, expense 65 kept; conflicts, dropped and added rows; stale blocks Save; discard. `TestPumpCorrectionSaveGuard` (DB): no round, another round and an older version each `409 changed_meanwhile`, nothing changed, then `amend_pending`. |
| FP-32 retries and remounts | ON PR | Attempts keyed by company, branch, operator, shift and correction round, in page memory only (kept across a remount through a shared store). Only the attempt whose request key is still held settles; a late answer for one the page no longer holds changes nothing. Send again is guarded at once against a double press, rechecks `pump.shift` EDIT and the server's `correctionSave.supported`, and resends the original key, body, version and round. An unknown attempt can be set aside only after the server shows a newer version (the version check then refuses a duplicate). After a hard reload, a `sessionStorage` marker (key, version, round; no figures) tells the operator no answer came and whether the server's version moved. | `fp31.test.tsx`: lost answer, remount, Send again pressed twice sends one identical body, "Already saved"; late answer after the page's attempts were cleared (logout) settles nothing; another operator and a new round see nothing; no EDIT right: read only, nothing sent; hard reload: storage holds no figures, the marker says not saved at the same version and saved at a newer one. All 9 fail on `2c523548`'s form (its API had no baseline). |
| Standalone guard | ON PR | Kept: without Common, `correctionSave.supported` is false and a correction is `409 amend_pending` with nothing changed. | `fp28.test.tsx`, `TestPumpCorrectionSaveGuard`. |

Day Start and Shift Update coverage: Day Start is not changed by a shift correction (the day is
corrected through Day Correction, section 18). The twelve Shift Update functions keep the table in
section 25: in the combination only Nozzle Sale (closings), Sales by MOP (receipt amounts), Shift
Expenses, summary sales and counted cash are amended in place, and Shift Final Reconciliation stays
read only and is worked out again; Credit Customer, Fleet Sale Customer, Fleet Sale Own Party, Apna
Card Reconcile, DSM Shortage, Credit Receipt, Payment Made and Net Loading (with Cash Loading) are
refused before anything changes (`correction_lines_unsupported`). No correction makes a new posting,
and legacy reversed shifts are not recovered automatically.

Missing Common contracts (owner Cursor, #140), each needed to amend a posted line in place:
credit slip invoice with its customer and due date; fleet and Own Party receivable against the oil
company; Apna card settlement; approved employee recovery (DSM shortage); party receipt with its
bill-wise allocation (re-allocate across bills, partly settled bills); supplier payment with bill
allocation; advance received or paid and its later adjustment; refund against a receipt; Net
Loading and Cash Loading oil-company ledger entries with the 0.10% TDS.

### Integration patch `docs/handoffs/patches/FP-31-combo-140.patch` (supersedes FP-28)

Apply order: #140 `25ab1d47`, merge #126 head (take #140's side in Common-owned conflicts; keep both
sides' keys in `ownership.json`), `git apply docs/handoffs/patches/FP-31-combo-140.patch`, then
`go test ./internal/archcheck -run TestModulesDocDiagram -update` and
`go test ./cmd/api -run TestRouteInventory -update`. Checked with `git apply --check` on that merge.
Over FP-28 it places the round check after the committed-request lookup (a lost answer is answered
before the version and round are checked) and passes the round in the combination tests.
COMBINED ONLY: `TestPump*`, `TestBusinessModules`, `TestModules*` pass (85 s).

Browser: NOT RUN (the remote browser cannot reach a local app here).

## 27. Round 8 review (2 Jan 2027, FP-33 and FP-34, reviewed head 4fb392f7)

Refs read first: `duet-d3` `4fb392f7` (no commits since), `demo` `4acfc140`, #140 `25ab1d47`, main
`0ffbc9f1`. Labels: ON PR, COMBINED ONLY, BLOCKED, NOT RUN.

| Item | Label | Change | Evidence |
|---|---|---|---|
| FP-33 a lost save keeps its baseline | ON PR | `correctionform.tsx`: an attempt carries the baseline it was made from (version, round, rows, figures) beside its draft, in page memory only. A form opened again, also on a newer version, starts from that baseline and renders its rows, so a stale refusal keeps exactly the operator's edit and the review on the newer figures keeps what the other operator saved. Rows missing from a draft no longer crash the row renderer. Another operator's attempts leave memory when this one opens the form; a marker for the attempt still in memory is not taken as a lost one. | `fp33.test.tsx` (FP-33, 4): v7 rate 105 lost, B saves expense 65 and adds invoice i2 as v8, reopened on v8 the draft shows 105 and 40 against v7, Send again goes with the same key and body, the stale refusal blocks Save, review keeps 65 and sends only the rate at version 8; added and removed receipts, expenses and meter rows on v8 neither break the form nor enter the save; a replay after reopening shows Already saved; another operator and a later round start clean. |
| FP-34 outcome by request key | ON PR (form and endpoint); COMBINED ONLY (found) | `GET /pump/shifts/{id}/correction-status?requestKey=` (EDIT on the shift's branch; the sender's own record only) reads `pump_shift_amend_requests` where it exists. Found proves the save committed; a newer version without it proves it did not (a save carries its version); the same version is not known yet. The form asks it after a hard reload and on Check status, blocks Save while the outcome is unknown, offers Check again or Set it aside, and clears only the marker of the same key. It takes no input while the shift recloses, its close status is unknown or another part saves (the parent passes `held`); Reclose stays blocked while a save is unanswered. EDIT is checked for the shift's branch. | `fp33.test.tsx` (FP-34, 7); `fp31.test.tsx` hard-reload test now asks by key. `TestPumpCorrectionSaveGuard`: not found with the shift's version and round, malformed key 422. 10 of the 11 new tests fail on `4fb392f7`. Combination: `TestPumpCorrectionAmendFlow` asks the status of the saved key (found) and of an unknown key (not found, current version). |

Kept: the standalone `amend_pending` guard, Day Start, Shift Update and the twelve child menus as
in section 26 (their tests are unchanged and pass), and the refusal of unsupported lines beside a
correction in the combination (Credit Customer, Fleet Sale Customer, Fleet Sale Own Party, Apna Card
Reconcile, DSM Shortage, Credit Receipt, Payment Made, Net Loading and Cash Loading), each waiting on
its own Common amendment as listed in section 26. Nothing is reposted as a correction.

### Integration patch `docs/handoffs/patches/FP-33-combo-140.patch` (supersedes FP-31)

Apply order as for FP-31: #140 `25ab1d47`, merge #126 head (take #140's side in Common-owned
conflicts, keep both sides' keys in `ownership.json`), `git apply`, then regenerate the module diagram
and the route inventory. Checked with `git apply --check` on that merge. Over FP-31 it keeps the
status endpoint beside the supported save and adds its checks to the amendment flow test. COMBINED
ONLY: `TestPump*`, `TestBusinessModules`, `TestModules*` pass (90 s).

Browser with two tabs and branch rights: NOT RUN (the remote browser cannot reach a local app here).

## 28. Round 9 (3 Jan 2027, FP-35 and FP-36, reviewed head 4991b4ae)

Refs read first: `duet-d3` `4991b4ae` (no commits since), #140 `25ab1d47`. Labels: ON PR, COMBINED
ONLY, BLOCKED, NOT RUN. Kept from section 27: the remount baseline, the stale-edit review, the
original request replay, the request-key lookup, and the standalone `amend_pending` guard.

| Item | Label | Change | Evidence |
|---|---|---|---|
| FP-35 hold Reclose through hard reload and status recovery | ON PR (form, hold, release endpoint); COMBINED ONLY (release finding a committed save) | `correctionform.tsx` exports `correctionHold` / `useCorrectionHold`: an attempt on its way or unknown, a marker of this operator's lost save, or a confirmed save whose shift is not on screen yet holds the shift. `pump.tsx` reads it from the first render: Reclose, Close, variance approval, the main Save and the other shift parts (fieldset) are held, and `closeBlock` names it. Set it aside is gone: dismissing never clears the marker. New `POST /pump/shifts/{id}/correction-release {requestKey, version}` (EDIT at the shift's branch) locks the shift: the operator's record with that key is answered as found; otherwise at the same version the version moves on by one with audit `pump.correction_released`, so the lost save, carrying the old version, is refused if it arrives; an older version changes nothing, a newer one is 409. The marker is read on every render and on the `storage` event, so a newer marker from another tab is looked up in its turn; the lookup starts again when the shift is no longer held or the EDIT right returns. | `fp35.test.tsx` (FP-35, 6): reload with found=false at v7 holds Reclose before the status answers and sends no close; Release moves to v8 and frees Reclose on the newer shift; a timed-out read keeps the hold and a late commit found on Check again finishes on the saved shift; another operator is neither held nor reads or clears the marker; without EDIT the lookup waits and runs by itself when EDIT returns; a newer marker written during the lookup is looked up and keeps the hold. `TestPumpCorrectionSaveGuard`: release ahead 409, release at the version moves it by one with one audit row, the late save is then refused `changed_meanwhile`, a second release and one without a version change nothing / 422. |
| FP-36 finish a confirmed save once | ON PR | Check status finding the key drops that attempt at once (a later answer to Send again settles nothing), records the confirmed version, reads the current shift and hands it to the screen (`onSaved`), so the form starts from it with the confirmed edit acknowledged; an edit made since is kept (reconciled against the confirmed values). A failed read keeps the hold and offers Load the saved figures. Send again is disabled while Check status reads; Check status is disabled while Send again is on its way. A `changed_meanwhile` refusal reads the newer figures and offers no save until they are in (Read them again). Close, reclose and variance approval use APPROVE at `shift.branchId`, as the server's transaction does (it opens only the branches where the right is held). | `fp35.test.tsx` (FP-36, 7): expense 40 to 60 lost, found at v8: 0 changes, no stale note, Reclose free, one PUT; failed refetch holds and Load finishes; a shift already at v9 is taken without a stale warning; Send again during Check status sends nothing; a stale refusal blocks Save until the newer figures; APPROVE only at another branch blocks Reclose, Close and variance approval with nothing sent. 12 of the 13 new tests fail on `4991b4ae`. |

Kept: Day Start, Shift Update and the twelve child menus as in section 26 (tests unchanged, pass),
the refusal of unsupported lines beside a correction and of legacy recovery. Nothing is reposted as a
correction.

### Integration patch `docs/handoffs/patches/FP-35-combo-140.patch` (supersedes FP-33)

Apply order as before: #140 `25ab1d47`, merge #126 head (take #140's side in Common-owned conflicts,
keep both sides' keys in `ownership.json`), `git apply`, regenerate the module diagram and the route
inventory. Checked with `git apply --check`. Over FP-33 it adds to `TestPumpCorrectionAmendFlow`: a
release of the committed key finds it and changes nothing; a release of a key that never arrived
moves the version on, and that save sent late at the old version is refused with nothing changed.
COMBINED ONLY: `TestPump*`, `TestFPR*`, `TestBusinessModules`, `TestModules*` pass (94 s).

Browser with two tabs and branch rights: see the final Round 9 section of the Moving Pump handoff.

### 28.1 Round 9 integration, upgrades, browser and INFRA-01 evidence

Disposable integration (not pushed): main `0ffbc9f1` + #140 `25ab1d47` (Duet resolution), then #126
with `FP-35-combo-140.patch`, #137 `c64cea9f`-era with `MP-23-combo-140.patch`, #133 `cbcafb15` with
`HT-11` then `HT-16`, #136 `6f90c3b0` with `CNF-17`, the Duet `00113_plugin_registry_business.sql`
dropped (adopted by #140's `00116`), `purchase/bills.go` kept as #140 has it (`module_owned`). Every
patch applied. COMBINED ONLY results:

| Check | Result |
|---|---|
| vitest, eslint, tsc | 994 tests pass; no lint or type errors |
| `go test ./...` | pass except `TestRepositoryBoundaries`, the same four findings as the Round 8 integration (handling → plugin; inventory → accounting, organisation, sales): owner Cursor with #140 |
| DB `TestPump*`, `TestFPR*`, `TestMovingPump*`, `TestCNF*`, `TestHandling*`, `TestBusinessModules`, `TestModules*` | pass (200 s); `TestFinanceApproveChecksVersion` with the variable fails: 200, posted `DIBRPY2627000001` |
| Fresh install | schema 126; pump 10, mpump 5, handling 8, cnf 4 |
| Upgrade main 115 → 126 | 11 migrations, journals 8 → 8, all four modules applied |
| Upgrade demo 113 (#126 `4fb392f7`, pump 9, synthetic tank UPG-T1) → 126 | the Duet `00113` record archived, 14 migrations from 112, journals 8 → 8, tank kept, pump 9 → 10 |

Day Start and Shift Update for both pumps: covered by the unchanged stage and shift suites, which pass
on each PR and in the integration. Fixed Pump's twelve child menus stand as recorded in section 26
(working, read only in correction, or refused beside a correction in the combination); no amendment was
added for the refused ones, and legacy recovery stays refused. Nothing is reposted as a correction.

Browser journeys with two real tabs and distinct branch rights: NOT RUN. There is no local browser in
this environment and its download is refused by the network policy; the remote browser cannot reach a
local app; CI has no browser runner. The two-tab cases are covered by component tests with shared
storage and storage events (fp35, mp23, ht21, cnf23).

INFRA-01 (`Shell and compose checks`, run 53336234495 job 165178016465, and again on 834eaa68 run
53350615902 job 165224027500): 72 offsite tests pass, `a locally rotated file keeps its remote
confirmation while the remote copy is still present` fails. `demo` (`4acfc140`) and `duet-d3` do not
contain main's `619050a2` ("Keep the offsite rotation check inside its keep window"), which sets
`OFFSITE_KEEP_DAYS=4000` in `deploy/production/tests/offsite-tests.sh` because the December 2026
fixture names fall outside the default 30-day keep window once the calendar passes it. Reproduced here:
on `duet-d3`, `bash deploy/production/tests/offsite-tests.sh` gives 72 passed, 1 failed; the same run
with main's file gives 73 passed, 0 failed. The fix belongs to the infrastructure owner by updating
`demo` from main; it is kept out of this business PR.
