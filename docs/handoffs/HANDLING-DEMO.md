# Handling & Transporting (H&T): local demo handoff

> **Scope (Rajan, 29 Dec 2026):** H&T stops at the warehouse's signed receipt. Warehouse custody, storage, dispatch and warehouse billing are the separate Warehouse (CNF) module (branch `duet-cnf`, its own draft PR); nothing here bills or moves goods held in a godown.

Status: **local only**. Full business analysis and the second gap round: docs/handoffs/HANDLING-ANALYSIS.md. (branch `duet-handling`, from `duet-d3` at 713471c). Rajan, 28 Dec 2026: "apne local pe ... git par kucch bhi push nhi krenge even draft me bhi". Nothing here is pushed, merged or deployed. Synthetic data only.

## 1. What the business does (Rajan's words, 28 Dec)

A service business. A vendor's material arrives by rake, different wagons carry different goods. Labour gangs unload at the rake point:

- **Direct**: unloaded from the wagon straight into trucks.
- **Indirect**: unloaded from the wagon, dumped on the railway platform, then loaded into trucks. Labour charges are higher.

Loaded trucks go to a local warehouse or godown, or straight to the vendor's party. "In this we do only service. Stock is for vendor, I am only custodian."

Masters Rajan named: Rake point, Warehouse, Godown, Labour Gang Group Type, Labour Gang, Labour Charges, Vehicle, Distance. "Jagah jagah rate calculation alag alag hota hai, bag ya MT ke hisab se."

Later the same day (his words, summarised in English):

- GST is 18%; transport can instead be composite, GTA under reverse charge at 5%.
- Demurrage follows the railway's wagon rules and circular. No bill goes to the vendor for it, but demurrage and wharfage are both paid to the railway.
- Two kinds of transporter: our own (the business counts as a transporter) and local transporters who give trucks at the rake point. Trucks may also load direct, with no transporter. "Lekin ham as a transporter hi kam karte hai."
- "Sari posting journal ke through nhi hogi; jo voucher use hoga usi se auto expenses create hoga. Expenses ka bhi bill generate kiya jayega aur uska posting uske ledger me hoga."
- "Rate master banta hai labour ka bhi, trucks ka bhi Distance master se, aur uska expenses rate ke hisab se auto create ho jata hai aur ledger me post ho jata hai. Fir jab payment karte hai tab uska payment se ledger adjust hota hai."

## 2. What was built

Plug-in module `handling` (name "Handling & Transporting (H&T)"), schema `internal/handling/migrations/00001_handling.sql` to `00004_warehouse_out.sql`, version 0.4.0. It installs, switches on per company and branch, and switches off like the Fuel station (no switch-off while a rake is open or closed and not billed).

