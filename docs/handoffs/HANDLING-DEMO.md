# Handling & Transporting (H&T): local demo handoff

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

Plug-in module `handling` (name "Handling & Transporting (H&T)"), schema `internal/handling/migrations/00001_handling.sql`, version 0.1.0. It installs, switches on per company and branch, and switches off like the Fuel station (no switch-off while a rake is open or closed and not billed).

| Part | Where |
| --- | --- |
| Masters | Rake points, warehouses, godowns (one list, by kind); gang group types; gangs, each with its party ledger (a Common supplier); Labour Charges (gang type × Direct/Indirect × rake point or all, a tonne or a bag, from a date); transporters (local, each with its party ledger); vehicles (own, a local transporter's, direct from an owner with the owner's party ledger, or the vendor's own); distances (rake point to a warehouse/godown or to a place, km); Truck Rate Master on each Distance route (a tonne, a bag or a trip, for one transporter or any hired truck, from a date); services (billed as Common service items, their SAC and GST); vendor contracts with a rate and a billing unit per service and the transport GST way (charged, or GTA under RCM); the expense bill settings (service items for gang wages, truck hire, demurrage and wharfage, and the railway's party ledger). Every master can be switched off and on. |
| Rakes | Open a rake (vendor contract, rake point, RR no, placed time, wagons with goods, RR MT and bags). Unload each wagon Direct or Indirect by a gang (MT and bags). Load trucks from the wagon or the platform, to a warehouse/godown or the party, with a vehicle and a Distance Master route. Release time, close, cancel. |
| Checks | One RR no once per branch. A truck takes no more than is waiting (Direct not yet on a truck, or on the platform) and no more than its capacity. The vendor's own truck cannot be billed as our transport. A hired truck needs a Truck Rate Master rate for its route. Close needs every wagon unloaded, every tonne on a truck, the release time and a rate for every service used. An unloading needs a Labour Charges rate for the gang type; bags are needed where the gang or the vendor is paid by the bag. Each truck gets a challan number (R<rake>/<n>) and a printable challan. |
| Billing | Billing a closed rake posts a GST sales invoice to the vendor through the shared sales, numbering and ledger engines (CGST+SGST or IGST by the vendor's state). Each service is counted the way the contract bills it: unloading a tonne or a bag; transport a tonne, a tonne-km, a bag or a trip. Where the contract's transport is GTA under RCM, transport goes on its own invoice with no tax and a reverse-charge note. |
| Custody | Platform balances by rake, and warehouse/godown custody by vendor and goods (in from trucks, out by deliveries). A delivery from custody never exceeds what is held for that vendor there. |
| Expense bills (no journals) | Closing a rake makes purchase bills itself, through the shared purchase numbering, stock and ledger engines: one to each gang at the Labour Charges rate in force on the work date (the rake point's own rate before the branch's), and one to each local transporter or direct truck owner at the Truck Rate Master rate. Each posts to that party's ledger (payables). Paying it in Finance > Payments settles the ledger. A railway charge (demurrage or wharfage: units × hours/days × the circular's rate, with circular and railway receipt no) makes a bill to the railway's ledger and is not billed to the vendor. A wrong gang or truck bill can be cancelled (reversed on the cancel date) and made again from the rake; a rate cannot start on or before billed work. Own trucks get no hire bill. |
| Reports | Rake register, Vendor billing (with transport bills), Gang report (earned, billed, not billed), Rake turnaround (hours against free hours), Vehicle trips (trips, MT, bags, MT-km), Railway charges (demurrage and wharfage by rake), H&T vouchers (invoices and expense bills). |
| Menus | Business operations: Rake Handling, Custody & Delivery, H&T Billing, Gang & Truck Bills, H&T reports. Setup: H&T masters (also on the Master Dashboard). A Common-only build carries none of it. |

## 3. Duet defaults (not Rajan's decisions; change on his word)

- Rates are before GST; the service items use SAC 996719 and GST 18% in the demo. The RCM transport bill carries the reverse-charge note in its notes (Common sales invoices have no reverse-charge flag yet).
- Free hours at the siding default to 9 (a contract can change it). Turnaround reports late hours; demurrage is what the railway charges, entered from its receipt.
- Gang and truck bills are made when the rake closes (one bill a gang and one a transporter or owner per rake). Expense items carry GST 0 in the demo; the gang sardar is a supplier in Common.
- A transporter's own truck rate comes before the general rate for the route.
- The Indirect labour rate covers dumping and reloading from the platform.
- Exempt goods (contract flags) get a tax invoice with GST 0 and an exemption note until Common has a bill of supply. A rake is billed at the rates it closed with.
- The fertiliser contract carries work order WO-SYN-FERT-01 (synthetic); it shows on Rake 1's and the storage bill's reference.
- Transport is billed per load; a trip is one truck load.
- The demo rates (₹120/MT Direct, ₹175/MT or ₹4.50/bag Indirect, ₹3.50/MT-km or ₹1,800/trip transport; gangs ₹40/MT Direct, ₹65/MT or ₹1.50/bag Indirect) are invented.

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
- Rake 2's three trucks to WH1 have no signed receipt: the custody screen shows their 89 MT under "In transit", not held, not deliverable and not in storage.
- Warehouse WH1 delivered 10 MT Urea (200 bags) for the fertiliser vendor; 5 MT Urea (100 bags) shifted to GD1 and received there with a signed receipt; 0.2 MT DAP (4 bags) found short at the GD1 check. Storage for today billed to it: 79.4 tonne-days at ₹2.50, invoice HTR1SI2627000002, ₹198.50 before GST.
- Rake points carry the railway's free time (9 hours at the goods shed, 7 at the private siding); the rake shows the hours past it.

