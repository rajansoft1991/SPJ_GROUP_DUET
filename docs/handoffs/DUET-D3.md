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

## Next-work prompt (Rajan, 27 Dec): Petroleum demo and Module Administration, same PR #126

Built on demo, synthetic data only. Acceptance rows C5a-C5r in docs/uat/DUET-UAT-PACK.md.

- Settlement: a settlement names its mode (UPI, card, fleet) and clears that mode's own account;
  UPI and card may each have a clearing account of their own (else the bank account). A request
  key gives a retried submit the same settlement; a bank or oil company number posts once a mode
  at a branch; an advisory lock keeps two submits from taking more than the account holds; a wrong
  settlement is reversed by a linked journal on the reversal day (the row and journal stay). The
  list shows each mode's tendered, settled and held amounts.
- Fuel On Call: an order is delivered over one or more drops and trips (part delivered until the
  litres booked are delivered); a drop takes no more than the order has left; the litres booked
  change only by an amendment with a reason, never below what is delivered; what is left can be
  closed short with a reason; a failed or returned drop is recorded on the trip and bills nothing;
  a drop records the machine filled and who signed for it. A slip number posts once a branch, so a
  retried save makes no second invoice.
- Shift and day close: a salesman who takes a nozzle over mid-shift is recorded at a meter
  reading, so each salesman's litres and value split there; each salesman's cash is taken and
  counted by the shift manager (the shift closes only when those counts make the drawer's counted
  cash); a closed shift's cash goes to a named day manager, who alone accepts it with a count and a
  reason for any difference, and the day closes only once every shift's cash is accepted; a day
  summary shows each shift and the totals; a salesman's shortage waits for approval by someone
  other than who entered it. MS and HSD already reconcile separately on one screen (meter, testing,
  bills, slips, summary sale, variance; the 1,000 - 5 - 700 = 295 L case is in TestFixedPumpShift).
- Tank stock: a tank's first dip, when it is its product's only tank, is checked against the
  shared stock at that moment; a dip is refused while a shift was running at its time, and shifts
  count by when they opened, so a shift closed late no longer falls in the wrong period; testing
  can go back into another tank of the same product and both books follow it; an approved dip
  difference names its cause (evaporation, temperature, shortage, excess, measuring error) and
  posts one linked stock adjustment; a stock check report sets each fuel's shared stock against
  its tanks' books.