| Part | Where |
| --- | --- |
| Masters | Rake points, warehouses, godowns (one list, by kind); gang group types; gangs, each with its party ledger (a Common supplier); Labour Charges (gang type × Direct/Indirect × rake point or all, a tonne or a bag, from a date); transporters (local, each with its party ledger); vehicles (own, a local transporter's, direct from an owner with the owner's party ledger, or the vendor's own); distances (rake point to a warehouse/godown or to a place, km); Truck Rate Master on each Distance route (a tonne, a bag or a trip, for one transporter or any hired truck, from a date); services (billed as Common service items, their SAC and GST); vendor contracts with a rate and a billing unit per service and the transport GST way (charged, or GTA under RCM); the expense bill settings (service items for gang wages, truck hire, demurrage and wharfage, and the railway's party ledger). Every master can be switched off and on. |
| Rakes | Open a rake (vendor contract, rake point, RR no, placed time, wagons with goods, RR MT and bags). Unload each wagon Direct or Indirect by a gang (MT and bags). Load trucks from the wagon or the platform, to a warehouse/godown or the party, with a vehicle and a Distance Master route. Release time, close, cancel. |
| Checks | One RR no once per branch. A truck takes no more than is waiting (Direct not yet on a truck, or on the platform) and no more than its capacity. The vendor's own truck cannot be billed as our transport. A hired truck needs a Truck Rate Master rate for its route. Close needs every wagon unloaded, every tonne on a truck, the release time and a rate for every service used. An unloading needs a Labour Charges rate for the gang type; bags are needed where the gang or the vendor is paid by the bag. Each truck gets a challan number (R<rake>/<n>) and a printable challan. |
| Billing | Billing a closed rake posts a GST sales invoice to the vendor through the shared sales, numbering and ledger engines (CGST+SGST or IGST by the vendor's state). Each service is counted the way the contract bills it: unloading a tonne or a bag; transport a tonne, a tonne-km, a bag or a trip. Where the contract's transport is GTA under RCM, transport goes on its own invoice with no tax and a reverse-charge note. |
| Hand-over at the warehouse | A truck to the local warehouse or godown is on the way until the warehouse signs its receipt (who signed, MT and bags). With it, H&T's work on those goods ends: what the warehouse holds, stores, delivers and bills is the Warehouse (CNF) module, kept apart (29 Dec). |
| Expense bills (no journals) | Closing a rake makes purchase bills itself, through the shared purchase numbering, stock and ledger engines: one to each gang at the Labour Charges rate in force on the work date (the rake point's own rate before the branch's), and one to each local transporter or direct truck owner at the Truck Rate Master rate. Each posts to that party's ledger (payables). Paying it in Finance > Payments settles the ledger. A railway charge (demurrage or wharfage: units × hours/days × the circular's rate, with circular and railway receipt no) makes a bill to the railway's ledger and is not billed to the vendor. A wrong gang or truck bill can be cancelled (reversed on the cancel date) and made again from the rake; a rate cannot start on or before billed work. Own trucks get no hire bill. |
| Reports | Rake register, Vendor billing (with transport bills), Gang report (earned, billed, not billed), Rake turnaround (hours against free hours), Vehicle trips (trips, MT, bags, MT-km), Railway charges (demurrage and wharfage by rake), H&T vouchers (invoices and expense bills). |
| Remaining flows (29 Dec) | Own-truck trip costs (diesel, driver, toll, repair) on the rake's other costs, shown under Own trucks in Rake Profit; Transit shortage claims (evidence, approve, cancel, transporter recovery); Gang weekly settlement (a gang's rake bills in a week paid in one Finance payment). Rake Profit shows Own trucks, Railway with its demurrage, and Claims. |
| Menus | Business operations: Rake Handling (with Transit shortage claims), H&T Billing, Gang & Truck Bills (with Gang weekly settlement), H&T reports. Setup: H&T masters (also on the Master Dashboard). A Common-only build carries none of it. |

## 3. Duet defaults (not Rajan's decisions; change on his word)

- Rates are before GST; the service items use SAC 996719 and GST 18% in the demo. The RCM transport bill carries the reverse-charge note in its notes (Common sales invoices have no reverse-charge flag yet).
- Free hours at the siding default to 9 (a contract can change it). Turnaround reports late hours; demurrage is what the railway charges, entered from its receipt.
- Gang and truck bills are made when the rake closes (one bill a gang and one a transporter or owner per rake). Expense items carry GST 0 in the demo; the gang sardar is a supplier in Common.
- A transporter's own truck rate comes before the general rate for the route.
- The Indirect labour rate covers dumping and reloading from the platform.
- Exempt goods (contract flags) get a tax invoice with GST 0 and an exemption note until Common has a bill of supply. A rake is billed at the rates it closed with.
- The fertiliser contract carries work order WO-SYN-FERT-01 (synthetic); it shows on Rake 1's bill reference.
- Transport is billed per load; a trip is one truck load.
- The demo rates (₹120/MT Direct, ₹175/MT or ₹4.50/bag Indirect, ₹3.50/MT-km or ₹1,800/trip transport; gangs ₹40/MT Direct, ₹65/MT or ₹1.50/bag Indirect) are invented.

### 3a. Rack Receive voucher (Rajan's screens and brief, 29 Dec)

Menu: Business operations > **Rack Received** > Rack Record, Admin Charge, Wagon Entry, Distribution, Delivery Challan, Transit shortage claims. Rack Record opens the register; the other four open the register to choose a rack, then that rack with the entry open (`handling/rakes?popup=admin|wagon|distribution|challan`). Migrations 00005, 00006 and 00007 (local, unpushed).

