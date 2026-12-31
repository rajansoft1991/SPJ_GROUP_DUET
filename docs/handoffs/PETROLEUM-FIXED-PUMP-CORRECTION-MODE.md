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
| Reopen | Every receipt and invoice cancelled on today's date (stock returns), shift journal reversed | Common cancel adapters (C-REV-1) |
| Reclose | Posts again under keys of the new round | no duplicate voucher |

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
5. Reversal and repost are dated today (the cancel date), as decided for wrong entries (D1).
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
| L3 Accounting | Day screens post nothing; an approved tank dip keeps its own stock adjustment; day close posts nothing | Unchanged; the shift's own correction round reverses and reposts its vouchers once (shown in the test) |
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
