# Handling & Transporting (H&T): local demo handoff

Status: **local only** (branch `duet-handling`, from `duet-d3` at 713471c). Rajan, 28 Dec 2026: "apne local pe ... git par kucch bhi push nhi krenge even draft me bhi". Nothing here is pushed, merged or deployed. Synthetic data only.

## 1. What the business does (Rajan's words, 28 Dec)

A service business. A vendor's material arrives by rake, different wagons carry different goods. Labour gangs unload at the rake point:

- **Direct**: unloaded from the wagon straight into trucks.
- **Indirect**: unloaded from the wagon, dumped on the railway platform, then loaded into trucks. Labour charges are higher.

Loaded trucks go to a local warehouse or godown, or straight to the vendor's party. "In this we do only service. Stock is for vendor, I am only custodian."

Masters Rajan named: Rake point, Warehouse, Godown, Labour Gang Group Type, Labour Gang, Labour Charges, Vehicle, Distance. "Jagah jagah rate calculation alag alag hota hai, bag ya MT ke hisab se."

## 2. What was built

Plug-in module `handling` (name "Handling & Transporting (H&T)"), schema `internal/handling/migrations/00001_handling.sql`, version 0.1.0. It installs, switches on per company and branch, and switches off like the Fuel station (no switch-off while a rake is open or closed and not billed).

| Part | Where |
| --- | --- |
| Masters | Rake points, warehouses, godowns (one list, by kind); gang group types; gangs; Labour Charges (gang type × Direct/Indirect × rake point or all, a tonne or a bag, from a date); vehicles (own, hired, vendor's); distances (rake point to a warehouse/godown or to a place, km); services (billed as Common service items, their SAC and GST); vendor contracts with a rate and a billing unit per service; the wage accounts. |
| Rakes | Open a rake (vendor contract, rake point, RR no, placed time, wagons with goods, RR MT and bags). Unload each wagon Direct or Indirect by a gang (MT and bags). Load trucks from the wagon or the platform, to a warehouse/godown or the party, with a vehicle and a Distance Master route. Release time, close, cancel. |
| Checks | A truck takes no more than is waiting (Direct not yet on a truck, or on the platform). Close needs every wagon unloaded, every tonne on a truck, the release time and a rate for every service used. An unloading needs a Labour Charges rate for the gang type; bags are needed where the gang or the vendor is paid by the bag. |
| Billing | Closing then billing posts one GST sales invoice to the vendor through the shared sales, numbering and ledger engines (CGST+SGST or IGST by the vendor's state). Each service is counted the way the contract bills it: unloading a tonne or a bag; transport a tonne, a tonne-km, a bag or a trip. |
| Custody | Platform balances by rake, and warehouse/godown custody by vendor and goods (in from trucks, out by deliveries). A delivery from custody never exceeds what is held for that vendor there. |
| Gang wages | Unpaid unloading at the Labour Charges rate in force on the work date (the rake point's own rate before the branch's). Posting books one journal a gang: Dr labour expense, Cr owed to the gang. A new rate cannot start on or before posted work. |
| Reports | Rake register, Vendor billing, Gang report, Rake turnaround (hours against free hours), Vehicle trips (trips, MT, bags, MT-km), H&T vouchers (invoices and wage journals). |
| Menus | Business operations: Rake Handling, Custody & Delivery, H&T Billing, Gang Wages, H&T reports. Setup: H&T masters (also on the Master Dashboard). A Common-only build carries none of it. |

## 3. Duet defaults (not Rajan's decisions; change on his word)

- Rates are before GST; the service items use SAC 996719 and GST 18% in the demo.
- Free hours at the siding default to 9 (a contract can change it). Turnaround only reports late hours; no demurrage is billed.
- The Indirect labour rate covers dumping and reloading from the platform.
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

Expected (checked on 28 Dec):

- Rake 1, RR-SYN-1001, fertiliser vendor at the goods shed: Urea 62 MT Direct, DAP 60 MT Indirect; four trucks (warehouse, godown, party 80 km away). Closed and billed: invoice HTR1SI2627000001, ₹30,050 + GST ₹5,409 = ₹35,459.
- Rake 2, RR-SYN-2001, cement vendor (Bihar, so its bill will carry IGST) at the private siding: bills by the bag and by the trip; left open with 39 MT on the platform and no release time, for the screen walkthrough. Bill so far ₹15,000.
- Unpaid wages: Gang 1 ₹5,040, Gang 2 ₹5,820 (Gang 2's cement work at the private siding is paid ₹1.50 a bag). Post them on Gang wages.
- Warehouse WH1 delivered 10 MT Urea for the fertiliser vendor.

Sign in as ht.supervisor@spj.local (Common demo password) to see only H&T work.

## 5. Proof

- `TestHandlingRake` (cmd/api): masters, a two-wagon rake, Direct and Indirect, wrong route and missing vehicle refused, over-loading refused, close checks, bill by MT, bag and MT-km (₹23,936 + GST = ₹28,244), wages ₹2,400 and ₹1,740 with the rake point's bag rate, back-dated rate refused, custody and over-delivery refused, vehicle report, module off refused with an open rake, then off and on again.
- Frontend: menu test (lib/menu-handling.test.ts) and rake screen test (components/handling/handling.test.tsx).
- Full cmd/api suite, archcheck, route inventory, typecheck, eslint, vitest, Common-only build and bundle check.

## 6. Open points for Rajan

1. Real rates and units per rake point and vendor, and the SAC/GST of the handling and transport services.
2. Whether demurrage or late-release charges are billed to the vendor or only reported.
3. Whether gangs are paid weekly or per rake, and any advance to a gang sardar.
4. Own trucks: diesel, driver and trip costs are not tracked yet (only trips, MT and MT-km).
5. Shortage between RR quantity and unloaded quantity is reported, not billed or claimed.
6. C-POST-1 (Common): the Fuel station's first migration rewrites the journal source check with a fixed list; H&T now reads both ways the check is written, but a Common way for modules to add journal sources is still pending.
