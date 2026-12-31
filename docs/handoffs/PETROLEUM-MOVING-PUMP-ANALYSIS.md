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
| 2 | Shift, Tanker Detail, Pump Test, Transfer Qty, Net Sale Qty (actual and billed), Shortage/Excess, Total Transfer Breakdown | Next |
| 3 | Sales By MOP, fleet sales, Apna Card, DSM shortage, expenses, credit receipt, payment made, Net Loading, accounting | Later |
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

## Owner decisions still open (prompt section 32)

1. Ledger treatment of actual against billed quantity and rate differences.
2. Tanker shortage and excess valuation and who bears it.
3. Pump test fuel returned against flush consumed.
4. Any oil-company settlement difference for the Moving Pump.
5. More than one shift a day.
6. How Net Sale lines map to MOP and fleet allocations where they overlap.
