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
| 3 | Sales By MOP, fleet sales, Apna Card, DSM shortage, expenses, credit receipt, payment made, Net Loading, accounting | Done (posting runs at close, stage 4) |
| 4 | Shift Final Reconciliation, Day and Shift Correction Mode, full regression, the remaining deliverables of this document | Later |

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

1. A Net Sale is invoiced at billed quantity × billed rate; the unit's stock leaves by actual litres
   (litres apart from the invoice as a stock adjustment at cost); actual − billed amount to Invoice Rate
   Difference against the summary party.
2. Tanker shortage and excess: stock adjustment at cost, shortage to expense, excess to income; no person
   charged automatically.
3. A test returned to the unit moves no stock; a flush test (now allowed) leaves at cost to Pump Expenses.
4. Net Loading as at the Fixed Pump: oil company credits next day less 0.10% TDS, through fleet card
   clearing.
5. One shift a day (branch default).
6. Net Sale is the sale; Sales By MOP and fleet vouchers only show how its money came in.

The posting preview (Shift money, Posting preview) lists every voucher a shift will post and any account
still to set. Posting itself runs at shift close, in stage 4.

### Evidence

`TestMovingPumpStage3` on synthetic data: 22 standard modes (none twice); allocation mode and an
adjustment mode with no account refused; card name unlike the master refused; a Net Sale settled twice
refused; a customer card as own refused; Apna above its own-card line refused, and the own line cannot
be cancelled under it; customer as DSM shortage refused; payment by a receipt-only mode refused. Summary:
Nozzle ₹10,000, billed ₹11,000, difference −₹1,000, Cash Loading ₹2,000, dues ₹700, collection ₹12,700,
payments ₹200, grand ₹12,500, Net Loading ₹1,000. Preview names missing accounts, none after they are
set; no entry moved stock; a cancelled entry stays listed and leaves the totals. `money.test.tsx` checks
the summary, the mode list and the preview.

## Owner decisions (prompt section 32)

Decisions 1 to 6 were settled by Rajan's yes on 31 Dec 2026 to the six posting rules above.
