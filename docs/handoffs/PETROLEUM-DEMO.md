# Petroleum client walkthrough (Duet D3, demo branch, PR #126)

A short, repeatable demo of the Fuel station module on synthetic data, for Rajan to run on his own
PC as a separate demo instance. Nothing here touches the normal `spj_group_duet` database, live
data or production.

- **Pinned commit:** `ec6ddcac2374436cfe8bde4da4729c918fc40e6e` on `duet-d3` (draft PR #126).
  Since `b457b7b` it adds the Petroleum menus by kind of work, the Dispenser master (Fuel station
  1.2.0, module schema 3, a new module migration; Common's migrations are unchanged) and each
  day's source vouchers (report to shift to voucher).
- **This computer only:** its own database `spj_petro_demo` on the dev cluster from
  `scripts\dev-db.ps1` (localhost:5433), its own settings file `backend\.env.petrodemo`, the API on
  **127.0.0.1:8091** and the web on **127.0.0.1:3091**. Neither listens on any other address.
- **Checked before anything is written:** `reset`, `release`, `api` and `web` first run
  `petrodemo preflight` on the effective settings. It stops, writing nothing, if the database is
  not `spj_petro_demo` on localhost, if the API would listen beyond 127.0.0.1 or on 8080, if
  `APP_ENV` is not development, if a mail server is set, or if the window carries an environment
  variable that would override the file (the API reads the environment first) or a `PG*` variable
  that could send a connection elsewhere. It names every reason and shows no password.
- **Data:** the Common demo seed, plus one synthetic company *SPJ Fuels (demo)* (code SPJP) with
  two branches: **PMP1** Demo fixed pump and **FOC1** Demo fuel on call. All names, GSTIN and
  vehicle numbers are made up.

## 1. One-time setup

Use a separate folder at the pinned commit, so the demo never mixes with your daily work. No copy
of `backend\.env` is needed: `init` reads the dev cluster's own password file
(`D:\SPJ_GROUP_DUET\.dev\pg-password.txt`, found through git).

```powershell
cd D:\SPJ_GROUP_DUET
git fetch origin duet-d3
git worktree add D:\SPJ_PETRO_DEMO ec6ddcac2374436cfe8bde4da4729c918fc40e6e
.\scripts\dev-db.ps1 start
cd D:\SPJ_PETRO_DEMO
cd frontend; npm install; cd ..
.\scripts\petro-demo.ps1 init
.\scripts\petro-demo.ps1 reset
```

`reset` asks you to type RESET. If your PostgreSQL 17 folder is not `D:\PostgreSQL-17\pgsql\bin`,
add `-PgBin <folder>` to `init`, as with `dev-db.ps1`. If `petro-demo.ps1` reports an environment
variable, open a new PowerShell window without it (for example one set by another project) and run
the step again.

## 2. Start

Open two PowerShell windows in `D:\SPJ_PETRO_DEMO`:

```powershell
.\scripts\petro-demo.ps1 api    # window 1: API on http://127.0.0.1:8091
.\scripts\petro-demo.ps1 web    # window 2: web on http://127.0.0.1:3091
```

Open **http://127.0.0.1:3091** and choose the company **SPJ Fuels (demo)** after signing in.

## 3. Sign-in by role

Every demo user has the Common demo password (`DemoPassword` in
`backend/internal/seed/seed.go`, the same one as for `admin@spj.local`).

| User | Role in the demo | Does |
|---|---|---|
| admin@spj.local | Super admin (owner) | Installs, switches and removes the module; resolves the cash difference |
| fuel.shift@spj.local | Fuel shift manager (company SPJP) | Dips, invoices, shifts, cash from salesmen, transfers, delivery orders |
| fuel.day@spj.local | Fuel day manager (company SPJP) | Approves the variance, the shortage, the opening allocation and dips; accepts cash; closes days; settlements |
| fuel.accounts@spj.local | Accountant (company SPJP) | Reads the vouchers and ledgers |
| fuel.audit@spj.local | Auditor (company SPJP) | Reads everything, changes nothing |

The day manager approves what the shift manager entered: the module refuses an approval by the
person who made the entry.

## 4. Flow 1: Administration, Common-only, install, branch ON/OFF, history kept

| Step | Who and where | Do | Expected |
|---|---|---|---|
| 1 | admin, Administration > Business modules | Look at Fuel station | Status *Not installed*. No Fuel station menu entries anywhere. This is the Common-only state. |
| 2 | same | Press **Install** | *Install requested*. Then stop the API (Ctrl+C in window 1), run `.\scripts\petro-demo.ps1 release`, and start the API again. |
| 3 | same | Refresh | *Installed 1.2.0*, schema 3 of 3 applied. |
| 4 | admin, Administration > Type of Business | Edit *Fixed pump (demo)* and *Fuel on call (demo)*: add Fuel station to their modules | Both types now serve the module. |
| 5 | admin, Administration > Company settings | Switch Fuel station on for SPJ Fuels (demo) | The company has the module. |
| 6 | admin, Business modules | Switch it on at PMP1 and FOC1. Optionally switch FOC1 off and on again. | The Petroleum menus appear (section 4a). |
| 7 | PowerShell | `.\scripts\petro-demo.ps1 masters` | Products HSD and MS, delivery charge, opening stock, tanks, nozzles, dispensers, rates, parties and accounts are loaded (list below). Setup > Masters > Petroleum masters shows Tanks T1 to T3, Nozzles N1 to N3 (each with its dispenser), Dispensers D1 (2 nozzles) and D2 (1 nozzle), Rates HSD ₹90 and MS ₹100. |

**History proof, at the end of the demo, after flows 2 and 3:**

| Step | Do | Expected |
|---|---|---|
| a | While a pump day is still open, switch the branch off | Refused: "The Fuel station has 1 open day at this branch; finish them before switching it off here." |
| b | After both days are closed, switch PMP1 and FOC1 off, then the company | Done. The Business operations heading, Petroleum masters and the Master Dashboard's Petroleum card go away (section 4a, row e). |
| c | Administration > Database Backup: take a backup | A new backup file is listed. |
| d | Business modules > **Remove**, giving that backup file's name | *Removed*. The backup check is recorded first. Pump screens and API answer "This business module is not installed." |
| e | Finance > Day book for today | Still lists the Fuel station shift, the cash difference and the settlements. Nothing was deleted. |
| f | Install again, then switch on the company and both branches | *Installed* at once (compatible reinstall). The menus come back. Pump days and shifts shows today's closed days and shift 1 exactly as before; Petroleum masters shows D1 and D2; shift 1 still lists its source vouchers. |

## 4a. Where the Petroleum screens sit, and what the switch does

The same pages show in both menu styles (Business and Modules). Each page keeps its own right; the
menu only hides a page, and the API checks the module and the right on every call.

| Row | Where | Expected |
|---|---|---|
| a | Sidebar, heading **Business operations** | Groups by kind of work, vouchers and reports only: **Fixed Pump** > Pump days and shifts; **Shift Closing** > Shift and day closing; **Tank Dip** > Tank dips; **Fuel On Call** > Delivery orders; **Petroleum reports** > Daily Stock Register (DSR), Settlement, Stock reconciliation, Petroleum MIS. No master here. |
| b | Sidebar, heading **Setup** | Business style: Masters > Petroleum masters. Modules style: a group *Petroleum masters*. Petroleum appears in no Common group (Vouchers, Registers, Reports). |
| c | Masters > Master Dashboard (company chosen) | After the group masters, *Business module masters* > **Petroleum masters**: Tanks, Nozzles, Dispensers, Pump rates. Each link opens that part of the Petroleum masters page. |
| d | Petroleum masters | Tanks, Nozzles, Dispensers and Rates first; the branch settings (summary party, delivery charge, loss limits, vehicles, discounts, compliance) under them. A nozzle's dispenser is chosen in its row. |
| e | Company switched off (history step b), any user | Business operations, Petroleum masters and the Master Dashboard card are gone in both styles. Typing `http://127.0.0.1:3091/c/<company>/pump/days` (or any pump page) shows "No access: The fuel station module is off here, or you have no right to view it." Every pump API call answers 403. |
| f | Company on, one branch off (FOC1) | The menus stay (the company has the module). A pump screen with branch FOC1 answers "The Fuel station is not switched on at this branch." |
| g | Not installed (flow 1 step 1) | The Common-only state: no Business operations heading, no Petroleum card. |

Checked by tests rather than by hand: a Common-only frontend build carries no Petroleum route,
screen or menu text (`npm run build:common` then `npm run check:common-bundle`), and the Fuel station
runs beside a second module (the Sample yard, a test module with no screens): both on, the pump
switched off while the yard keeps working, the pump removed and reinstalled with its history and
its dispenser back (`TestBusinessModules`).

## 5. Flow 2: HSD and MS shift and day closing at PMP1

Choose branch PMP1 on each pump screen. Pump days run in real time: everything here is dated today.

| Step | Who and where | Do | Expected |
|---|---|---|---|
| 1 | shift, Tank Dip > Tank dips | Record dips: T1 11,000 L, T2 9,000 L, T3 10,000 L | HSD is in two tanks, so T1 and T2 wait for the opening allocation. T3 (MS, one tank) matches its book. |
| 2 | shift, then day, Tank dips > Opening allocation | Shift: **Propose from the first dips**. Day: **Approve** with a reason. | Tank books T1 11,000, T2 9,000 (20,000 L HSD, the opening stock), T3 10,000 L. |
| 3 | shift, Sales > Invoices | Credit invoice to *Synthetic transport company* at PMP1: HSD 500 L at ₹90, MS 48 L at ₹100; approve | Invoice PMP1SI…0001, ₹49,800.00, no tax line. |
| 4 | shift, Fixed Pump > Pump days and shifts | **Open today**, then **Open shift**: opening cash ₹1,000; meters N1 10,000, N2 20,000, N3 5,000 | Shift 1 open. |
| 5 | shift, shift screen (Shift 1 link) | Meter readings: N1 10,600 with 5 L testing (salesman A), N2 20,400 (salesman B), N3 5,300 with 2 L testing (salesman A). Litres already on bills: both lines of step 3's invoice. By tank: T1 595, T2 400, T3 298. Summary sales: HSD 490 L at ₹90 and MS 250 L at ₹100; variance HSD 5 L ("Meter drift, under review"). Tenders: cash ₹50,000, UPI ₹15,000, card ₹4,100. Cash lines: collection ₹500 from the transport company, ₹30,000 sent to the bank, ₹50 shortage of salesman A. Counted cash ₹21,450. Save. | HSD sold 995 L = billed 500 + summary 490 + variance 5. MS sold 298 L = billed 48 + summary 250. Cash ₹1,000 + 50,000 + 500 - 30,000 - 50 = ₹21,450. |
| 6 | shift, Cash handover | Take cash: salesman A gives ₹11,000, counted ₹10,950 (note "₹50 short"); salesman B ₹10,500 | Waiting for someone else: the 5 L variance and the ₹50 shortage. |
| 7 | day, shift screen | **Approve** | Nothing left to resolve. |
| 8 | shift, Shift Closing > Shift and day closing > **Close shift 1** link, then **Close shift** on the shift screen | Summary invoices to the walk-in party: ₹44,100 (HSD) and ₹25,000 (MS). Receipts: cash ₹50,000, UPI ₹15,000, card ₹4,100. Journals: collection, bank deposit, ₹50 to Salary advances (salesman A). |
| 9 | shift, Tank Dip > Tank dips | Closing dips T1 10,405, T2 8,600, T3 9,702. Density register for each tank. 5-litre measure check of N1 to N3 (5,005 ml each). | Each closing dip matches its book. |
| 10 | shift, shift screen | **Hand over** ₹21,450 to the day manager | The handover waits for the day manager. |
| 11 | day, shift screen | **Accept as day manager**: counted ₹21,400, note, responsible salesman B. Then Shift Closing > **Close day**. | Close refused: "The cash difference at handover of shift 1 (-50.00) is not resolved…" |
| 12 | admin, shift screen | **Resolve difference**: recover from the salesman | Journal: ₹50 from cash to Salary advances (salesman B). |
| 13 | day, Shift Closing > Shift and day closing | **Close day** | Day closed. |
| 14 | day, Petroleum reports > Settlement | UPI ₹15,000 from *UPI and card clearing (demo)* to the bank. Card ₹4,100 with ₹41 charges to *UPI and card charges (demo)*. Then try UPI ₹1 more. | Both settled. The extra rupee is refused: "Unsettled UPI tenders at this branch up to that day come to ₹0.00; a settlement takes no more than that, whatever else the account holds." |
| 15 | shift, then day, Tank Dip > Tank dips | Dip T1 at 10,393 L. Day: approve with cause *evaporation*. | Difference -12 L waits. On approval, stock adjustment PMP1SA…0002 (-12 L HSD) posts. On a real next day this is the morning's opening dip. In a same-day demo it is a check dip after the close; the check works the same way. |

Reports to show (Petroleum reports): DSR per tank (opening, sales, testing, closing, loss);
Settlement (the two settlements); Stock reconciliation (each tank's book against its last accepted
dip); Petroleum MIS (register, salesman wise, salesman shortages ₹50 each for A and B, margin). Stock at PMP1 after flow 2: HSD 18,998 L (20,000 - 990 billed - 12 evaporation), MS
9,702 L. The 5 L variance stays in the tank books and shows in the DSR.

## 6. Flow 3: Fuel On Call at FOC1

| Step | Who and where | Do | Expected |
|---|---|---|---|
| 1 | shift, Inventory > Stock transfers | PMP1 to FOC1: HSD 2,000 L at ₹85; approve; receive at FOC1 | Transfer PMP1ST…0001 received. |
| 2 | shift, Tank Dip > Tank dips (FOC1) > Tanker receipts | Record receipt for bowser B1 from that transfer: dips before 0 and after 2,000; densities 830 and 830.5 | Matched. The bowser holds 2,000 L. |
| 3 | shift, Fuel On Call > Delivery orders (FOC1) | Book order 1: *Synthetic brick kiln*, 600 L, DG set 1. Book order 2: *Synthetic transport company*, 200 L, Truck 7. | Two booked orders. |
| 4 | shift, Fixed Pump > Pump days and shifts (FOC1) | **Open today**, **Open shift** (trip 1): opening cash 0, meter BM1 0. Reading BM1 300 (Synthetic driver). Credit slip D-1 for order 1, 300 L. By tank: B1 300. Trip: driver, helper, km 12,000 to 12,046.5. Counted cash 0. **Close shift**. | Invoice FOC1SI…0001 to the brick kiln, ₹27,354 (300 L at ₹90 + delivery charge 300 × ₹1.18). Order 1 is part delivered. |
| 5 | shift, same | **Open shift** (trip 2). Credit slips: choose order 2, **Not delivered** > *returned*, 200 L, reason. Again **Not delivered** > *failed*, reason. Reading BM1 300. Trip km 12,046.5 to 12,080. **Close shift**. | No invoice. Trip reconciliation: 1 failed attempt, 200 L brought back and still on the bowser. |
| 6 | shift, Inventory > Stock transfers, then Tank Dip > Tank dips (PMP1) > Tanker receipts | FOC1 to PMP1: HSD 200 L; approve; receive at PMP1. Record receipt into T1 from that transfer: dip before = T1's book, after = book + 200. | Transfer FOC1ST…0001. T1 receipt matched. |
| 7 | shift, trip 2's screen > Trip reconciliation | Receipt for order 2: choose the T1 receipt | Linked once: 200 L returned, 0 still on the bowser. A second link is refused. |
| 8 | shift, Fuel On Call > Delivery orders | Order 1 **Close short** with a reason; order 2 **Cancel** with a reason | Order 1 short closed, order 2 cancelled. |
| 9 | shift, then day | Closing dip of B1 1,500 L, density, measure check of BM1; day: **Close day** | Fuel on call day closed. |

After flow 3: FOC1 HSD 1,500 L (2,000 - 300 delivered - 200 returned), PMP1 HSD 17,198 L, one
invoice at FOC1. Petroleum MIS shows both trips under Fuel On Call trips.

## 6a. Flow 4: from Fixed Pump entry to the source voucher (Rajan's PC)

The whole chain on the screens: entry (flow 2 steps 4 to 5), Shift and Day Closing (steps 8 to
13), then the report and its source vouchers. Run it after flow 2, or after `play`. Choose branch
PMP1, From and To today. Voucher numbers below are those of a fresh `reset` and `play`; a hand run
in another order numbers them in that order, with the same amounts.

| Step | Who and where | Do | Expected |
|---|---|---|---|
| 1 | day, Petroleum reports > Petroleum MIS | Look at the register | Two rows for today, shift **1**: High speed diesel sold 995, on bills 500, summary 490, variance 5, summary ₹44,100; Motor spirit sold 298, on bills 48, summary 250, ₹25,000. Closed by the shift manager. The shift number is a link. |
| 2 | same | Press **1** in the Shift column | The closed shift 1 opens. Its card **Source vouchers** lists 9: Sales invoice PMP1SI2627000001 ₹49,800 (Bill lines), PMP1SI2627000002 and PMP1SI2627000003, ₹44,100 and ₹25,000 (Summary sale); Receipts PMP1RC2627000001 to 0004, card ₹4,100, cash ₹50,000, UPI ₹15,000 (Tender) and ₹500 (Collection); Journals PMP1/PUMP/<date>/S1 ₹30,050 (Shift cash lines) and PMP1/PCD/<date>/S1 ₹50 (Cash difference). |
| 3 | same | Press the summary sale invoice of ₹44,100 | Sales > Invoices opens that voucher: walk-in party CASHP, HSD 490 L at ₹90, no tax line, posted. Back returns to the shift. |
| 4 | day, Petroleum reports > Daily Stock Register (DSR) | Press today's date in any row | Shift Closing opens at that day with its **Day summary** and **Vouchers this day posted**: the 9 above plus the two settlement journals PMP1/PSET/<date>/… (₹15,000 UPI and ₹4,100 card, Day) and stock adjustment PMP1SA2627000002 (Tank dip T1, Day). |
| 5 | auditor (fuel.audit) | Repeat steps 1 to 3 | The same rows and links; vouchers open read-only. A user without the view right on a voucher kind sees its number without a link. |

`play` checks this chain too (flow 2 step 12): the MIS row carries its shift and day, and the day
lists 3 invoices, 4 receipts, 4 journals and 1 stock adjustment, each numbered.

## 7. Repeat or prepare it in advance

- **Reset:** stop the API, run `.\scripts\petro-demo.ps1 reset`, start the API. You are back
  at the start of flow 1.
- **Prefilled:** after flow 1 and `masters`, `.\scripts\petro-demo.ps1 play` plays flows 2
  and 3 through the API as the demo users, checks every expected result above, and prints them.
  Use it to show finished screens, or to check an instance before the client arrives.
  `.\scripts\petro-demo.ps1 check` prints where the instance stands.

**What masters loads:** HSD (₹90) and MS (₹100), billed at the pump price with no tax line (the
oil company deposits VAT); delivery charge, a service item with 18% GST, ₹1.18 a litre tax included;
opening stock at PMP1 of 20,000 L HSD and 10,000 L MS; tanks T1 and T2 (HSD) and T3 (MS) of
15,000 L with nozzles N1 to N3 on dispensers D1 (N1 and N2) and D2 (N3); bowser B1 (4,000 L) with meter BM1 at FOC1; customers CASHP and
CASHF (walk-in), CUST1 and CUST2 (30 days' credit); supplier OMC1; accounts UPICARD (UPI and card
clearing) and MDRFEE (charges); salesmen FS01 and FS02 and driver FD01.

## 8. Demo values, not statutory limits

These are Duet's defaults or values chosen for the demo. They are not legal or oil company limits.
Set each branch's own values before real use.

- Testing a nozzle may return without approval: 5 L a shift (branch setting).
- Density difference before a tanker receipt waits for a check: 3 kg/m³.
- 5-litre measure check pass band: ±25 ml.
- Delivery charge ₹1.18 a litre, credit 30 days, rates ₹90 and ₹100, opening stock and every
  quantity and amount above.

## 9. Common dependencies (Cursor's contracts)

| Contract | What the demo shows | What waits on Common |
|---|---|---|
| C-REV-1 | A closed shift can be taken back as a whole (*Take back* on the shift screen; not in the flows above). It cancels the module's invoices and receipts through Duet's adapter, which repeats Common's own steps. | Common has no call to cancel a voucher a module made. Finance and Sales screens refuse module vouchers on purpose. |
| C-HOLD-1 | Nothing in the flows: no party is held. | Common has the item and branch billing hold only. It has no party credit hold (manual block, credit limit, overdue bills). In the demo, a customer over the limit is not stopped. |
| C-PAY-1 | Salesman shortages lists what each employee owes (₹50 each for A and B), posted to Salary advances. | Common payroll does not read Salary advances; the deduction is typed by hand. |
| C-POST-1 | The module's journals show in the Day book with their own labels. | The module adds its journal sources to Common's source check. A later Common migration that rewrites that check could drop them. Common needs a registered list of sources. |

## 10. Evidence and limits

- This batch, at the pinned commit: fresh `reset`, release, `stage`, install with release (Fuel
  station schema 3), flow 1 by the admin API calls, `masters`, `play` (every expected result
  matched, flow 2 step 12 listing the day's 12 numbered vouchers) and `check`. The web on
  127.0.0.1:3091 signed in and served every Petroleum page (Pump days and shifts, Shift and day
  closing, Tank dips, Delivery orders, DSR, Settlement, Stock reconciliation, Petroleum MIS,
  Petroleum masters) and the Master Dashboard with HTTP 200. Tests: `TestFixedPumpShift`
  (dispensers, a day's vouchers, MIS drill-down), `TestBusinessModules` (menus' module list,
  every pump route refused while off, dispenser back after reinstall, Sample yard beside it),
  release suite with the Duet demo upgrade, frontend menu tests and the Common-only bundle check.

- Fresh synthetic run at the pinned commit (Linux, PostgreSQL 16), with the same Go commands
  `petro-demo.ps1` runs: `preflight`, `reset`, `api -release`, `stage`, flow 1 through the admin
  API calls the screens use (install, release, types, company, both branches), `masters`, `play`
  (all 18 expected results matched) and `check`. The API answered on 127.0.0.1:8091 and refused the
  machine's other address; the web (`next dev -H 127.0.0.1 -p 3091`) answered on 127.0.0.1 only,
  passed sign-in through to the API and served the Pump days screen.
- Refusals checked on the real command: a `DATABASE_URL` or `PGHOST` in the window, a remote
  database host with the API on every interface, and the daily `spj_group_duet` database. Each
  stopped before writing. `TestPreflight` covers 15 refusals.
- Earlier on the same code: the history proof (off, backup, remove, day book, reinstall, history
  back) through the API.
- `petro-demo.ps1` itself was not run here (no PowerShell in this environment); the Go steps it
  calls were.
- **Browser walkthrough: pending.** The cloud browser here cannot open a local address. The screen
  steps above follow the screens' own labels, and the API steps behind them are the ones checked.
