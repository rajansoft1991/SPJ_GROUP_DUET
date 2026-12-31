# Petroleum Fixed Pump: functional specification and implementation evidence

Duet, from 30 Dec 2026, on Rajan's prompt "DUET – PETROLEUM FIXED PUMP COMPLETE DEVELOPMENT" (draft PR
#126, branch `duet-d3`, demo only). Reference: Rajan's read-only inspection of the old Shivagro ERP's
Petroleum module (Hariharganj, Reliance pump), 4 Daily Update and 12 Shift Update screens. No data from
that ERP is copied here; every figure in the demo and tests is synthetic. Fuel On Call stays as built.
Moving Pump is a separate business, on hold (Rajan: fully standalone, its bowser fills elsewhere).

31 Dec 2026: the Correction Mode rework (reopen and reclose, person categories, four rate types, typed
fleet cards, Apna Card Reconcile and Net Loading links, declared totals, Final Reconciliation) is in
PETROLEUM-FIXED-PUMP-CORRECTION-MODE.md, with its gap matrix, posting matrix and evidence.

## 1. What #126 already had (30 Dec, head 37f0be8e)

Fuel station module `pump` (schema 1.2.0): tanks with calibration charts, dispensers, nozzles mapped to
tanks, dated rates (rate change inside a shift), branch setup (summary party, cash, bank, UPI, card and
fleet clearing accounts), days (one per branch and date) and shifts (1 to 9 per day), meter readings
per nozzle per shift (opening, closing, testing, salesman, meter change with approval, hand-over between
salesmen), tenders (cash, UPI, card, fleet, credit), cash lines (collection, expense, employee payment,
return, transfer out, salesman shortage, excess), credit slips (customer, vehicle, product, litres,
rate, slip no, one invoice each), cash hand-overs (salesman to shift manager, shift to day manager),
tank dips with book comparison and second-person check, density register, 5-litre measure checks,
tanker receipts with dip and density check, shift close posting summary sale invoices, receipts and
cash lines through Common's sales, receipt and ledger engines, shift take-back, day close (all shifts
closed, closing dip of every tank, densities and measure checks), DSR, salesman-wise report, shortages,
stock check, margin, Petroleum MIS, settlements, complaints, claims, compliance register.

## 2. Screen-wise matrix (the 16 Shivagro screens)

Columns: Had = in #126 before this work; Build = what this work adds. Status is updated as slices land.

| # | Screen | Had | Built | Status |
| --- | --- | --- | --- | --- |
| A1 | Day Start | Day open by date only | EOD no, reference no, manager in charge, start and end time (06:00:01 to 05:59:59 next date by default), shifts operated 1 to 5, rate snapshot per product; carry forward from the last day | Done, 625ce7dd |
| A2 | Tank Position | Dips (any time) | Morning position per active tank: ATG temp, height, stock, water, manual dip (cm) or stock, morning density; manual stock becomes the tank's dip (book comparison, second-person check) | Done, e827054d |
| A3 | Meter Reading | Shift opening readings | Morning opening per nozzle, from the last closing; opens the first shift | Done, e827054d |
| A4 | MIS Report | Petroleum MIS (period) | Daily MIS: RO code and name, previous day sale, opening stock, today's rates, narration, remark; print and export | Done, e827054d |
| B0 | Shift header | Shift no, status, opening cash | Reference no, sequence, supervisor, start and end time (first shift starts with the day, last ends with it), day header and rates | Done, 208bd15e, cb4baafa |
| B1 | Nozzle Sale | Readings, testing, salesman | 12 columns: Sr-DU-Nozzle, product, opening, closing, dispensed, pump test, net qty, EOD rate, amount, Amount As Per Company (filled with litres × rate until changed), difference, DSM; product and grand totals | Done, 208bd15e, 06aa41c8 |
| B2 | Sales MOP | Tenders (5 modes) | Branch MOP master (cash, UPI, card, fleet card, cash or bank ledger such as Cash Reliance Office), tenders by MOP posted into its account; Rounding Off (up to ₹10) and Reliance System Invoice Difference to Direct Income or Expense; Sales MOP view against the nozzle sale | Done, 82a51cda |
| B3 | Credit Customer | Credit slips | Rate type (pump or customer rate); challan once per branch (existing) | Done, 82a51cda |
| B4 | Fleet Customer | Fleet tender (amount only) | Fleet card master (card no, name, customer, own flag); fleet sale lines (card, vehicle, product, rate, qty, amount, challan) posted as receipts into fleet card clearing | Done, 06aa41c8 |
| B5 | Own Party | none | Own card draws: Dr fleet card clearing, Cr own card account; the litres are sold once, to whoever took them | Done, 06aa41c8 |
| B6 | Apna Card Reconcile | none | How own-card fuel went (cash, PhonePe, card, credit); the shift cannot close until it meets the own draws | Done, 06aa41c8 |
| B7 | DSM Shortage | Cash line shortage to Salary advances | Named DSM Shortage; payroll recovery waits for Common C-PAY-1 | Done (label), cb4baafa |
| B8 | Shift Expenses | Cash line expense with account | Named Shift Expense (expense head = account) | Done (label), cb4baafa |
| B9 | Credit Receipt | Collection, cash only | Mode of receipt (cash, UPI, card, cheque, transfer); only cash in the drawer; receipt through Common | Done, cb4baafa |
| B10 | Payment Made | Employee payment, transfer out | Payment to a party (supplier) by any mode, on the party's account | Done, cb4baafa |
| B11 | Net Loading and Cash Loading | none | Net Loading = fleet card sale at the nozzle (B4), summed by card; Cash Loading = customer tops up a card: Dr cash or bank, Cr fleet card clearing | Done, 06aa41c8 |
| B12 | Reconciliation | Shift check and close | Total Nozzle Sale, Cash Loading, Dues Receipt, Collection Total, Payment Made, Grand Shift Total; Sales Overview of ten groups with drill-down; print | Done, e254a1be |
| R1 | Past Days Records | Day list | 15 columns, search, sort, rows, export | Done, 625ce7dd |
| R2 | Shift Sale Records | none | 19 columns (products as columns), supervisor and date filters, export, View | Done, 208bd15e, e254a1be |