- **Rack Record (register):** Receive New Rack, Export (CSV), Reset, page size, Search; columns View, Status, Receive Ref No, Rack Seq No, Rack Point, Company, C.R.R. No/Date, Product (or Multiple), Alternate Qty (MT), Rack Date, Arrival, Departure, No. of Wagon, Entered by/on, Modified by/on. View opens the rack in view mode: nothing changes until Close View Mode.
- **Receive New Rack (wide dialog):** Receive Ref No and Rack Sequence No read-only (made on Receive); rack point; Rack Date; D.A./R.R./C.R.R. no and date, with + adding another full set (up to 20; every set kept on edit; an R.R. may stand on one live rack only); arrival and departure date and time; Handling Hour (calculated); No. of Wagon; Rack Type; Demurrage Type; demurrage and wharfage hours and amounts; Company with its read-only address; CRR PDF (PDF only, 100 KB at most, checked on the server). Receive and Close; Close asks before throwing away typed work. One Idempotency-Key a draft: a double press saves one rack.
- **Rack Details (compact):** status, Close Rack (approver; changes the voucher's status; disabled with the reasons while the rack does not reconcile), View Mode / Close View Mode (entry mode only) and Back to Rack Records (navigation only), the four tiles, the context bar (Rack Point, Seq No, Date, Wagon Qty), and two accordion panels: **Rack Update** (the same fields, View Uploaded PDF, Update Rack) and **Rack Received Products** (product, batch date, Qty in its unit, Qty in MT, wagons; Clear, Add/Update; grand total with its unit, "Multiple units" where lines differ).
- **Admin Charge:** particular from the charge master (H&T setup: Admin charge particular), amount, remarks, Grand Total. Capture only: no ledger, no journal (no approved posting hook).
- **Wagon Entry:** as before (shortage, excess, total, Indirect, Direct, gang). Tiles show the original basis (received / handled / remaining) and a separate line for the net after shortage and excess. Refused: negative net, Indirect over total, more wagons than No. of Wagon, product not on the rack, a cut below what challans already match, deleting a matched wagon. Edits rebuild its unloading once (no double wages).
- **Distribution:** product label with rack quantity and wagons; **Transfer** opens a nested dialog headed by the warehouse and the line's net quantity: warehouse, dependent godown, qty, Add; rows with editable qty and Remove; Close returns to the draft. The split saves with Add/Update; the server refuses a split over the net, a godown twice, or a godown not under its warehouse. Footer on the original basis.
- **Delivery Challan:** Local Movement and Rack Movement tabs (no movement flip: a challan keeps its type and number; a wrong one is cancelled and entered again). Godown waits for transporter and warehouse. Rack Movement parties (warehousing party, consignee bill-to, consignor ship-to) come from the H&T setup **Parties** master by role, in searchable dialogs with Active/Closed/All, Reset and pages; a snapshot of the three parties is kept on the challan. **Match** opens a nested dialog headed by the challan quantity: each wagon of the product with its quantities, editable Load Qty and Remaining Qty; other active challans' matches reduce what is left, the challan's own earlier match is given back on edit; saved with the challan in one transaction. A challan matched short or over keeps the rack from closing. Register actions: Match, edit, Cancel (stays listed under its number, releases its trucks and matches, out of the active totals; a second press counts once), Activate (re-checks the wagons). An issued challan is never deleted: the screen offers no delete, the server refuses it (after checking the rake's branch, so another branch's challan number is never shown) and the application role has no DELETE on the table (H&T migration 00007, applied on upgrade too), so a number is never issued twice (the next one is always higher). Export Local + Rack downloads an Excel workbook (.xlsx) of both movements, cancelled ones marked; each popup's own Export stays CSV. Tiles: Net Qty Available for Movement (handled so far in Wagon Entry less shortage plus excess) / Moved Qty (Local + Rack) / Remaining to Move; each tab's subtotal is Local Movement Total or Rack Movement Total (active challans). Match header: Challan Qty / Matched Qty / Unmatched Qty; each wagon shows Load Qty and Remaining Wagon Qty.
- **Billing & Cost Details:** a folded section under the two panels holds Other Services, the vendor's bill, gang wages, railway charges, other costs and the margin, and the older detailed entries (wagons, gang unloading, trucks, receipts). Same data, rights and calculations as before.
- **Labels by basis:** Wagon Entry tiles Original Received Qty / Handled Qty (Original) / Remaining to Handle, with Net Handled Qty in the list; Distribution tiles Original Received Qty / Distributed Qty (Original) / Remaining to Distribute, with Net Qty after Shortage/Excess in the table; Transfer header Net Qty to Allocate / Allocated to Godowns / Remaining to Allocate. Units shown beside every quantity. Action columns stay at the right edge while a wide table scrolls; the register's View stays at the left.
- **Close Rack** also needs: wagons entered = No. of Wagon, handled = received, challans moved = net handled, every active challan matched exactly.
- Demo defaults pending Rajan's approval: reference `RR` + 8 digits; Admin Charge capture-only; demurrage/wharfage on Rack Details as the CRR's record.

## 4. Synthetic walkthrough

On the Petroleum demo database (`spj_petro_demo`, docs/handoffs/PETROLEUM-DEMO.md steps 1 to 4 first):

```
petrodemo -env .env.petrodemo htstage
```

Then as admin@spj.local: install H&T for SPJ H&T (demo), run `api -env .env.petrodemo -release`, switch H&T on for the type Rake handling (demo), the company and branch HTR1. Then:

```
petrodemo -env .env.petrodemo htplay
```

Expected (checked on 29 Dec, after the sixth batch; every truck carries goods value and its own e-way bill, every godown receipt is signed with MT and bags; both vendors carry GSTINs, the party truck and the warehouse delivery carry goods value and e-way bills):

- Rake 1, RR-SYN-1001, fertiliser vendor at the goods shed: Urea 62 MT Direct (4 bags damaged), DAP 60 MT Indirect; four trucks (own, weighed, with e-way bill, to the warehouse; own to the godown; the local transporter's to the party 80 km away; a direct owner's to the warehouse, received 0.4 MT short). 40 bags stitched as an extra service. Closed and billed: invoice HTR1SI2627000001, ₹35,553 with GST.
- Closing rake 1 made four purchase bills to party ledgers: Gang 1 ₹2,480, Gang 2 ₹3,900, the truck owner ₹1,480 (29.6 MT received × ₹50) and the local transporter ₹6,000 (one trip). Railway demurrage ₹300 and wharfage ₹900, and a JCB loader ₹4,400, are three more bills. All unpaid: pay them in Finance > Payments.
- Rake 2, RR-SYN-2001, cement vendor (Bihar, IGST; transport GTA under RCM on a separate bill) at the private siding: left open (39 MT on the platform, three truck receipts and the release time missing) for the screen walkthrough. Bill so far ₹15,000.
- Rake 2's three trucks to WH1 have no signed receipt yet: they are on the way; the warehouse takes them over on its receipt.
- Rack RR-SYN-4001/4002 (rake no 3, seq HTR1/3/26-27): the whole Rack Receive voucher. 1,000 bags in BCN-SYN-1 (500, 10 short, 192 Indirect) and BCN-SYN-2 (500, 2 excess): 992 net, 800 Direct, 192 Indirect. Admin charge ₹1,500. Distribution 1,000 (992 net) split Bazar Samiti 600 and RKPT Dispatch 392. Challans: LMV01 50 cancelled (listed, holds nothing); LMV02 600 matched BCN-SYN-1 490 + BCN-SYN-2 110; RMV01 300 (Rack Movement, parties from the master) matched BCN-SYN-2 300; LMV03 92 matched BCN-SYN-2 92, cancelled twice and activated again. Moved 992 = net 992; reconciled and open, Close Rack ready for the approver.
- Rake points carry the railway's free time (9 hours at the goods shed, 7 at the private siding); the rake shows the hours past it.

Added on 29 Dec (remaining flows):

- Rake 1's own trucks carry trip costs: JH02AB1001 diesel ₹1,656 and toll ₹120; JH02AB1002 diesel ₹920 and driver ₹400 (Own trucks ₹3,096).
- The local transporter's truck to the town arrived 0.1 MT (2 bags) short. Two transit claims are approved: HTR1/HCL/1, 0.4 MT DAP on the direct truck, ₹2,320 to the vendor; HTR1/HCL/2, 0.1 MT Urea, ₹580 to the vendor and ₹580 to recover from LT1.
- Rake 3, RR-SYN-1002, 20 MT Urea Direct by Gang 1 straight to the dealer: closed and billed. Gang 1's week (rake 1 ₹2,480 and rake 3 ₹800) is paid in one cash payment of ₹3,280.
- Rake Profit, rake 1: billed ₹30,130; gangs ₹6,380, truck hire ₹7,480, own trucks ₹3,096, railway ₹1,200 (demurrage ₹300), other ₹4,400, claims ₹2,320; margin ₹5,254.

Sign in as ht.supervisor@spj.local (Common demo password) to see only H&T work.

Screen checks for the sixth batch (all synthetic):

1. Rakes > rake 2: a truck to WH1 shows "on the way" until its receipt; a truck the warehouse signed for cannot be removed (correct its receipt instead).
2. On rake 2, enter a receipt without "Signed by" or without bags: refused; with both, the cement is held and can be delivered.
4. Add a truck with no goods value and no reason: refused; pick a reason from the e-way bill list instead, or give the value (above ₹50,000 the e-way bill number is needed); reuse an e-way bill number: refused.
6. Gang and truck bills: the local transporter LT1 is a GTA under reverse charge: its ₹6,000 hire bill carries ₹300 GST payable by us; the transporter is owed ₹6,000. Reports > TDS 194C guide shows each party's total and rate (LT1 nil: its 194C(6) declaration).
7. Rakes to bill: a closed rake shows "Bill by", 30 days from closing.
8. H&T has no custody, delivery or storage screen: those are in the Warehouse (CNF) module.
9. Cancel a delivery or remove a truck that has an e-way bill: the message reminds to cancel it on the portal within 24 hours.
10. H&T masters > contracts: a second contract for the same vendor and dates is refused; give the old one its last day first.
5. Purchase > bills: cancel a gang or truck bill made by H&T: refused with the H&T screen to use; cancel it in Gang and truck bills: the rake profit and the party's payable follow.

Screen checks for the remaining flows (29 Dec, synthetic):

11. Rakes > rake 1 > Other costs: the four trip costs show their truck and kind. Add one for the transporter's truck BR26GA7777: refused, "not one of our own trucks". Cancel the toll: Rake profit's Own trucks drops by ₹120.
12. Rake Handling > Transit shortage claims: cancel HTR1/HCL/2 with a reason: reversed on the cancel date; make it again and approve it; record its recovery from LT1, after which it cannot be cancelled. A second claim on the same truck is refused.
14. Gang & Truck Bills > Gang weekly settlement: Gang 1, this week: two rake bills, due ₹0, both naming the same payment. Gang 2: rake 1's ₹3,900 due; tick it, choose Cash in hand and pay: one payment, due ₹0.
15. H&T reports > Rake profit: the columns Own trucks, Railway, of it demurrage, and Claims.

### 3b. Field-by-field UI correction (Rajan's spec DUET-HT-Rack-Receive-UI-Correction.md, 29 Dec)

- **Dialogs:** context header with X, entry grid, actions, divider, filter toolbar (none on Admin Charge), table and totals, Close. Escape closes the top dialog only; focus goes back to the button that opened it. Clear empties the form only; Reset clears filters only. The row being edited is highlighted, Cancel Edit leaves it, a dirty form asks first. Number boxes start at 0, 0.000 or 0.00.
- **Rack Record:** Receive New Rack in the page header; Export, Reset, Show 10 (default)/25/50/100/All Records/Custom No. + Apply (1 to 500), Search; sortable headings; Sr. No.; arrival and departure date and time in their own columns; "Showing x to y of n"; Previous/Next.
- **Receive / Update:** placeholders; D.A./R.R./C.R.R. numbers take capitals, digits, / and - only; No. of Wagons whole, 0 by default; Handling Hours read-only; rack types 01-21 / 22-42 / 43-58 Wagon; demurrage types Normal DC / Round O Clock DC / Penal DC (stored as "Pennal DC", shown as Penal); button Rack Receive. Products: batch date prefilled with the rack date.
- **Distribution:** blank form waits (Add and Transfer off with the reason). A saved line's Edit locks product, wagons, qty, transporter and warehouse (the server refuses a change too: remove the line and enter it again); shortage, remarks and the godown split stay open; Excess only where it was saved. Row arrow opens **View Transfer** (read-only; the form is untouched); the form's Transfer opens **Edit Transfer** with the line's warehouse fixed, Net Qty to Allocate / Allocated / Remaining, Godown before Qty, a godown once only, Add off when nothing is left. The server refuses a godown of another warehouse, and a distribution change or delete that would leave active challans over their godown's split.
- **Delivery Challan:** transporter, warehouse and godown come only from this rack's Distribution (product > transporter > warehouse > godown of its Transfer split). Godown says "Select Transporter and Warehouse First", then lists godowns with room left ("left N"), or "No results found". Qty shows Max (product's net handled left and the godown's room). Changing product, transporter or warehouse clears what no longer fits. Editing a challan gives back its own share, so its earlier destination stays valid. Registered Vehicle Select/Yes/No, **Yes** on every new challan in both tabs (also after Clear, a tab change or a save): Yes gives the **Truck Master picker** (Enter or Select Truck: an exact number picks the truck; Select opens the rack branch's active trucks with kind, transporter/owner, capacity and paper dates, search, Show 5/10/25/50/All, Select at the right); No gives a typed Vehicle No / Truck Code. Editing a challan opens in the mode it was saved with (truck or typed number), and switching away and back restores the saved value; a truck the master has since closed stays on its own challan's edit (the server allows it only there) and is refused on a new challan. Button **Wagon Match** (off while blank); row arrow **View Wagon Match** (read-only, Total Load); **Edit Wagon Match** changes only Load Qty, with Remaining Wagon Qty. The server checks the same scope and room on save and on Activate (stale or forged values refused). Rack labour method is optional.
- **Party pickers (29 Dec, migration 00008, package 0.7.0):** an H&T party may point to one approved, active Party of the group's Party master (H&T masters > Parties, "Party master"; needs the Party master's view right; one H&T party per Party). The pickers read that Party as it stands: Party Code, PAN, main contact's Mobile and Email (PAN, mobile and email only for a user with the Party master's view right, otherwise "Hidden"), and its current address's State, District, Block and PIN from the geography catalogue. Nothing is copied; a challan keeps the name and address it saved. Each picker keeps its own role, its own name/address field and its own selection.
  - **Warehousing Party** (Warehouse Party): Active/Closed, Reset, FO Area (shown off: no source), State > District > Block, Search, Show 5/10/25/50/All; Party Code, Party Name, Address, Pan No, Mobile No, District, Block, Pin Code, Action.
  - **Consignee (Bill To)** (Registered Firm): Active/Closed, Reset, Search, Show; no place filter; Company Code, Company Name, Email, Mobile No, State, District, Status, Action.
  - **Consignor (Ship To)** (Distribution Party): Active/Closed, Reset, Registered Firm (shown off: no source), State > District > Block, Search; Party Code, Party Name, State, District, Address, Status, Action.
  - State > District > Block narrow each other from the parties' own places; a parent change clears a child that no longer fits. A party not linked to the Party master shows blanks and drops out of a place filter.