Sign in as ht.supervisor@spj.local (Common demo password) to see only H&T work.

Screen checks for the sixth batch (all synthetic):

1. Rakes > rake 2: try "Deliver from custody" for Cement at WH1: refused, "still on its way there: record its signed receipt first".
2. On rake 2, enter a receipt without "Signed by" or without bags: refused; with both, the cement is held and can be delivered.
3. Deliver Urea from WH1 without bags: refused ("held by the bag"); with more bags than held: refused.
4. Add a truck with no goods value and no reason: refused; pick a reason from the e-way bill list instead, or give the value (above ₹50,000 the e-way bill number is needed); reuse an e-way bill number: refused.
6. Gang and truck bills: the local transporter LT1 is a GTA under reverse charge: its ₹6,000 hire bill carries ₹300 GST payable by us; the transporter is owed ₹6,000. Reports > TDS 194C guide shows each party's total and rate (LT1 nil: its 194C(6) declaration).
7. Rakes to bill: a closed rake shows "Bill by", 30 days from closing.
8. Custody: the WH1 delivery shows the retailer's signature (proof of delivery) and has no Cancel; "Storage not billed yet" is empty after today's storage bill. WH1 and GD1 have a 500 MT room each.
9. Cancel a delivery or remove a truck that has an e-way bill: the message reminds to cancel it on the portal within 24 hours.
10. H&T masters > contracts: a second contract for the same vendor and dates is refused; give the old one its last day first.
5. Purchase > bills: cancel a gang or truck bill made by H&T: refused with the H&T screen to use; cancel it in Gang and truck bills: the rake profit and the party's payable follow.

## 5. Proof

- `TestHandlingCustodyFlow` (cmd/api, sixth batch): trucks in transit not held, not billed for storage, not deliverable or shifted; signed receipt needs who signed and the bags; deliveries checked in MT and bags, a backdated delivery and two receipt corrections refused; blank goods value, missing e-way bill and "other" without a reason refused; one e-way bill on two dispatches saved at the same moment goes to one only; a storage bill and a delivery saved at the same moment agree with what is held; a delivery cancel after the storage bill refused; rake closed and billed; the gang bill cancelled from Purchase refused (H&T screen named, no stock message), then from H&T: purchase bill and source cancelled, payable back to 0, rake profit labour 0.

- `TestHandlingRake` (cmd/api): masters with party ledgers, transporters, truck rates and expense items; a two-wagon rake, Direct and Indirect; duplicate RR, wrong route, missing vehicle, over capacity, vendor's truck and duplicate vehicle refused; master switched off and on; truck challans R1/1 to R1/4; close checks; bill by MT, bag and MT-km (₹23,936 + GST = ₹28,244); closing made purchase bills G1 ₹2,400 (and ₹400 from the second rake), G2 ₹1,740, transporter ₹6,000, owner ₹1,450, five postings; a gang bill cancelled and made again; demurrage ₹1,050 as a bill to the railway; back-dated labour and truck rates refused; inter-state vendor billed IGST with transport on a separate RCM bill (₹800, no tax); custody and over-delivery refused; vehicle and railway reports; module off refused with an open rake, then off and on again.
- Frontend: menu test (lib/menu-handling.test.ts) and rake screen test (components/handling/handling.test.tsx).
- cmd/api suite (TestFoundationContract's login rate-limit step also fails on the Petroleum base 713471c here, so it is not H&T), release suite with the three binaries, archcheck, route inventory, petrodemo tests, typecheck, eslint, vitest, Common-only build and bundle check.

## 6. Open points for Rajan

1. Real rates and units per rake point, vendor, route and transporter, and the SAC/GST of the handling, transport and expense items.
2. Whether gangs are billed per rake (as built) or weekly, and any advance to a gang sardar.
3. Own trucks: diesel, driver and trip costs are not tracked yet (only trips, MT and MT-km).
4. Shortage between RR quantity and unloaded quantity is reported, not billed or claimed.

## 7. Common dependencies (Cursor's side; not built in H&T)

- C-EXP-1: purchase bill lines post to one Purchase expenses account; a separate expense ledger per item (labour, truck hire, demurrage, wharfage) needs Common.
- C-HOLD-2 (handoff in HANDLING-ANALYSIS.md section 7): the demo adds a purchase-bill cancel guard (modguard.PurchaseBill, called first in Purchase's cancel) so Common names the H&T screen; Cursor to take the hook into Common properly.
- C-TDS-1: Finance receipts have no TDS field for tax a vendor deducts from our bills.
- C-RCM-1: sales invoices have no reverse-charge flag; the RCM transport bill uses GST 0 and a note.
- Payments use Common Finance > Payments; no H&T payment screen.