## 3. Decisions waiting for Rajan

Built parts never post these until he answers; the screens record them and the reconciliation shows them.

1. **Net Loading.** Answered by Rajan (30 Dec): it is a fleet card sale at the nozzle on the oil
   company's behalf, not money loaded on a card. The customer pays nothing; the oil company credits the
   amount in the next day's ledger less 0.10% TDS. Duet's choice (Rajan left the account to Duet): the
   sale lands in the fleet card clearing account (a receivable from the oil company, the account the
   fleet tender already uses); when the oil company credits it, the settlement records the 0.10% TDS
   as TDS receivable and clears the rest.
2. **Own Party.** Answered by Rajan (30 Dec): own-party cards are the oil company's fleet cards that
   Rajan holds himself, loaded like a customer's. Fuel drawn on them at the pump is then given to cash,
   PhonePe or his own credit customers, and the oil company credits the pump's ledger the next day, as
   for Net Loading. Duet's reading for the posting (to confirm in review): an own-card line moves the
   amount from the own fleet card balance (an asset, Rajan's money on the cards) to the fleet card
   clearing account (receivable from the oil company); the litres themselves are sold once, to the
   customer who received them.
3. **Fleet Reconcile (Apna Card Reconcile).** Answered by Rajan (30 Dec): it matches the fuel drawn on
   own-party cards with how that fuel was disposed of: cash, PhonePe, card or credit to named customers
   (for example ₹1,00,000 drawn = ₹10,000 cash + ₹30,000 PhonePe + ₹20,000 card + ₹40,000 credit). Each
   part posts to its own account or customer ledger, and the parts must add up to what was drawn.
4. **Sales MOP kinds.** Answered by Rajan (30 Dec): Sales MOP splits the nozzle sale value by how it
   was received (cash, card, PhonePe, credit) and must meet it. "Cash Reliance Office" is a cash ledger
   of that name (built as a ledger MOP). "Reliance System Invoice Difference" is the gap between Duet's
   nozzle sale and the oil company system's total: a small one goes to Rounding Off, a larger one to
   this head, each to Direct Income or Direct Expense (built: shift adjustments, Rounding Off up to ₹10,
   posted against the summary party at close).
5. **Cash Loading in the shift summary.** Answered by Rajan (30 Dec): Cash Loading is the reverse of
   Net Loading. A customer pays the pump cash or a cheque to top up their fleet card; the pump loads the
   card and keeps the money, and the oil company debits the pump's ledger the next day. Rajan confirmed
   Collection Total = Nozzle Sale + Cash Loading + Dues Receipt and Grand Shift Total = Collection Total
   − Payment Made.
6. **Amount As Per Company.** Answered by Rajan (30 Dec): nozzle-wise in Nozzle Sale, filled from the
   shift rate × litres and changed where the oil company's figure differs; the difference is the
   Reliance System difference (one nozzle carries one product, so nozzle-wise is product-wise). Built:
   the column shows the litres at the rate until changed, and the Sales MOP shows the total difference
   to put as Rounding Off or Reliance System Invoice Difference.
7. **Day start time.** Answered by Rajan (30 Dec): 06:00 on every pump (the Day Start default).

## 4. Slices and evidence

Pump schema 4 (`internal/pump/migrations/00004_fixed_pump_screens.sql`, module 1.3.0), not applied
anywhere live. Database tests (synthetic data, isolated test databases):

- `TestPumpDayStart`: header rules, EOD number once per branch, rates equal the master's, overnight day.
- `TestPumpDailyUpdate`: tank position, meter reading, MIS, shift header, nozzle sale amounts, Shift Sale Records.
- `TestPumpSalesMOP`: MOP master, tenders by MOP posted into the MOP account, rounding off journal, Sales MOP, rate type, one-shift day runs with the day.
- `TestPumpFleetCards`: fleet cards, fleet sale receipts, own card journal, Apna Card Reconcile check, Cash Loading, Credit Receipt by UPI, Payment Made, Shift Reconciliation totals.
- Existing Fixed Pump, reversal, module install and plug-in tests still pass.

Local run on e254a1be: `go test ./...` (all packages, with the readiness, release, roles and backup
suites given their databases), archcheck, route inventory, `tsc`, `vitest` (706 tests) and `eslint`
all pass.

## 5. Left open

- Payroll recovery of a DSM shortage (Common C-PAY-1) and credit-limit hold on credit slips (Common C-HOLD-1).
- Payment Made and the rounding off post on the party's account through Duet's plug-in journal; they are
  not allocated to particular bills (Common allocation API).
- Screens were checked by tests; screenshots on a running demo come with the petrodemo walkthrough.