- **Missing mappings (no source in DUET's Party master or catalogues yet):** Warehousing: FO Area filter and "Under FO Area", Retailer Id, Wholesaler Id. Consignor: Registered Firm filter and "Registered In Firm" (a distribution party's parent firm), Agency Class, Agency Nature, Retail Licence No, Wholesale Licence No. Party type choices beyond the role (Petroleum Party, WMFMS Party, Registered Franchisee) have no party-type field. Each needs a field on the Party master (or an FO Area catalogue and a party-to-firm link) first. Destination type (Party or Rack Point) on Rack Movement and a product-to-party link are not built.

### 4a. Rack Receive walkthrough on the demo API (29 Dec, synthetic)

Rack RR-SYN-5001/5002 received fresh and played to close (the same calls the screens make): Register Status=Open lists only open racks; Receive with two DA/RR/CRR sets (double press saves once; duplicate R.R. refused); product 1,000 Bag = 50 MT; admin charge; wagons 1,000 original, 992 net, 800 Direct + 192 Indirect (third wagon refused); distribution split 600 + 392 read back; Close refused with its reasons while not reconciled; Local 600 (490 + 110 from two wagons), Rack 300, Local 92: moved 992, remaining 0; Rack 300 cancelled: moved 692, remaining 300, still listed; activated: moved 992, remaining 0; last challan cancelled, delete refused, the next challan LMV03 (LMV02 stays cancelled); Export Local + Rack is an .xlsx with both movements; Close Rack 200, register shows Closed. All PASS. A real browser walkthrough could not run in the build environment (no browser binary; the cloud browser does not open localhost).

