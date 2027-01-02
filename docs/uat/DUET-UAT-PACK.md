# Duet UAT pack and acceptance checklist (for Cursor C3 and Rajan)

Scope: the Duet D1, D2 and D3 work of the final UAT assignment (Rajan, 2026-12-26 23:40 IST).
Synthetic, isolated data only. No real customer record, production setting or live cutover is
covered by this pack. Rajan accepts UAT; Cursor C3 runs the cross-check on a fresh synthetic
database built from main once D2 and D3 are merged.

## How to run

1. Fresh database from main: `goose up` to the newest migration (00104 after D3; 00103 is Cursor #125).
2. Backend: `go test ./...` with `TEST_DATABASE_URL` pointing at an empty synthetic database.
   Readiness, backup and dbroles suites need their own environment (see docs/OPERATIONS.md).
3. Frontend: `npm ci && npx vitest run && npx tsc --noEmit && npx eslint .`
4. Manual walk: one synthetic group with the map in section A, two companies, two branches each.

Each line below names the automated test that proves it. A manual step is marked (M).

## A. Group map (six locked levels, G1 to G7 unchanged)

| # | Check | Proof |
|---|---|---|
| A1 | 4 categories, 10 sub-categories, 14 types build on the six levels without a new level | TestUATGroupMap |
| A2 | Fuel station module is on only for Fixed Pump and Moving Pump types | TestUATGroupMap |
| A3 | A company with a pump type sees the Fuel station menu; another company does not | navigation.test.ts (M: log in as each) |

## B. Universal Masters and common business (D2)

| # | Check | Proof |
|---|---|---|
| B1 | 19 reference catalogues list, add, edit and export through one route | refcat tests, F24 sweep |
| B2 | Party addresses, contacts (Mobile 1 to 4, email), identity checks, documents with download right | TestPartyContactsAddressesFiles, parties.test.tsx |
| B3 | Product base unit can be set once and not unset; sub-group picks its group | TestProductStockSettings, products.test.tsx |
| B4 | Negative stock, loose sale, manufacturer-required switches need a reason and are audited | TestProductStockSettings |
| B5 | Company and branch allow-negative-stock switches by an admin only | TestProductStockSettings |
| B6 | Godowns, bins and cost centres per company and branch | places_db_test.go, places.test.tsx |
| B7 | List rows 5 to 500, All, Custom; Date Reset returns to the default quarter | pager.test.tsx, pagesize test |
| B8 | Group ledgers common or optional, company scope with all or selected branches | group_ledgers_db_test.go, ledgers.test.tsx |
| B9 | Sample journey: purchase, sale, receipt, payment give stock 7, GP 150, receivable 50, payable 300, cash 700; a retried bill posts once; the second branch sees nothing | TestCommonSampleJourney |

## C. Fixed Pump (D3)

| # | Check | Proof |
|---|---|---|
| C1 | Tanks, nozzles, nozzle-to-tank history and rates by moment of effect | TestFixedPumpShift |
| C2 | Shift opening reading = last closed reading | TestFixedPumpShift |
| C3 | Sold = meter minus testing returned, HSD and MS over three tanks; billed litres are approved invoice lines, each counted once (a second shift is refused); the rest is a summary sale at the pump rate or a variance with reason | TestFixedPumpShift, reconcile_test.go |
| C4 | Close refused (409) and the screen lists why while litres, tank split, tenders, cash, a salesman or a pending dip is open | TestFixedPumpShift, pump.test.tsx |
| C4b | Cash in and out besides sales names its customer, employee or account; a salesman shortage posts to Salary advances and shows in Salesman shortages; a collection posts as a receipt; a transfer out moves cash to the bank | TestFixedPumpShift |
| C4c | A credit slip (slip no, customer, vehicle, litres) counts like a bill and becomes an approved invoice to that customer at close; a slip number used twice is refused | TestFixedPumpShift |
| C4d | A tanker receipt against an approved purchase bill line: 10 L short waits for a second person, holds the day close, posts a stock adjustment on approval; the next dip's book counts the litres the tank took; a bill line unloads once | TestFixedPumpShift |
| C4e | DSR per day and tank: opening dip, receipts, meter, testing, sales, book, closing dip, variation; book = opening + receipts − sales and variation = closing dip − book | TestFixedPumpShift |
| C4f | A rate change inside a shift asks each nozzle's reading at that moment, blocks the close until given; a slip must pick one of the shift's rates; Salesman Wise values litres after the change at the new rate; a backdated rate is refused | TestFixedPumpShift |
| C4g | Fuel On Call Delivery: a bowser at its own branch is filled by a stock transfer (only once the branch confirms receipt), a delivery needs the site, and closes as an approved invoice to the customer with vehicle and site; stock and the bowser's dip follow | TestFuelOnCallDelivery |
| C4h | Delivery charge billed as a service item line at the branch's rate a litre; delivery orders numbered per branch, cancelled with a reason, fulfilled by a delivery that names them and marked delivered when the trip closes | TestFuelOnCallDelivery |
| C4i | A billing hold (branch billing off) shows in the close check and refuses the close; the tank calibration chart converts a dip in mm, refuses one outside it; a meter change counts litres across both meters and the next shift opens on the new meter; the density register flags one off the last fill and takes one a tank a day; a trip needs its driver and km | TestFuelOnCallDelivery |
| C4j | A pinned delivery shows on the trip route; a failed 5-litre measure check holds a closing shift that sold through the nozzle until a check passes | TestFuelOnCallDelivery |
| C4k | The day refuses to close until each active tank's closing dip is taken; an allowed loss over 10% is refused and a loss beyond the allowed % shows Beyond in the DSR; a vehicle off the customer's list is refused on a slip and an order | TestFixedPumpShift, TestFuelOnCallDelivery |
| C4l | A fleet card tender is refused at close until a fleet clearing account is chosen, then posts as a card receipt there; a cash count whose notes don't add up to the counted cash is refused; the compliance register shows overdue, due and valid and renewing the overdue stamping makes it valid; the margin report shows diesel's cost from the purchase in the dates | TestFixedPumpShift |
| C4m | Fuel station module refuses to switch off with an open day (shows the count); off, its routes refuse; on again, its records (compliance register) are as before; each switch is audited | TestPumpModuleSwitch |
| C4n | Engine oil sold over the counter is billed at close with 18% GST and paid by the tenders; fuel is refused as a counter sale; a tender names its salesman (an unknown name is refused) and the settlement shows them; the float carries to the next shift | TestFixedPumpShift, pump.test.tsx |
| C4o | A fleet card settlement posts gross, net and fee (charges to a cash account refused); a short tanker is claimed at the bill rate, claimed once, recovered into cash, and cannot then be given up; water at the bottom shows in the dip list | TestFixedPumpShift |
| C4p | A customer's ₹1.50 discount bills its slip at ₹88.50 and survives a re-save; the credit statement lists the slip with invoice and total; DSR and margin download as CSV and the statement as Excel; an expired nozzle stamping holds the close until renewed | TestFixedPumpShift, TestFuelOnCallDelivery |
| C4q | A closed shift's slip bill and cash receipt, and a tanker receipt's stock adjustment, are refused when cancelled from Sales, Finance and Inventory; a variance, 6 L testing (limit 5), a meter change and an oil sale below its price wait for a second person, who approves them; the one who entered them cannot | TestFixedPumpShift, TestFuelOnCallDelivery, pump.test.tsx |
| C4r | A day under an expired PESO licence is refused until the licence is renewed; a day before the branch's latest is refused; a complaint is recorded and closed only with the action taken | TestPumpModuleSwitch |
| C4s | A dip above the tank's capacity is refused; a pump rate more than 10% off the rate in effect needs confirming | TestFixedPumpShift |
| C4t | "Credit" is not a tender (credit goes on a slip to a named customer); a settlement takes no more than the clearing account holds; a claim recovery is not above the amount claimed | TestFixedPumpShift, TestFuelOnCallDelivery |
| C4u | Cash over the expected amount goes to a named income account as cash over, never to the drawer's own cash account | TestFixedPumpShift |
| C4v | A day closes only with that day's density of every tank that sold and a passed 5-litre check of every nozzle that sold | TestFixedPumpShift |

### Petroleum demo and Module Administration acceptance (next-work prompt, 27 Dec)

Synthetic data, demo branch. Results are from the local runs on the final head; CI on that head is in the PR.

| ID | Check | Screen or route | Test evidence | Result |
|---|---|---|---|---|
| C5a | Settlement by mode clears the mode's own account; a retry with the same key returns the same settlement; the same number again is refused; two submits at once cannot both exceed the balance | Pump days > Settlements; POST /pump/settlements | TestFixedPumpShift | Pass |
| C5b | A wrong settlement is reversed by a linked journal; the row stays; the list shows tendered, settled and held per mode | POST /pump/settlements/{id}/reverse | TestFixedPumpShift | Pass |
| C5c | A drop takes no more than its order has left; a 300 L drop on a 500 L order leaves it part delivered with 200 L left | Delivery orders; PUT /pump/shifts/{id} | TestFuelOnCallDelivery | Pass |
| C5d | A failed drop bills nothing and the order stays open; an amendment never goes below what is delivered; the rest closes short with a reason | POST /pump/orders/{id}/attempts, /amend, /close-short | TestFuelOnCallDelivery | Pass |
| C5e | A salesman who takes a nozzle over at a reading gets the litres from there on | Shift > Meter readings | TestFixedPumpShift | Pass |
| C5f | The shift closes only when the salesmen's counted handovers make the drawer's counted cash; a count that differs needs a reason | Shift > Cash handover; POST /pump/shifts/{id}/cash-handovers | TestFixedPumpShift | Pass |
| C5g | A closed shift's cash is handed to a named day manager, accepted only by them with a count; the day closes once every shift's cash is accepted | POST /pump/shifts/{id}/cash-handovers/day, /pump/cash-handovers/{id}/accept | TestFixedPumpShift | Pass |
| C5h | The day summary shows each shift and the day's totals, with the handover differences | Pump days > Summary; GET /pump/days/{id}/summary | TestFixedPumpShift | Pass |
| C5i | A salesman's shortage waits for approval by someone other than who entered it | POST /pump/shifts/{id}/approve | TestFixedPumpShift | Pass |
| C5j | A dip is refused while a shift was running at its time; the next dip counts shifts by when they ran | Tank dips; POST /pump/dips | TestFixedPumpShift | Pass |
| C5k | An approved dip difference names a cause that fits its sign and posts one stock adjustment | POST /pump/dips/{id}/check | TestFixedPumpShift | Pass |
| C5l | The stock check sets each fuel's shared stock against its tanks' books | Tank dips > Stock against tanks; GET /pump/report/stock-check | TestFixedPumpShift | Pass |
| C5m | Common alone: no module table, route or row before install; install asked, applied by the release step | Administration > Business modules | TestBusinessModules | Pass |
| C5n | The company switch refuses a module not installed; a branch opens the module only once switched on and only if its business type serves it; a permitted and a denied branch | PUT /business-modules/{code}/branches/{id}; GET /pump/setup | TestBusinessModules, TestFuelOnCallDelivery | Pass |
| C5o | Sample yard runs beside the Fuel station in one deployment | POST /yard/notes | TestBusinessModules | Pass |
| C5p | Work in flight holds company off, branch off and remove; the blocker shows on the screen | Administration > Business modules | TestBusinessModules | Pass |
| C5q | Off and on keeps every record; remove needs a backup reference, keeps every table and row, and a compatible reinstall shows them again | POST /business-modules/{code}/remove, /install | TestBusinessModules | Pass |
| C5r | A Common-only build carries no module package, table, row, permission, menu, route or journal source | go test -tags commononly ./cmd/api -run TestCommonOnlyBuild | TestCommonOnlyBuild | Pass |

### Second review of PR #126 (28 Dec)

| ID | Check | Screen or route | Test evidence | Result |
|---|---|---|---|---|
| C6a | Clean install on latest Common: Common 103, 104 and registry 105, no module table | api -release | TestDuetCleanInstallThenModule | Pass |
| C6b | A module asked for is applied by the next release with no Common migration pending | Administration › Business modules › Install | TestDuetCleanInstallThenModule | Pass |
| C6c | Old demo database (e828fd6) upgrades: rows, vouchers, pump data and migration history kept; old 104 record archived with reason and audit; second release changes nothing | api -release | TestDuetDemoUpgrade | Pass |
| C6d | Registry tables present without an adopted record stop the release with the database's error | api -release | TestReadinessSchemaDriftIsNotMasked | Pass |
| C6e | Common-only frontend build has no pump or yard page, route, screen or menu entry | npm run build:common; npm run check:common-bundle | check-common-bundle.mjs, modules-build.test.ts | Pass |
| C6f | Remove refused without a backup, with a missing, unreadable, older than a day, or module-less backup; each check recorded | Business modules › Remove | TestBusinessModules | Pass |
| C6g | Remove with a fresh real backup records its passed check (SHA-256, module tables) | Business modules › Remove | TestBusinessModules | Pass |
| C6h | Running posting then switch-off: the switch-off waits, then refuses (open day) | PUT /admin/company/modules | TestBusinessModules | Pass |
| C6i | Switch-off in progress then new day: the day waits, then refuses, nothing saved | POST /pump/days | TestBusinessModules | Pass |
| C6j | Day book reads pump vouchers with the module off, removed and reinstalled | Finance › Day Book | TestFixedPumpShift | Pass |
| C6k | Settlement limit is the mode's unsettled tenders, not a shared bank balance holding ₹50,000 of other money | Fuel station › Days › Settlements | TestFixedPumpShift | Pass |
| C6l | Same request key with another amount, day, account or number is a conflict; exact retry returns the first | POST /pump/settlements | TestFixedPumpShift | Pass |
| C6m | Settlement list shows tendered, settled, outstanding, reversed and balance | Settlements | TestFixedPumpShift | Pass |
| C6n | Day manager's differing count needs a reason and who answers for it | Shift › Cash handover › Accept | TestFixedPumpShift | Pass |
| C6o | Unresolved difference blocks day close; another manager approves recovery, posting one journal; day closes | Cash handover › Resolve difference | TestFixedPumpShift | Pass |
| C6p | Testing fuel poured into another tank: DSR, tank book and stock check agree (T1 -5, T2 +5) | Reports › DSR; Tank dips | TestFixedPumpShift | Pass |
| C6q | First dips of a two-tank product wait; allocation proposed by one, approved by another; proposer cannot approve | Tank dips › Opening allocation | TestFixedPumpShift | Pass |
| C6r | Trip shows brought back 200 L, still on bowser 200 L, no invoice for failed or returned drops | Shift › Trip reconciliation | TestFuelOnCallDelivery | Pass |
| C6s | Returned fuel linked once to the pump tank receipt of the return transfer; bowser book and stock 1,350 L | Trip reconciliation | TestFuelOnCallDelivery | Pass |
| C6t | Closed shift taken back: receipt and invoice cancelled today, stock back, rows kept; earlier shift not past a later one | Shift › Take back | TestPumpShiftReversal | Pass |
| C6u | Correcting shift opens from the same readings and links back; tank book never counts the reversed shift | Shift | TestPumpShiftReversal | Pass |
| C6v | Party credit hold (synthetic, C-HOLD-1) refuses an order; payroll list shows ₹150 owed (C-PAY-1) | Delivery orders; Shortages | TestFuelOnCallDelivery, TestFixedPumpShift | Pass |
| C4a | Closing posts each summary sale as an approved sales invoice to the cash party (stock and journal) and each cash, UPI or card tender as an approved receipt into the chosen cash or bank account, settling those invoices; closing again makes no second voucher | TestFixedPumpShift |
| C5 | Day closes only after at least one shift and all shifts closed | TestFixedPumpShift |
| C6 | Dip difference stays pending until a different user checks it; approving posts one stock adjustment; the next dip carries on from the checked level | TestFixedPumpShift |
| C7 | Register by product, tank and tender, and Salesman Wise drill-down, for closed shifts in a date range | TestFixedPumpShift (register, salesmen) |
| C8 | (M) Shift Manager walks two shifts on one day with a rate change between them |  |

## C2. Advanced Reporting (D3)

| # | Check | Proof |
|---|---|---|
| R1 | MIS by month: sales 450 (600 less 150 credit note), purchase 1,000, spread -550 on the sample journey; top customer and item | TestCommonSampleJourney (MIS) |
| R2 | A side outside the user's report rights shows "Not in your rights", never a figure | mis.test.tsx |

## D. Not in this pack (named handoff to Cursor)

- Live GPS tracking of the bowser (needs a device on it): not built yet. The party credit-limit and 60-day block waits on Common.
- Transaction-time stock, numbering, tax and authorisation engines: Cursor (#119 and later).
- Outward picker, loose-pack opening, DC and GT documents: wait for Cursor's stock and numbering
  contract.
- F28 stays PENDING and F95 stays HOLD.

## E. Sign-off

| Role | Name | Date | Result |
|---|---|---|---|
| Cursor C3 cross-check | | | |
| Rajan (UAT acceptance) | | | |