- Module Administration (proposed adapter for Cursor, proven in demo):
  - internal/plugin: a registry of plug-in business modules (code, name, version, needs, own
    migrations, routes, company and branch guards). cmd/api/plugins.go compiles the Fuel station
    and Sample yard in; `go build -tags commononly` leaves every module out.
  - The Fuel station's schema moved out of Common: internal/pump/migrations, tracked in its own
    version table plugin_pump_db_version. Common migration 00104 now only adds the registry
    (plugin_installs, plugin_branches).
  - The Fuel station's journals moved out of the shared ledger into internal/pump/journal.go; the
    ledger gained a plug-in posting adapter (ledger.PostJournal, RegisterSource, SourceLabel), and
    the finance journal lists name plug-in sources through it.
  - Install: a super admin asks; the release step (release.Run calls plugin.ApplyRequested after
    Common's migrations) applies the module's schema with the owner's rights. A compatible
    reinstall (schema already there at the package's version) is installed at once.
  - Company on/off: the existing switch, now refusing a plug-in module that is not installed or not
    in the build. Branch on/off: PUT /c/{c}/business-modules/{code}/branches/{id}; on needs the
    company on and a branch business type that serves the module; off is refused with work in
    flight there. Inside the company, pump routes answer only at branches switched on (a list
    asked for another branch is refused; RLS scope is cut to the switched-on branches).
  - Remove: refused while any company has it on, while another installed module needs it, and
    without a backup reference; marked removed, routes answer "not installed", and nothing is
    deleted. TestBusinessModules runs Common alone, then the Fuel station, then Sample yard beside
    it, one off, remove and compatible reinstall with the old day still there.
  - TestCommonOnlyBuild (`go test -tags commononly ./cmd/api -run TestCommonOnlyBuild`) proves a
    clean Common-only database: no module package, table, row, permission, menu, route or journal
    source.
  - Admin screen: Administration > Business modules.
- Demo base against latest Common: demo is pinned at 4acfc14; main is now b1b4cd3 (15 commits on,
  including #125 manufacturer and pack stock, migration 00103, and #127 Common delivery). A trial
  merge of duet-d3 into main conflicts only in backend/internal/readiness/readiness_db_test.go and
  the generated docs/API_ROUTES.md. #125 adds nullable manufacturer_id and packing_size_id to
  stock_moves; fuel moves leave them empty and the pump's stock sums by item and branch still hold.
- For Cursor (Common contracts this needs, shown here as demo adapters):
  - The plug-in registry and its release hook (internal/plugin, plugin_installs, plugin_branches,
    release.Run -> plugin.ApplyRequested), and archcheck reading internal/<module>/migrations.
  - The ledger's plug-in posting adapter (ledger.PostJournal, RegisterSource), and a journal source
    registry table in place of the journal_entries source CHECK (the pump migration widens it).
  - The company module switch refusing modules not installed (internal/admin/company.go).
  - A CI job running `go test -tags commononly ./cmd/api -run TestCommonOnlyBuild`.
  - A linked reversal of a closed shift's documents (its invoices, receipts and journal) for a
    controlled correction: the cancel guard keeps them from being cancelled one by one, and the
    pump cannot cancel Sales or Finance documents itself. Not built.
  - Payroll recovery of an approved salesman shortage from Salary advances (payroll side).
  - The credit limit and 60-day hold on credit slips (Rajan's D4) through the party block contract,
    with an allow and a deny proof once it exists.
  - Frontend: one bundle still carries the pump screens; a Common-only frontend bundle is not built
    (menus and routes are hidden when the module is off or not installed).

## Second review of e828fd6 (Rajan, 28 Dec): same draft PR #126 on demo

Built on demo with synthetic data only. Acceptance rows C6a-C6v in docs/uat/DUET-UAT-PACK.md.

### Base and migrations

- duet-d3 now contains Common main `63d7e87` (#128: maker/pack stock 00103, supplier IRN and
  E-Way Bill 00104, challan-billed stock returned to the dispatch godown), merged in (no rewrite).
  The demo base `4acfc14` lacks those; #126 targets `demo`, so the PR diff against `demo` also
  shows #125, #127 and #128 until `demo` is moved to main. Nothing in the combined build was
  changed on the Common side for them; the full Common suite passes on the combined head.
- Common migration for the plug-in registry: `00105_plugin_registry.sql` (was 00104 in
  e828fd6, which Common has since used). Business module schemas stay outside Common's
  migrations: Fuel station schema 1 `internal/pump/migrations/00001_fixed_pump.sql` (unchanged)
  and schema 2 `00002_review_two.sql` (new), tracked in `plugin_pump_db_version`.
- Old demo database (made by e828fd6): the release step first adopts it (plugin.AdoptLegacyDemo):
  its version 104 records (goose and checksum, filename 00104_plugin_registry.sql) move to
  `migration_history_archive` with the reason, and one `module.legacy_adopted` audit row is
  written, in one transaction; the registry tables and every record stay. Common 00103 and 00104
  then apply, and 00105 takes over the registry tables because the archive says they were
  adopted; without that record it stops with the database's error (drift is never hidden). A
  database from before the registry (00104_fixed_pump.sql) is refused unchanged.
  Proof: TestDuetDemoUpgrade (real e828fd6 binary, demo seed, Fuel station schema 1 and pump rows,
  then this build: every table keeps its rows, vouchers and pump rows exactly, migration history
  kept, a second release changes nothing). TestDuetCleanInstallThenModule: clean install has no
  module table; a module asked for afterwards is applied by the next release.
- Fix found on the way: the release step applied a requested module install only when Common
  also had a migration pending. It now applies it on every release. Apply refuses a missing
  dependency or a database schema newer than the build, with a plain reason.

### Module Administration

- Frontend: pump pages are `page.mod-pump.tsx`; `next.config.ts` reads them as pages only when
  `SPJ_MODULES` carries `pump` (default `pump`, the demo). `npm run build:common` builds Common
  only; `npm run check:common-bundle` proves no pump or yard route, screen or menu entry is in it.
  Backend: `go build -tags commononly` (TestCommonOnlyBuild).
- Remove names a backup file in the deployment's backup folder. It must be from the last day,
  readable by pg_restore, and hold the data of every table of the module and its migration
  history. Every check, passed or failed, is a `plugin_backup_checks` row (size, SHA-256, tables
  found) with an audit row; the remove records its passed check.
- Safe order: module work holds a shared advisory lock for its transaction and checks installed,
  company and branch state again under it; company or branch switch-off and remove take the
  exclusive lock first. Proven both ways in TestBusinessModules (a running posting finishes and
  the switch-off then refuses; a switch-off in progress makes the new day wait, then refuse with
  module_state_changed, saving nothing).
- Ledger and history: the day book reads pump vouchers with the module off, removed and
  reinstalled; a build without the module labels them "Business module entry (source)".

### Settlement and cash

- A settlement takes no more than its mode's tenders of closed shifts up to its day, less its live
  settlements; a shared bank account's balance or another mode's money is no measure (₹50,000 of
  unrelated money in the same bank in TestFixedPumpShift). The list shows tendered, settled,
  outstanding, reversed and the account balance apart. The same request key with another day,
  destination, amount, number or charges account is a conflict; an exact retry returns the first.
- A day manager's count that differs names who answers for it (a name or an employee); another
  manager approves the resolution (recover from the employee under Salary advances, write off to
  an expense, or take cash over as income), which posts one `pump.cashdiff` journal. The day
  closes only once every difference is resolved.

### Tanks, trips and corrections

- One calculation (`tankFlow`) behind the dip book, the stock check and the DSR: receipts,
  closed-shift sales, testing fuel poured into another tank (out of one, into the other), and
  stock transfers out of a product's only tank at a branch. A waiting dip opens nothing.
- Opening of a product in several tanks: each tank's first dip waits until one person proposes
  the allocation (every tank, each with its first dip as evidence, the product's stock beside it)
  and another approves it.
- Bowser trip: start, filled, delivered, brought back, returned to a pump tank, still on the
  bowser and remaining; failed and returned drops bill nothing. Fuel actually returned is linked
  once to the pump tank receipt of the Common stock transfer that carried it back.
- A closed shift found wrong is taken back as a whole (the branch's latest shift, its day open):
  receipts and invoices cancelled on today's date (stock back, journals reversed), its cash and
  cash-difference journals reversed, rows kept and marked reversed, orders count only standing
  shifts. The next shift that day corrects it from the same readings and links back.

### Contracts for Cursor (exact adapters in demo, synthetic proof)

| Contract | What the module needs from Common | Adapter now | Proof |
|---|---|---|---|
| C-REG-1 | Common migration number for the plug-in registry, and the adoption rule for a demo database made before it was renumbered | 00108_plugin_registry.sql (next free number after Common #124's 00107); plugin.PlanLegacyDemo (read only, before the newer-database check) and AdoptLegacyDemo (after the safety backup, before db.Migrate) in release.Run, matching file name and checksum | TestDuetDemoUpgrade (from 00104 and 00105, registry ahead of Common, unknown checksum), TestReadinessSchemaDriftIsNotMasked |
| C-REV-1 | Cancel a posted receipt and a posted invoice that a module made, inside the module's transaction, on a given date (today Common refuses module vouchers from Finance and Sales, and exports no such call) | commonCancelReceipt, commonCancelInvoice in internal/pump/correction.go: Common's own steps and engines in Common's order (allocations and events, stock.SalesInvoice, ledger.ReverseOn, e-invoice/e-way bill, settled and notes guards) | TestPumpShiftReversal |
| C-HOLD-1 | Party credit hold (Rajan D4: manual block, credit limit, bill overdue more than 60 days, one-bill override) | pump.SetPartyHold: Common registers one function; the module asks before booking an order and billing a credit slip | Synthetic only: TestFuelOnCallDelivery registers a test hold. Real integration: none yet. Common has the item and branch billing hold (billing_hold), not a party credit hold, in demo or #124, and nothing calls SetPartyHold, so a demo order or slip is held by no real rule |
| C-PAY-1 | Payroll reads what each employee owes under Salary advances (shift shortages, handover shortages recovered) instead of a typed other deduction | the Shortages list carries both, per employee | Synthetic only: TestFixedPumpShift (E001 owes ₹150). Real integration: none yet. Common payroll (internal/hr/payroll.go) takes a typed other deduction and does not read Salary advances, in demo or #124 |
| C-POST-1 | A registered list of journal sources instead of the journal_entries source CHECK, so a Common migration that redefines the CHECK cannot drop a module's sources | Fuel station schema 2 adds its source to whatever the CHECK allows (never replacing Common's) | TestDuetDemoUpgrade, release suite |
| C-BAK-1 | Backup folder contents check for a module remove | backup.Store.Contents (pg_restore --list), passed to moduleadmin as an interface | TestBusinessModules |

### External dependencies, not tested here

- The GST portal (e-invoice, e-way bill) and bank or oil company settlement files: none called.
- Real devices and browsers for the screens: the cloud browser cannot open localhost; the screens
  are covered by component tests (pump.test.tsx) and the API by the tests above.

## Final compatibility checkpoint (Rajan, 28 Dec 11:28 IST): Common #124, same draft PR #126

- Common #124 (head 8b1282d, not merged) adds 00105_party_aliases, 00106_tax_reference_rules and
  00107_document_party_snapshots. The plug-in registry is now 00108_plugin_registry.sql, the next
  free number; no Common migration was edited or renumbered. If Common adds more before this
  merges, the registry moves again and the same adoption covers it.
- Earlier demo databases hold the registry at 00104 (e828fd6) or 00105 (275327a, 622c4d1). The
  release step reads the record first, changing nothing: it is adopted only when its file name and
  checksum are one a Duet build wrote (knownRegistry in internal/plugin) or this build's own file,
  and it is the newest migration applied. After the safety backup and before the migrations, its
  goose and checksum records move to migration_history_archive in one transaction, with an audit
  row; registry tables, module schema, vouchers and every record stay. A second release finds
  nothing to adopt and adds no archive or audit row.
- An unknown checksum, two registry records, or a registry record with a newer migration after it
  stop the release before the safety backup, with nothing changed.
- A database migrated by this build while Common's next migrations were not yet in demo (registry
  00108 applied, 00105 to 00107 not) is adopted the same way, so Common's apply in order and the
  registry re-applies over its kept tables.
- 00108 takes over existing registry tables only when the archive holds an adopted registry record;
  otherwise it stops as drift.

| Check | duet-d3 (demo) | Local checkout: duet-d3 with #124 merged in (not pushed) |
|---|---|---|
| Clean install, then module install (TestDuetCleanInstallThenModule) | pass | pass |
| Upgrade from e828fd6 (registry 00104), made by that build's binary with its demo seed | pass | pass |
| Upgrade from 622c4d1 (registry 00105), made by that build's binary with its demo seed | pass | pass |
| The same two upgrades from those builds' files (as CI runs them) | pass | pass |
| Registry ahead of Common migrations below it | pass (no gap: nothing archived) | pass (3 Common migrations below: archived and applied in order) |
| Unknown registry checksum changes nothing, no safety backup written | pass | pass |
| Release suite, readiness | pass | pass |
| Fuel station and module tests (TestBusinessModules, TestFixedPumpShift, TestFuelOnCallDelivery, TestPumpModuleSwitch, TestPumpShiftReversal) | pass (full cmd/api) | pass |

Merging #124 into duet-d3 conflicts only in generated or listing files: docs/API_ROUTES.md and
docs/MODULES.md (regenerate), internal/archcheck/ownership.json (keep both sides), and
newestTables in internal/readiness/readiness_db_test.go (Common's 105 to 107, then 108 for the
registry).

## Petroleum menus, Dispenser master, report to source voucher (Rajan, 28 Dec 19:37 IST): same draft PR #126

- **Menus.** Petroleum masters (tanks, nozzles, dispensers, pump rates, then branch settings) sit
  with the Masters and on the Master Dashboard (*Business module masters*, company view only).
  A new sidebar heading *Business operations* holds only vouchers and reports, by kind of work:
  Fixed Pump, Shift Closing, Tank Dip, Fuel On Call, and *Petroleum reports* (DSR, Settlement,
  Stock reconciliation, Petroleum MIS). Same in both menu styles. Old routes kept; new routes
  `pump/closing`, `pump/dsr`, `pump/settlements`, `pump/stock-check`. The heading is empty, and so
  not shown, in a Common-only build or with no business module on.
- **Dispenser master.** Fuel station 1.2.0, module schema 3 (`internal/pump/migrations/00003_dispensers.sql`,
  a new module migration; Common's migrations untouched). A nozzle may sit on one dispenser of its
  own branch; readings, stock and sales still go by nozzle and tank.
- **Report to source voucher.** `GET /pump/days/{id}/vouchers` lists every voucher a pump day posted
  through the shared engines (invoices, receipts, journals, stock adjustments) with the shift and
  the pump record behind it. The MIS row opens its shift, the shift lists its source vouchers, and
  a DSR day opens Shift Closing with the day's vouchers. A voucher links only for a user who may view
  that kind.
- **Module switch.** Off for the company: the permissions' module list drops `pump`, so every
  Petroleum master, voucher and report leaves both menus and the Master Dashboard; every pump route
  answers 403 (tested route by route, writes too); reinstall brings the data back, dispensers
  included. Tested beside the Sample yard.
- **Demo.** `petrodemo masters` adds D1 (N1, N2) and D2 (N3); `play` flow 2 step 12 walks MIS row to
  shift to 12 numbered vouchers; the seed's auditor gets view of the Petroleum screens in the demo
  group only. PETROLEUM-DEMO.md section 4a (menus and switch) and Flow 4 (Rajan's PC steps).
- **Still pending on Common (unchanged):** C-REV-1, C-HOLD-1 (party credit hold), C-PAY-1 (payroll
  recovery of salesman shortages), C-POST-1. Cursor's #130, `main`, production and live data are
  outside this work. No merge, no deploy, no new PR.