### 4b. Allocation walkthrough on the demo API (29 Dec, synthetic)

Rack RR-SYN-6001 (seeded open): two products of two makers and packs (400 Bag of 50 kg, 200 Bag of 25 kg); allocations show two transporter/warehouse mappings with Bazar Samiti full; the unrelated carrier refused; the full godown refused ("At most 0.000"); a warehouse not paired with the transporter refused; editing LMV01 keeps its full godown; a registered-vehicle challan fills RKPT and the next one cannot over-allocate; a typed-vehicle Rack Movement and a Local challan bring moved to 600 = net; cancel RMV01 (moved 480) and activate (600); Close refused before release, then Rack Update with departure and Close Rack; Export Local + Rack is an .xlsx with both movements. 13 checks PASS, and the RR-SYN-5001 walkthrough (16 checks) still passes. Browser walkthrough: NOT RUN (no browser binary in the build environment; the cloud browser does not open localhost).

## 5. Proof

- `TestHandlingTransitFlow` (cmd/api): e-way bill rules (blank value, missing number, "other" without a reason refused; one e-way bill on two trucks saved at the same moment goes to one only); the warehouse's signed receipt needs who signed and the bags and no more than loaded; a received truck is not removed, one on the way is, with the e-way bill portal note; no custody, delivery or storage route in H&T; rake closed and billed; the gang bill cancelled from Purchase refused (H&T screen named), then from H&T: purchase bill and source cancelled, payable back to 0, rake profit labour 0. `TestHandlingContractRenewal`: one contract a vendor a day on create, last-day change and reactivation; storage no longer an H&T service.

