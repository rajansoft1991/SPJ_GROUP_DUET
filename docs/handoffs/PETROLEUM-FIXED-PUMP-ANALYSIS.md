# Petroleum Fixed Pump: functional specification and implementation evidence

Duet, from 30 Dec 2026, on Rajan's prompt "DUET – PETROLEUM FIXED PUMP COMPLETE DEVELOPMENT" (draft PR
#126, branch `duet-d3`, demo only). Reference: Rajan's read-only inspection of the old Shivagro ERP's
Petroleum module (Hariharganj, Reliance pump), 4 Daily Update and 12 Shift Update screens. No data from
that ERP is copied here; every figure in the demo and tests is synthetic. Fuel On Call stays as built.
Moving Pump is a separate business, on hold (Rajan: fully standalone, its bowser fills elsewhere).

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

| # | Screen | Had | Build | Status |
| --- | --- | --- | --- | --- |
| A1 | Day Start | Day open by date only | EOD no, reference no, manager in charge, start and end time (overnight 06:00 to 05:59 next day), shifts operated 1 to 5, HSD and MS rate snapshot; carry forward from the last day; Past Days Records (15 columns) | Slice 1 |
| A2 | Tank Position | Dips (any time) | Morning position per active tank: ATG temp, ATG height, ATG stock, manual dip (cm), manual stock from the chart, water, morning density; ATG vs manual difference; tank and product totals | Slice 2 |
| A3 | Meter Reading | Shift opening readings | Morning opening per nozzle grouped by dispenser, from the last valid closing | Slice 2 |
| A4 | MIS Report | Petroleum MIS (period) | Daily MIS: RO code and name, previous day HSD and MS sale, opening stock, today's rates, narration, remark; PDF and export | Slice 2 |
| B0 | Shift header | Shift no, status, opening cash | Reference no, sequence, supervisor, start and end time, rates; summary of six totals | Slice 3 |
| B1 | Nozzle Sale | Readings, testing, salesman | Amount as per company and difference per nozzle; HSD, MS and grand totals | Slice 3 |
| B2 | Sales MOP | Tenders (5 modes) | Configurable MOP types by kind (tender, receivable, shortage, expense, adjustment) with account; grand total vs nozzle sale | Slice 4 |
| B3 | Credit Customer | Credit slips | Rate type; challan duplicate check (exists); credit hold waits for Common C-HOLD-1 | Slice 4 |
| B4 | Fleet Customer | Fleet tender (amount only) | Fleet card master (card no, name, customer, own party flag); fleet sale lines per card | Slice 5 |
| B5 | Own Party | none | Own-party card lines, kept apart from customer fleet lines | Slice 5 |
| B6 | Fleet Reconcile (Apna Card Reconcile) | none | Reconcile lines linked to a fleet or own-party line; no second sale or stock issue | Slice 5 |
| B7 | DSM Shortage | Cash line kind shortage, to Salary advances | Shown as its own grid with remarks; payroll recovery waits for Common C-PAY-1 | Slice 6 |
| B8 | Shift Expenses | Cash line kind expense with account | Expense head grid | Slice 6 |
| B9 | Credit Receipt | Cash line kind collection | Mode of receipt; allocation through Common's receipt | Slice 6 |
| B10 | Payment Made | Employee payment, transfer out | Payment to a party with mode of payment | Slice 6 |
| B11 | Net Loading | none | Fund loading to a fleet card: card, amount, mode; not a fuel sale | Slice 5 |
| B12 | Reconciliation | Shift check and close | Summary (nozzle sale, cash loading, dues receipt, payment made, collection total, grand shift total) and Sales Overview of the ten groups with drill-down and PDF | Slice 7 |
| R1 | Past Days Records | Day list | 15 columns, search, sort, rows, export | Slice 1 |
| R2 | Shift Sale Records | none | 19 columns, filters, export, links | Slice 3 |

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

(Filled in as each slice lands: commit, tests, screenshots.)
