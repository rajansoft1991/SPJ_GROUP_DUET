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
- Cash in and out of the drawer besides sales posts at close too: a collection as a receipt from
  its customer (on account), a salesman's shortage or a payment to an employee to Salary advances
  (recovered through payroll), an expense, return or transfer out to its account, against the cash
  account. That last entry uses a new ledger source, `pump.shift` (ledger.PumpShift), the one
  engine addition in this demo; it belongs in the module posting contract Cursor will set.
- Credit slips: the litres a credit customer's vehicle took (slip number, customer, vehicle number,
  product, litres) count toward the shift like a bill, at the pump rate. At close each posts as an
  approved sales invoice to that customer, the slip and vehicle on it, through the same invoice path
  as the summary sale (one shared invoicer); a slip number is used once at a branch.
- Tanker receipts: an approved purchase bill line of the tank's product at the branch is unloaded
  into a tank once, with the tanker number, the dips before and after, the challan and measured
  density and the temperature. Litres the tank took (dip after less dip before) that differ from the
  bill, or a density more than 3 kg/m3 off the challan (a default, not an owner decision), wait for a
  second person; an approved litres difference posts as a stock adjustment (the bill already brought
  the billed litres in), a rejected receipt keeps the billed litres in the tank's book. The tank's
  book now takes received litres only from tanker receipts (the free "received since" box is gone).
  A pending receipt holds shift and day close, like a pending dip.