- `TestHandlingFlows` (cmd/api, 29 Dec): own-truck trip costs (hired truck and unknown kind refused, load with a cost not deleted); transit claim (no evidence, over the shortage and a full truck refused; one live claim a truck; nothing posted in draft; approval posts ₹10,000 payable, ₹6,000 recoverable, ₹4,000 loss; receipt change and load removal refused; cancelled with one reversal entry and made again); recovery recorded once, then no cancel; Rake Profit billed ₹9,000 less gangs ₹2,400, hire ₹1,475, own trucks ₹3,900, railway ₹1,050 (demurrage), claims ₹4,000; toll cancelled and Own trucks follows; two rakes' gang bills (₹2,800) paid in one Common payment, then the paid bill cannot be cancelled.
- `TestHandlingRake` (cmd/api): masters with party ledgers, transporters, truck rates and expense items; a two-wagon rake, Direct and Indirect; duplicate RR, wrong route, missing vehicle, over capacity, vendor's truck and duplicate vehicle refused; master switched off and on; truck challans R1/1 to R1/4; close checks; bill by MT, bag and MT-km (₹23,936 + GST = ₹28,244); closing made purchase bills G1 ₹2,400 (and ₹400 from the second rake), G2 ₹1,740, transporter ₹6,000, owner ₹1,450, five postings; a gang bill cancelled and made again; demurrage ₹1,050 as a bill to the railway; back-dated labour and truck rates refused; inter-state vendor billed IGST with transport on a separate RCM bill (₹800, no tax); custody and over-delivery refused; vehicle and railway reports; module off refused with an open rake, then off and on again.
- Frontend: menu test (lib/menu-handling.test.ts) and rake screen test (components/handling/handling.test.tsx), including Rack Details and a product line.
- TestHandlingRackReceive: numbers, Rack Details, CRR copy rules, MT from the pack, wagon limit, edit, delete and a cancelled rake.
- TestHandlingRackPopups: admin charges, wagon entries with shortage, excess and Direct/Indirect, distribution limit and Transfer, Local and Rack Movement challans, the Direct-then-platform split, cancel, activate, move and delete.
- Demo rake 4 (RR-SYN-4001) is entered through the popups.
- cmd/api suite (TestFoundationContract's login rate-limit step also fails on the Petroleum base 713471c here, so it is not H&T), release suite with the three binaries, archcheck, route inventory, petrodemo tests, typecheck, eslint, vitest, Common-only build and bundle check.

## 6. Open points for Rajan

1. Real rates and units per rake point, vendor, route and transporter, and the SAC/GST of the handling, transport, warehouse and expense items.
2. Any advance to a gang sardar (gangs are billed per rake and settled weekly, Rajan's decision 29 Dec).
3. Shortage between RR quantity and unloaded quantity is reported, not claimed (H&T claims cover transit shortage; a shortage inside the warehouse is the Warehouse (CNF) module's).
4. Demurrage recovery from a vendor stays out of scope (Rajan, 29 Dec).

## 7. Common dependencies (Cursor's side; not built in H&T)

- C-EXP-1: purchase bill lines post to one Purchase expenses account; a separate expense ledger per item (labour, truck hire, demurrage, wharfage) needs Common.
- C-HOLD-2 (handoff in HANDLING-ANALYSIS.md section 7): the demo adds a purchase-bill cancel guard (modguard.PurchaseBill, called first in Purchase's cancel) so Common names the H&T screen; Cursor to take the hook into Common properly.
- C-TDS-1: Finance receipts have no TDS field for tax a vendor deducts from our bills.
- C-RCM-1: sales invoices have no reverse-charge flag; the RCM transport bill uses GST 0 and a note.
- Payments use Common Finance > Payments; the gang weekly settlement screen makes that Common payment with an allocation to each gang bill (C-PAY-2), no H&T copy.
- C-CLAIM-1, C-SRC-1, C-NOTE-1 (claims post without a party line; the plug-in widens the journal source list; recovery and set-off are Common notes): see HANDLING-ANALYSIS.md section 12.
- Warehouse work (custody, deliveries, storage, warehouse bills) left H&T on 29 Dec (migration 00004, which stops with a list if a database still holds such records); it is the separate Warehouse (CNF) module.

## 8. Run the demo in the browser (your PC, synthetic data)

Uses the same demo database and ports as the Petroleum demo (`spj_petro_demo`, API 127.0.0.1:8091, web 127.0.0.1:3091), never your work database. Take `duet-handling.bundle` from the task into a separate folder:

```powershell
git clone D:\Downloads\duet-handling.bundle D:\SPJ_HT_DEMO -b duet-handling
D:\SPJ_GROUP_DUET\scripts\dev-db.ps1 start
cd D:\SPJ_HT_DEMO
cd frontend; npm install; cd ..
.\scripts\petro-demo.ps1 init -DevDir D:\SPJ_GROUP_DUET\.dev
.\scripts\petro-demo.ps1 reset          # type RESET; wipes only spj_petro_demo
.\scripts\petro-demo.ps1 release
cd backend; go run ./cmd/petrodemo -env .env.petrodemo htstage; cd ..
```

Then:

1. Window 1: `.\scripts\petro-demo.ps1 api`. Window 2: `.\scripts\petro-demo.ps1 web`. Open http://127.0.0.1:3091 and sign in as admin@spj.local (Common demo password).
2. Company SPJ H&T (demo) > Administration > Business modules: install H&T. Stop window 1, run `.\scripts\petro-demo.ps1 release`, start window 1 again.
3. Switch H&T on for the type Rake handling (demo), for the company and for branch HTR1 (Administration > Business modules).
4. Play the synthetic data: `cd backend; go run ./cmd/petrodemo -env .env.petrodemo htplay; cd ..` (it prints the invoices, claims and the gang payment listed in section 4).
5. Rack Receive walk (sign in as ht.supervisor@spj.local, company SPJ H&T (demo), branch HTR1): Business operations > Rack Received > Rack Record. View RR-SYN-4001 (view mode), press Close View Mode, open each tile (Admin Charge, Wagon Entry, Distribution with View Transfer on a row and Edit Transfer from the form, Delivery Challan: both tabs, View Wagon Match on a row, Edit then Wagon Match, each party picker on Rack Movement), then press Close Rack: the rack closes reconciled. Open RR-SYN-6001 to see scoped challan choices: product 50 kg offers only Synthetic Chetna Enterprises and its warehouse, Bazar Samiti is full, RKPT Dispatch shows Max 150. To enter a rack from the start, press Receive New Rack, add a second DA/RR/CRR set with +, receive, and follow the same tiles; Close Rack stays off until the list under the header is empty.
6. Walk the rest: Rakes > rake 1 (Other costs show the trip costs) > Transit shortage claims > H&T Billing > Gang & Truck Bills > Gang weekly settlement > H&T reports > Rake profit. Section 4's screen checks 11, 12, 14 and 15 cover the new flows; sign in as ht.supervisor@spj.local to see H&T only.
