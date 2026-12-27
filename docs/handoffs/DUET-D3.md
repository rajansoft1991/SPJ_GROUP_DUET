# Duet D3: industry workflows, Advanced Reporting and UAT pack

Third and last Duet PR of the final UAT assignment (Rajan, 2026-12-26 23:40 IST). Branch `duet-d3`
on main after #121 (D2) and #122; draft PR #126. Migration 00104 (00103 is Cursor #125; merge #125 first).

| Slice | What | State |
|---|---|---|
| D3.1 | Petroleum Fixed Pump: module `pump` (off unless enabled), tanks, nozzles, nozzle-to-tank history, pump rates by moment, Day Manager day, Shift Manager shift, meter readings with testing returned, billed litres, summary sale at the pump rate or documented variance, tank split, tenders, cash count, close only when all agree; tank dips with second-person check (migration 00104). Full flow (Rajan, 27 Dec): HSD and MS over several tanks; billed litres are approved sales invoice lines, each counted by one shift only; a salesman named on every nozzle that sold; close held while any stock, tank, tender, cash or dip difference is open; closing posts each summary sale as an approved sales invoice to the branch's cash party and each cash, UPI and card tender as an approved receipt into the branch's cash or bank account against those invoices, and an approved dip difference posts a stock adjustment, through the shared stock and ledger engines, once (retry makes no second voucher) | Server and tests built (TestFixedPumpShift: two shifts and the next dip) |
| D3.2 | Fixed Pump screens: setup (tanks, nozzles, rates, summary sale party), days and shifts, shift readings with salesman, bill lines to tick (a line counted elsewhere is locked) and the close check, tank dips with approve and reject; register by product, tank, tender and Salesman Wise; menu group Fuel station | Built (pump.test.tsx) |
| D3.3 | Group map fixture: 4 categories, 10 sub-categories, 14 types on the six levels; Fuel station module only on pump types. Other industries' workflows follow on their own decisions | Fixture built (TestUATGroupMap) |
| D3.4 | UAT pack and acceptance checklist for Cursor C3 (docs/uat/DUET-UAT-PACK.md); MIS by month (GET /reports/mis: sales and purchase taxable less notes, spread, top customers and items; each side under its own report right) | Pack written, MIS built |

## Contracts with Cursor (named handoff)

- The pump posts only through the shared engines and adds no posting rule of its own: the summary
  sale is an ordinary approved sales invoice (shared SI number series, stock.SalesInvoice,
  ledger.SalesInvoice, negative stock rule without override) and the dip difference an ordinary
  stock adjustment, reason physical count (shared SA series, stock.Adjustment, ledger.Post). A cash,
  UPI or card tender is an ordinary approved receipt (shared RC series, allocation to the summary
  invoices, ledger.Payment) into the cash or bank account chosen in setup; a credit tender stays owed
  by the summary party. Each
  voucher carries a key derived from its source and the pump keeps its id (unique), so a retry finds
  it. Reviewed cross-module writes are listed in archcheck/ownership.json.
- Fuel is now in the item stock engine: bills, summary sales and dip adjustments move it.
- Still open, not built: an employee shortage receivable, and naming the customer behind a credit
  tender (today it stays owed by the summary party).