- DSR (Daily Stock Register) in the Pump register, per pump day and tank: opening dip (last dip of
  an earlier day), tanker receipts, meter, testing, sales (closed shifts' tank litres), book closing
  (opening + receipts − sales), closing dip (the day's last dip), variation and variation % of sales,
  with totals per tank. Rejected dips are left out. Up to three months at a time.
- Rate change inside a shift: a pump rate that takes effect while a shift is open asks each nozzle
  of that product for its meter reading at that moment (between opening and closing, later changes
  not lower); the shift cannot close without them. A summary sale or credit slip uses one of the
  rates in effect during the shift (with one rate the slip may leave it out). The Salesman Wise
  report values litres after each change at the new rate. A new rate may not take effect at or
  before the branch's last closed shift (no reaching back into closed shifts), and one product has
  one rate per moment.
- Fuel On Call Delivery: a delivery branch (its own branch, per G5) keeps a bowser, a tank of kind
  bowser with the registration of its vehicle. It is filled from the pump by an ordinary stock
  transfer; once the branch confirms the transfer arrived, the bowser records the fill as a tanker
  receipt against the transfer line (same dips, density and check as a tanker). Trips run as shifts
  on the bowser's meter, and each delivery is a credit slip that names the customer, the vehicle or
  machine filled and the site; at close each posts as an approved invoice to its customer with the
  vehicle and site in its notes. TestFuelOnCallDelivery.
- Delivery charge: a delivery branch picks the service item (with its SAC and GST) a charge is
  billed as, and optionally a rate a litre, tax included. Each delivery takes its own charge or that
  rate; the charge is the invoice's second line, the fuel the first.
- Delivery orders (Fuel station › Delivery orders): a customer's delivery booked before a trip
  (customer, site, vehicle or machine, product the bowser holds, litres, when wanted), numbered per
  branch. A delivery on the trip names its order and takes its customer, product, site and vehicle;
  the order reads delivered when the trip closes. A booked order can be cancelled with a reason,
  not while it sits on an open trip's delivery; a cancelled or delivered order cannot be delivered.
- Billing hold: pump bills (summary sales, credit slips, deliveries) obey the ERP's billing switches
  (company or branch billing off, product Stop Billing): the shift's close check names the hold and
  the close is refused. The party block (credit limit, bill overdue 60 days) is not in Common yet;
  pump bills follow it once Cursor builds it.
- Tank calibration chart (Pump setup): readings of dip in millimetres and litres. A dip or a tanker
  receipt's dips given in millimetres convert straight-line between readings; a reading outside the
  chart, or a tank without one, is refused.
- Meter replaced or reset: a nozzle's reading in a shift can carry the old meter's last reading,
  the new meter's first and why; the litres are (old last - opening) + (closing - new first)
  everywhere (close check, register, Salesman Wise, DSR), and the next shift opens on the new meter.
- Daily density register (Tank dips page): per tank per day, observed density and temperature and
  the density at 15 °C; one more than 3 kg/m3 off the density of the tank's last fill is flagged.
- Bowser trip log: a Fuel On Call trip names its driver (and helper) and the bowser vehicle's km at
  start and end; a trip closes only with them. Fuel On Call trips in the Pump register.
- Delivery location: a Fuel On Call delivery can be pinned where it was made, from the driver's
  phone (latitude, longitude, time); the trip's route lists the pinned deliveries in order with the
  straight distance between them. Live GPS tracking of the bowser would need a device on it and is
  not built.
- 5-litre measure check: each nozzle's check records what the measure read; off by more than 25 ml
  (the usual permissible error) fails, and a nozzle whose latest check failed cannot sell in a
  closing shift until a later check passes.
- Gaps closed after the full Petroleum review (overview doc G1 to G8): the day closes only when each
  active tank has a closing dip after the day's last shift; each product may carry an allowed loss
  (0 to 10% of its sales) and the DSR flags a loss beyond it; a credit customer may carry a vehicle
  list, and then slips and orders take only those vehicles; a fleet card tender posts as a card
  receipt into the branch's fleet card clearing account (close refused until one is chosen); a
  compliance register keeps licences, stamping per nozzle, tank calibration and safety checks with
  overdue / due in 30 days / valid; the counted cash may be entered note by note (₹2000 to ₹1) and
  must add up to the counted cash; a margin a litre report sets billed value before tax against the
  cost a litre bought in the dates, or the last purchase before them. VAT on fuel waits on Rajan.
- Petroleum as a plug-in (Rajan, 27 Dec: each business switched on or off from the admin
  dashboard): the company's module setting switches Fuel station off and on. Off hides its menu and
  refuses its routes; nothing is deleted, and on again shows every pump record and posted voucher
  as before. It refuses to go off while the company has an open day or shift, a dip or tanker
  receipt waiting for its check, or a booked delivery order (409 module_busy, with the counts).
  Contract for Cursor: a small shared hook `internal/modguard` (a module registers a guard; the
  module switch in `internal/admin/company.go` asks the guard of every module it turns off, by the
  module's effective state before and after the change). Cursor's module on/off architecture may
  replace it; the pump guard then moves with it.
- VAT on fuel (Rajan, 27 Dec, "omc company jma kar deti hai"): in Jharkhand and Bihar the OMC
  deposits the VAT, not the dealer. Fuel is billed at the VAT-inclusive pump price at GST 0 with no
  tax line, and no dealer VAT ledger is kept. Built that way already; nothing more to build.
- Second review (Rajan, 27 Dec, "Build all 10"): counter sales of lubricants and other products in
  a shift, billed at close to the summary party with their GST and paid by the shift's tenders;
  a tender or credit slip names the salesman who handed it in, and the shift shows each salesman's
  meter value against what they handed in; card, UPI and fleet card settlements post the gross out
  of the clearing account, the net into the bank and the charges to an expense (journal source
  pump.settlement); a tanker that unloaded short can be claimed from the oil company or the
  transporter, and money recovered posts to the bank (journal source pump.claim) or the claim is
  given up with a reason; a dip records water at the bottom; a nozzle whose stamping ran out holds
  the close until it is renewed; a credit customer may get a discount a litre off the pump rate;
  a credit customer statement lists the period's slips with invoice and due, to print or download;
  a shift opened without opening cash carries the last closed shift's float; the DSR, margin and
  statement download as CSV or Excel, and a closed shift prints.
- Serious-risk fixes (Rajan, 27 Dec, "Fix all 5"): a bill, receipt or stock document a pump shift,
  dip or tanker receipt stands on cannot be cancelled from Sales, Finance or Inventory (a shared
  cancel hook in internal/modguard, called by sales cancelInvoice, finance cancelPayment and
  inventory docs cancel; contract for Cursor); a variance, testing above the branch's limit
  (5 L a nozzle a shift by default, settable), a meter change and a counter sale below the item's
  price (its sale price with GST) each wait for approval by someone other than who entered them
  (POST /pump/shifts/{id}/approve), and a variance beyond the product's allowed loss needs the
  day's approver. An approval stays while the entry is saved again unchanged.
- Left for Common (Cursor): credit limit and 60-day block on credit slips (Rajan's D4), and GSTR-1
  reporting petrol and diesel as non-GST supply (Table 8) instead of nil-rated.
- Business and statutory check (Rajan, 27 Dec): pump days run in order (none before the branch's
  latest day); a day does not open once the recorded explosives (PESO) licence has run out; a
  complaint and suggestion register (OMC marketing discipline rules) records each complaint and is
  closed with the action taken. Checked and already covered: Legal Metrology stamping per nozzle
  and the 5-litre measure, density at receipt, DSR, PESO and fire safety dates, audit trail.
  Not needed for fuel: e-way bill (petrol and diesel are outside GST). Left for Common (Cursor):
  GSTR-1 non-GST for fuel, the credit limit block, TDS on purchases from the oil company
  (section 194Q) on the purchase bill, and e-invoices for credit slip bills to registered
  customers that carry a taxable delivery charge.
- Three more review rounds (Rajan, 27 Dec, "lets try for three more times"). Round 1, entry
  checks: a dip above the tank's capacity is refused; a pump rate more than 10% off the rate in
  effect needs confirming. Round 2, accounting: "credit" is not a tender (credit goes on a slip to
  a named customer); a card, UPI or fleet settlement takes no more than its clearing account holds
  at the branch up to the day; a claim recovery is not above the amount claimed; cash over the
  expected amount is a cash line of kind excess, credited to a named income account (never the
  drawer's own cash account). Round 3, statutory: a day closes only with that day's density of
  every tank that sold (density register) and a passed 5-litre measure check of every nozzle that
  sold. The 10% rate check is a Duet default, not Rajan's.
