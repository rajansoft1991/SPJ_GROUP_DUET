# H&T (Handling & Transporting): business analysis and demo gap review

Local only (branch `duet-handling`). Written 28 Dec 2026 on Rajan's ask: "pahle is business ka pura analysis krein uske bad apne bnaye gye project ka deep analysis kijiye aur bache huye gaps fir se gap fix kijiye". What Rajan said is marked as his; everything else is Duet's reading of how a rake handling and transport business runs in India, to be confirmed by him.

> **Scope today (Rajan, 29 Dec 2026; checked 30 Dec):** H&T ends when the local warehouse or godown signs its receipt for a truck. Custody, storage, godown deliveries and dispatch, custody moves (shifts, shortages, excesses), custody shortage claims, the custody statement, storage bills and warehouse loading or warehouse-to-party transport bills belong to the separate **Warehouse (CNF)** module, not H&T. Sections 1 to 12 below are the history of the review as it was written before that split; where they describe those warehouse steps, read them as moved (section 13 lists each one). H&T keeps the rake, unloading, gangs, trucks, transport to the party or to the warehouse, the signed warehouse receipt, transit shortage claims, railway costs (demurrage, wharfage), vendor, gang and truck bills, weekly gang settlement, own-truck trip costs and Rake Profit.

## 1. The business, step by step

| # | Step | What happens | Records and money |
| --- | --- | --- | --- |
| 1 | Rake advice | The vendor (fertiliser, cement, food grain company) tells us a rake is coming: RR number, rake point, wagons, goods, quantity. | Vendor's DO/advice; contract rates for that vendor and place. |
| 2 | Placement | The railway places the rake at the rake point (goods shed or siding). The free time for unloading starts. | Placement time; wagon list; RR copy. |
| 3 | Wagon check | Seals, wagon condition, wet, torn or burst bags are noted before unloading. | Damage remarks per wagon, signed by the vendor's representative. |
| 4 | Unloading | Gangs unload each wagon Direct (wagon to truck) or Indirect (dump on the platform, then load). Indirect pays more (Rajan). Rates differ by place, by bag or by MT (Rajan). | Gang work by date, MT and bags; damaged bags. |
| 5 | Release | Rake released to the railway. Hours over the free time are demurrage per wagon per hour; goods left on the platform over its free time are wharfage per tonne per day, both at the railway's circular rates (Rajan). | Release time; railway's money receipt. |
| 6 | Truck loading | Trucks are our own, a local transporter's, or hired direct from an owner; we work as the transporter (Rajan). Vendor's own trucks also load. Each truck is weighed (gross, tare, net), gets a challan / consignment note (LR), and an e-way bill where the vendor's goods need one. | Vehicle, driver, weights, LR, e-way bill no, route. |
| 7 | Transit and receipt | The truck reaches our warehouse/godown (custody) or the vendor's party. The receiver signs the challan (POD) with the quantity received; a shortage in transit is noted. | Received date, MT and bags, shortage. |
| 8 | Truck hire | A hired truck is paid at the truck rate for the route (Distance Master; MT, bag or trip) (Rajan). Advances (diesel, cash) to the driver are paid before and adjusted in the hire bill; transit shortage is deducted. | Hire bill to the transporter/owner ledger; advances on account; TDS 194C at payment. |
| 9 | Gang wages | Gangs are paid at the Labour Charges rates (Rajan). Sardars often take advances. | Wage bill to the gang's ledger; advances on account. |
| 10 | Other rake costs | Loader/JCB hire, tarpaulins, sweeping, watch and ward, stitching thread. | Bills to those parties. |
| 11 | Railway charges | Demurrage and wharfage paid to the railway; no bill to the vendor (Rajan). | Bill to the railway ledger with circular and receipt no. |
| 12 | Custody (now Warehouse CNF, see section 13) | Goods in our warehouse/godown are the vendor's; we only hold them (Rajan). Deliveries go out only on the vendor's DO. Stock statements go to the vendor; damage or loss in our custody is our liability. | Stock by vendor, goods, godown; DO-wise deliveries; storage days. |
| 13 | Vendor billing | Handling (Direct/Indirect), transport and extra services (bag stitching, re-bagging, tarpaulin, sweeping, weighment) at contract rates; storage for goods held in custody. GST 18% on handling; transport either GST charged or GTA under RCM at 5% (Rajan). The vendor deducts TDS 194C when paying us. | Sales invoices; receipts with TDS in Finance. |
| 14 | Payments | Every bill posts to the party's ledger; paying it settles the ledger (Rajan: "jab payment krte hai tab uska payment se ledger adjust hota hai"). | Finance > Payments (Common), TDS 194C there. |
| 15 | MIS (custody statement now Warehouse CNF) | Rake profit (billed less gang, truck, railway and other costs), vendor-wise and place-wise; gang output; truck trips; custody statement; turnaround. | Reports. |

## 2. The demo against the business (after commit 338a24b)

| Step | Built | Gap |
| --- | --- | --- |
| 1-2 Rake, placement | Rake with RR (one per branch), contract, rake point, wagons, placed time. | None for the demo. |
| 3 Wagon check | No. | G1: damaged or torn bags per unloading, shown on the rake and register. |
| 4 Unloading | Direct/Indirect by gang; Labour Charges by gang type, place, MT or bag, dated. | None. |
| 5 Release, railway | Release time, turnaround, railway charges as bills to the railway. | None. |
| 6 Truck loading | Own / transporter / direct / vendor trucks, capacity, route, challan no, printable challan. | G2: weighbridge gross and tare, driver, e-way bill no on the truck and the challan. G3: vehicle documents (insurance, fitness, permit, PUC) and their expiry. |
| 7 Transit and receipt | No. Custody counts what was loaded. | G4: receipt at the destination (date, MT, bags), transit shortage, custody on the received quantity, a transit shortage report. |
| 8 Truck hire | Truck Rate Master, hire bill at close. Advances: Finance payment on account to the party, adjusted by Common (no H&T screen needed). TDS 194C: Common payments. | G5: hire on the received quantity where the truck is paid a tonne or a bag (shortage not paid). |
| 9 Gang wages | Wage bill per gang per rake at close; advances by Finance payment on account. | None. |
| 10 Other rake costs | No. | G6: other rake expenses (loader, tarpaulin, sweeping and the like) as bills to any party. |
| 11 Railway | Built. | None. |
| 12 Custody (now Warehouse CNF) | Platform and godown balances, deliveries on the vendor's DO, over-delivery refused. | G7: storage charges for goods held (a tonne a day or a month, per contract), billed to the vendor for a period. |
| 13 Vendor billing | Handling and transport by contract basis, IGST/CGST+SGST, RCM transport bill. | G8: extra services (kind "other") entered on the rake and billed. |
| Mistakes | Rake can be cancelled only while empty. | G9: reopen a closed rake not yet billed: its unpaid gang, truck and other bills are reversed and remade at the next close. |
| 15 MIS | Register, vendor billing, gangs, turnaround, vehicles, railway, vouchers. | G10: rake profit report. G11: custody statement for a vendor (opening, in, out, closing by goods and godown). |

Common covers (not H&T work): payments and advances on account, TDS 194C on payments and receipts, credit notes on a vendor invoice, debit notes on a party bill.

## 3. What was fixed (same day, local)

All eleven gaps G1 to G11 are built, tested in `TestHandlingRake` and played in `petrodemo htplay`:

- G1 damaged bags on each unloading; totals on the rake and in the register.
- G2 weighbridge gross and tare (gross less tare must equal the quantity), driver and 12-digit e-way bill no on the truck and its challan.
- G3 vehicle papers (insurance, fitness, permit, PUC) with renewal; a truck whose paper ran out before the load date is not loaded.
- G4 receipt of each truck at its destination (date, MT, bags, note) from the signed challan; custody, storage and the custody statement count what was received; a rake cannot close until every truck into custody and every hired truck has its receipt; shortage in transit on the rake and register.
- G5 a hired truck paid a tonne or a bag is paid on what arrived (the bill line notes the shortage).
- G6 other costs of a rake (loader, tarpaulin and the like) as purchase bills to any party; railway charges and other costs can be cancelled (reversed on the cancel date).
- G7 (moved to Warehouse CNF) storage bills: tonne-days held in the branch's warehouses and godowns for a period at the contract's storage rate (a tonne a day, or a tonne a month of 30 days), a GST sales invoice; one vendor's periods never overlap; Common cannot cancel that invoice.
- G8 other services (kind "other", billed a unit, tonne, bag or trip) entered on the rake and billed with it.
- G9 reopen a closed, unbilled rake: its gang and truck bills are reversed and made again at the next close; a paid bill stops it.
- G10 Rake profit report (billed before GST less gangs, truck hire, railway, other costs).
- G11 (moved to Warehouse CNF) Custody statement (opening, received, delivered, closing by vendor, godown and goods).

Duet defaults here (change on Rajan's word): a storage month is 30 days; storage has no free days; transit shortage is not billed or claimed; vendor transport is billed on the loaded quantity.

## 4. Third review (same day): gaps found and fixed

Rajan asked once more ("check again for any missing gap ... review handling and transporting business very deeply"). The second review looked at what happens after goods are in custody and at what a mistake does to the numbers:

| # | Gap | Fix |
| --- | --- | --- |
| R1 | A wrong delivery out of a godown could not be corrected. | Cancel a delivery with a reason (approve right); the goods count as held again. |
| R2 | A delivery was checked against the godown's total, not by date: goods could go out on a day before they arrived. | Every outflow is checked day by day: no day's balance may go below nothing, then or later. |
| R3 | A storage bill could be made wrong afterwards by a backdated receipt, delivery, truck or correction. | Once storage is billed up to a day, custody on or before that day cannot change (receipts, deliveries, cancels, trucks into custody, shifts, checks). |
| R4 | No way to record goods found short or in excess at a physical check. | Shortage and excess entries with a reason; a shortage in our custody is our liability to the vendor. |
| R5 | No shifting of a vendor's goods between our own warehouses and godowns. | Shift entries (from, to, truck, reason). |
| R6 | Custody counted only MT; vendors count bags too. | Bags held shown in custody and the custody statement. |
| R7 | No printed challan for a delivery out of custody. | Printable delivery challan with the vendor's order/DO. |
| R8 | The same challan number could be typed twice on a rake. | Refused. |
| R9 | Demurrage had no starting point on the rake. | Railway free time per rake point; the rake shows the hours past it and the wagons, for the demurrage entry. |
| R10 | Railway and other rake costs were not on the bills page; storage was not in vendor billing. | Gang & Truck Bills lists all four kinds with cancel; Vendor billing shows storage billed. |

All of it is one custody ledger in the code (trucks received, deliveries, shifts, checks), so balances, delivery checks, storage tonne-days and the statement always agree.

## 5. Fourth review (same day): statutory and paperwork gaps fixed

| # | Gap | Fix |
| --- | --- | --- |
| S1 | Goods moved by our trucks and out of custody had no value, so the e-way bill rule could not be checked. | Goods value on trucks and deliveries; above the company's e-way bill limit (Common's setting, else Rs 50,000) the e-way bill number is required. |
| S2 | One e-way bill number could be typed on two trucks. | Refused across trucks and deliveries of the company. |
| S3 | The party's GSTIN was not recorded for the e-way bill and the consignment note. | Consignee GSTIN on trucks to a party and on deliveries, checked like any GSTIN. |
| S4 | The truck challan lacked what a GTA consignment note carries. | Challan shows consignor and consignee with GSTINs, goods value, e-way bill and who pays GST on the freight (vendor under RCM, or us). |
| S5 | Reverse charge on transport could be chosen for a vendor with no GSTIN. | Refused: RCM on GTA applies only to a GST-registered recipient. |
| S6 | Delivery challans lacked value, e-way bill and GSTINs. | Added. |
| B1 | No rake statement to send the vendor. | Printable rake statement: wagons against the RR, damaged bags, every truck with e-way bill and receipt, the bill. |
| B2 | Vehicle papers were flagged only after they ran out. | Papers due within 15 days are marked "renew soon". |
| B3 | Demurrage entry had to be worked out by hand. | The railway charge form starts with the rake's wagons and its hours past the railway's free time. |

## 6. Fifth review (same day): GST exemptions, rates at billing, work order

| # | Gap | Fix |
| --- | --- | --- |
| T1 | Handling and transport of food grains, agricultural produce or organic manure are exempt from GST (Notification 12/2017-CT(Rate), entries 21 and 54), but every bill charged 18%. | Contract flags "transport exempt" and "handling and storage exempt". Exempt lines carry no tax and the bill notes the exemption; exempt transport cannot be under RCM. |
| T2 | A rate changed after a rake closed changed what the rake was billed. | Closing freezes the contract's rates for that rake; reopening drops them. The rake screen says when frozen rates apply. |
| T3 | The vendor's work order or PO number was nowhere on our bills. | Work order no on the contract, shown on rake and storage bills (reference) and on the rake statement. |

Common dependency: an invoice that is wholly exempt should be a bill of supply; Common sales invoices have no such type yet, so H&T issues a tax invoice with GST 0 and the exemption note (same approach as the RCM bill).

## 7. Sixth batch (29 Dec, Rajan's four corrections)

| # | Correction asked | What the demo does now |
| --- | --- | --- |
| U1 | Goods in transit must not count in the godown balance or storage; only the signed receipt's actual MT and bags; no delivery or godown transfer before the receipt. | Custody counts a truck into a godown only from its receipt (date, MT, bags, who signed), and a shift between godowns only from its receipt at the other end. Before that it shows as "In transit" and is not held, not billed for storage, not deliverable or shiftable; the refusal says the goods are still on their way. |
| U2 | MT and bags both checked on delivery, transfer, shortage and receipt correction; backdated changes and cancellations safe; one vendor/branch lock for storage billing and custody. | Every outgoing movement is checked day by day (that day and every later day) in MT and, where the goods are held by the bag, in bags; bags are required then. Receipt corrections, deletions and cancellations re-check both. Every custody change and every storage bill of a vendor at a branch takes the same lock, so a bill and a delivery saved together cannot disagree. |
| U3 | Cancelling an H&T expense bill from Common Purchase: a clear message naming the H&T screen; H&T cancellation reconciles charge, payable, ledger and Rake Profit. | Purchase's cancel asks the module first and refuses with "This bill was made by H&T for ..., so it is cancelled there, with its entry: <screen>" before any stock check. H&T's own cancel reverses the purchase bill on the cancel date, marks the source charge cancelled and frees its entries; the walkthrough test checks payable 0 and rake profit. |
| U4 | E-way bill decision not bypassed by a blank goods value; value or a clear exemption reason; no reuse under concurrent saves; demo GST/RCM/exemption defaults not shown as production approval. | Trucks, deliveries and shifts need the goods value, the e-way bill number, or a reason from a short list (Annexure goods, non-motorised, customs, other with a written reason). The e-way bill number is locked while checked, so two dispatches saved together cannot share it. The contract and bill screens carry a "Demo defaults" note. |

Handoff for Cursor (Common, shared code; built only on the local demo branch):

- H-C1 Purchase cancel guard: `modguard.PurchaseBill` and one `modguard.CheckCancel` call at the start of Purchase's bill cancel (after the posted check, before payments, notes and stock checks), the same pattern Sales, Finance and Inventory already use. A module may then refuse with its own message.
- H-C2 Stock message on service bills: the independent test saw a stock message when an H&T expense bill (service lines only) was cancelled from Purchase. The guard now answers first in the demo; Common's cancel should not run stock or maker checks on service-only lines.
- H-C3 Bill of supply and reverse-charge flags on sales invoices (see sections 5 and 6): H&T still issues a tax invoice with GST 0 and a note.

Duet defaults in this batch (not Rajan's decisions): the e-way bill exemption list; a godown receipt needs who signed; a shift between godowns waits for its receipt like a truck; the custody lock is per vendor and branch.

## 8. Seventh review (29 Dec): payables, timing and paperwork

| # | Gap | Fix |
| --- | --- | --- |
| W1 | Truck hire from a goods transport agency (GTA) that charges no GST is under reverse charge for a registered recipient, but our hire bills carried no tax. | Transporter master: GST on its hire (not a GTA: none; GTA under reverse charge; GTA charging GST). A reverse-charge hire bill is a Common purchase bill marked reverse charge, GST 5% recorded and credited to "GST payable under reverse charge"; the transporter is owed the hire alone. Hire for goods whose transport is exempt carries no GST. |
| W2 | No help for TDS under section 194C on what we pay gangs, truck owners and transporters. | PAN on gangs and transporters, and the transporter's section 194C(6) declaration (10 trucks or fewer). New report "TDS 194C guide": each party's bills in the period, largest bill, rate by PAN (1%, 2%, 20% without PAN, nil with the declaration) and whether the Rs 30,000 bill or Rs 1,00,000 year limit is passed. Finance's payment keeps the TDS back as today. |
| W3 | A closed rake could wait for its bill indefinitely; a tax invoice for a service is due within 30 days (Rule 47). | "Rakes to bill" shows "Bill by" (30 days from closing) and marks a late one. |
| W4 | A truck reaching after its e-way bill ran out passed silently. | E-way bill validity is a day per 200 km or part (Rule 138(10)); a receipt after it needs a note of the extended or new e-way bill. |
| W5 | Goods could leave custody without the vendor's delivery order. | The vendor's DO number is required on every delivery from custody. |
| W6 | The custody statement left out goods on their way. | It shows "In transit" at the period's end beside the closing. |

Common dependency: receipts in Finance have no TDS field, so TDS the vendor deducts from our bills (section 194C, seen in Form 26AS) cannot be recorded against the invoice yet (C-TDS-1).

Duet defaults in this review: the GST mode list on transporters; the 194C rates and limits as the guide uses them; "Bill by" counted from closing.

## 9. Eighth review (29 Dec): closing custody and the godown (custody parts now Warehouse CNF)

| # | Gap | Fix |
| --- | --- | --- |
| Y1 | A delivery from custody had no proof that the party received it, and could be cancelled at any time. | Proof of delivery on each delivery: the day the party signed and who signed. The deliveries list shows "awaited" until then; after it the delivery cannot be cancelled (a return is entered as goods found in excess). |
| Y2 | Cancelling a truck, a delivery or a shift left its e-way bill live on the portal unnoticed. | The cancel answers with a reminder to cancel the e-way bill on the portal within 24 hours of making it (Rule 138(9)), or says it is too old to cancel there. |
| Y3 | A month's storage could be forgotten. | "Storage not billed yet" on the custody screen: each vendor with goods held, from the day after its last storage bill (or its first goods in) to today, in tonne-days and rupees at its contract rate. |
| Y4 | Trucks and shifts could be sent to a godown beyond its room. | Room in MT on a warehouse or godown (optional). A truck or shift to it is refused when goods held there and on their way, plus this lot, pass the room; the site is locked so two at once cannot both take the last room. A shortage or excess found at a check is not stopped. |

Duet defaults in this review: proof of delivery is needed only to stop a cancel (not to bill); the e-way bill reminder counts 24 hours from when the dispatch was saved here.

## 10. Ninth review (29 Dec): dates and contracts

| # | Gap | Fix |
| --- | --- | --- |
| Z1 | Unloading, or a truck loaded straight from a wagon, could be dated after the rake was released; the release could be dated before the last wagon work. | Wagon work after the release day is refused, and so is a release before the last wagon work. Trucks from the platform may still follow. |
| Z2 | A storage bill over a period that crossed a new contract's start was charged wholly at the new rate. | Refused, naming the day: the days before are billed under the contract then in force, the rest on its own. "Storage not billed yet" says the same. |
| Z3 | Two contracts for one vendor at one branch could overlap, so which rate applies was a guess; and a contract could not be given an end, so a renewal was impossible without overlap. | An overlapping contract is refused. A contract can be given its last day (not before a rake placed or storage billed under it); the renewal then starts after it. |
| Z4 | The same railway receipt (RR) could be entered as a rake at two branches. | One RR is one rake in the company. |

## 11. Rajan's three fixes (29 Dec)

| # | Asked | Done |
| --- | --- | --- |
| R1 | One vendor/branch overlap rule and transaction lock on contract create, last-day change and reactivation; extending the old contract after a renewal must not create an overlap. | One check (`contractClash`) with the vendor-and-branch lock on all three; moving the old contract's last day into the renewal's days is refused, and so is switching on a contract whose dates overlap the one in force. |
| R2 | Old unbilled days billed at the rate of the contract then in force, even after it ended; every unbilled stretch in Storage Due, even if a later period was billed first; correct date and rate on a rate change; bills already made safe. | Storage is priced day by day at the contract in force that day (an ended or switched-off contract still prices the days it covered); a period across a renewal bills one line per contract. Storage Due lists each unbilled stretch between the first goods in and today, less billed periods. Existing bills are not touched. |
| R3 | A new numbered migration for one RR per rake company-wide; upgrade from an old demo checked; duplicate RRs listed and the upgrade stopped. | `00002_rr_company_unique.sql` (H&T schema 2, package 0.2.0); 00001 keeps its branch-wide index as applied. With the same live RR at two branches the upgrade stops, lists each RR with its rakes and branches, and changes nothing. An old demo (built at 8fffa58, schema 1) upgraded to schema 2 with its data intact. |

Tests: `TestHandlingStorageRates` (renewal guard, rates by day, later-first billing, ended and switched-off contract, bills unchanged) and `TestHandlingRRUpgrade` (stop with the list, then upgrade after one rake is cancelled), with `TestHandlingRake` and `TestHandlingCustodyFlow`.

## 12. Rajan's five decisions (29 Dec): the remaining flows

Rajan settled the five open points on 29 Dec; four are built here (local demo, synthetic data, H&T schema 3 by `00003_flows.sql`, package 0.3.0). Common code, `main`, Petroleum PR #126 and the live ERP are untouched.

| # | Rajan's decision | Built |
| --- | --- | --- |
| F1 | Own truck costs: diesel, driver, toll and the like linked to the trip and shown in Rake Profit. | A rake's other cost can name a trip (a load carried by one of our own trucks) and its kind (diesel, driver, toll, repair, other). It posts like any other rake cost (a purchase bill to the party) and shows under **Own trucks** in Rake Profit, apart from Other. A hired or vendor's truck is refused (its cost is its hire), so is a date before the trip; a load with a trip cost cannot be deleted. |
| F2 | Shortage claims: transit and custody shortage with evidence and approval; the vendor's claim and the transporter's recovery tracked apart; the approved posting linked to the source entry. | Shortage claims (draft, then approved, or cancelled): a transit claim on a received truck (no more than its receipt shows short) or a custody claim on a shortage found at a godown. Evidence is required. Approval posts journal source `handling.claim` against the claim: the vendor's claim to Stock losses and Expenses payable (2300), the transporter's recovery from Stock losses to Advances and deposits (1500), each line naming the party; the claim names the truck or godown check it came from. Cancel reverses on the cancel date; the receipt, the load and the shortage behind a live claim cannot be changed or cancelled. The transporter's recovery is recorded separately (recovered on, how). Rake Profit shows approved transit claims net of recovery. |
| F3 | Warehouse billing: where the contract applies, a separate bill for warehouse loading and for warehouse-to-customer transport; each bill linked to its source; no double billing. | Two new service kinds, warehouse loading (a tonne or a bag) and warehouse-to-party transport (a tonne, a tonne-km, a bag or a trip). A delivery out of custody records whether we loaded it and whether our transport carried it (with km). Warehouse bills make one GST invoice for loading and another for transport, each line at the contract in force on the delivery day. Each delivery carries the bill that billed each service, so a second bill finds it billed (two bills at the same moment: one bills, the other is refused), a billed delivery cannot be cancelled, and the invoice cannot be cancelled from Sales. |
| F4 | Gang bills rake-wise; weekly settlement groups several approved bills in one payment. Demurrage as a railway expense; its recovery from the customer out of scope. | Gang wage bills stay one a rake. Gang weekly settlement lists a gang's bills in a week with paid and due, and pays the ticked ones in one Common Finance payment allocated to each bill (Common's own payment; H&T keeps no copy). A paid gang bill cannot be cancelled. Demurrage stays a railway charge (a bill to the railway) and shows in Rake Profit; no recovery from the vendor. |

Tests: `TestHandlingFlows` (rake to billing, settlement and Rake Profit; trip costs; transit and custody claims approved, posted, cancelled; warehouse bills, duplicate and concurrent billing refused, billed delivery and invoice cancel refused; one payment for two gang bills), with the earlier four.

### Cursor handoff (Common dependencies of this round)

- C-CLAIM-1: the plug-in journal (`ledger.PostJournal`) cannot name a party on a line, so a claim posts to Expenses payable and Advances and deposits with the party in the narration, not to the vendor's and transporter's party ledgers. Proposed: a party on `JournalLine` (as the ledger's own sources have), then the claim posts to receivables and payables directly.
- C-SRC-1: the claim widens `journal_entries_source_check` from its own migration (as the Fuel station does); proposed again: a source registry in place of the list.
- C-PAY-2: weekly gang settlement uses Common's payment with allocations; TDS under section 194C, where due, is deducted in Finance (H&T only shows the guide).
- C-NOTE-1: a recovery set off against a transporter's hire, or a vendor's claim set off against our bill, is a Common debit or credit note; H&T only records that it was recovered.

## 13. H&T and Warehouse apart (Rajan, 29 Dec)

Rajan: H&T and Warehousing are two separate businesses. H&T handles the rake and brings the goods to the local warehouse or godown; the warehouse receives the stock sent by H&T and then works on its own, like a C&F (clearing and forwarding) agent. So the warehouse part found inside H&T was taken out (`00004_warehouse_out.sql`, package 0.4.0):

| Taken out of H&T | Now |
| --- | --- |
| Deliveries out of a godown (with proof of delivery and challan), custody moves (shifts, shortages, excesses), custody balances and statement | Warehouse (CNF) module |
| Storage bills, Storage Due, storage service kind and its rates | Warehouse (CNF) module |
| Warehouse loading and warehouse-to-party transport bills (F3 above) and their service kinds | Warehouse (CNF) module |
| Warehouse room (capacity) | Warehouse (CNF) module |
| Custody shortage claims (F2 above, custody side) | Warehouse (CNF) module; H&T keeps transit claims |

H&T keeps the rake, unloading, trucks and transport to the party or to the warehouse, the warehouse's signed receipt (the hand-over: who signed, MT, bags; a truck it signed for is not removed), transit shortage claims, rake billing, gang and truck bills, weekly gang settlement, railway charges and Rake Profit. The two modules share no table; the warehouse records its own receipt of what H&T delivered. A database still holding warehouse records stops at 00004 with the list and changes nothing (synthetic demo: reset it).

## 14. Out of this round (open points for Rajan)

- Demurrage recovery from a vendor when the delay is the vendor's fault (Rajan: out of scope for now).
- Recovery from a directly hired truck's owner (only a transporter's recovery is tracked) and from a godown keeper.

## 15. Review corrections (1 Jan 2027, HT-01 to HT-04, reviewed head fabcac98)

| Item | Result | Evidence |
| --- | --- | --- |
| HT-01 weekly gang settlement retry | **Fixed.** Reproduced: each Pay attempt made a new random key, so a lost create answer and a retry made a second draft payment. Now one key per unchanged settlement intent (gang, branch, week, bills, amounts), kept in the browser across reload; the intent's payment id is kept; before any retry the dues are read again, a single waiting draft is approved instead of paying again, two or more drafts stop with a message; Pay is disabled while a draft waits. `flows.go` now lists each bill's allocations with status (draft, posted), shows draft amounts as pending (not paid) and gives the payable amount (due less drafts). | `TestHandlingFlows` (600 + 400 bills, another operator pays the 400 bill first, same key retried returns the same payment, draft shown as pending, approve leaves due 0, exactly two posted payments); `gangpay.test.tsx` 4 tests (lost create retried with the same key, double click sends one request, reload reuses the stored key, a waiting draft is approved, not paid again) |
| HT-02 Rack Receive and child screens | No defect reproduced. Every Rack Receive write locks the rake row (`lockJob`), so checks run one at a time. Excess wagon/product/distribution quantities, duplicate Add (request key), cutting a wagon or distribution under its challans, and cancel restoring the wagon quantity are refused or handled. | Existing `TestHandlingRackPopups`, `TestHandlingRackReceive`, `TestHandlingRRUpgrade` pass |
| HT-03 Movement and signed handover | No defect reproduced. Signed receipt needs signer and bags at a godown, date from loading day to today, not above loaded MT/bags; a signed truck cannot be removed; a receipt with a claim or billed hire cannot change; no CNF stock is created. | Existing `TestHandlingTransitFlow`, `TestHandlingRackPopups`, `TestHandlingFlows` (claims) pass |
| HT-04 Bills, costs and reports | No defect reproduced; coverage added. A second close of a closed rake (retry after a lost answer) is refused with no new invoice, bill or journal. A close that fails while making the gang/hire bills keeps nothing (rake stays open, no rate snapshot, bill or journal) and the next close makes one set. | `TestHandlingFlows` (new checks, failure forced by a test-only trigger on `purchase_bills`) |

Checks run locally (PostgreSQL 16, synthetic data): `go test ./cmd/api -run 'TestHandling|TestRouteInventory|TestBusinessModules'` pass; handling vitest 2 files / 16 tests pass; tsc and eslint (handling) clean.

Not run: browser walkthrough (BLOCKED: no browser here can open the local app and there is no preview URL). Screens needing visual acceptance: Rack Record, Rack Receive and its child forms, Local and Rack Movement, Receipt, Weekly Gang Settlement, Rake Profit.

Open for Rajan (not defects): items in section 14 stay open.

## 16. Round 2 review (review of d796d1cc, 2 Jan 2027): HT-05 and HT-06

Kept: the payment retry key, draft visibility, pending versus paid amounts and the rollback
protections (HT-01 tests still pass).

| Item | Reproduced on d796d1cc | Change | Evidence |
|---|---|---|---|
| HT-05 approving a different payment (financial priority) | Yes. With bill A (600) ticked, another operator's draft for bill B (400) appeared before the refresh; Pay approved B's draft (one approval sent for B) because the refresh found exactly one draft. | Pay and Approve are separate intents. **Pay ticked bills** makes one payment for the ticked bills and approves only that payment, after Finance's own copy is checked field by field (branch, supplier, account, amount, date, mode, reference, the full allocation set) against what was sent; any difference stops it. A draft already covering a ticked bill stops Pay. Each draft is listed in full (amount, supplier, account, mode, reference, date, who made it, every bill it allocates to, including bills outside the list) with its own **Approve this payment** button, which approves that payment id at the version shown, only if it is still there unchanged; a draft that vanished is never replaced. A draft that also covers a bill outside the list, or another supplier or branch, is not approvable here and links to Finance. Finance's own approve rules (rights, maker and checker) still decide. Server: `gang-settlement` drafts now carry the payment's version, branch, supplier, account, amount, mode, reference, maker, the full allocation set and whether it lies wholly in the list. | `gangpay.test.tsx`: Pay for A sends no approval for B's draft (fails on d796d1cc: one approval); a vanished draft makes nothing; a draft reaching outside the list has no Approve here and blocks Pay; explicit approval of a shown draft at version 4. `TestHandlingFlows` (DB): draft details match Finance. |
| HT-06 freshness and retry | Yes. A failed refresh fell back to the cached list and the payment went ahead; changed dues were paid as read; after a lost approval answer a retry made a second payment; with browser storage off the retry used a new key. | A failed refresh stops the payment ("nothing was paid"); changed dues, or a changed draft list or version, stop it and say what changed. The intent keeps one key and, once made, its payment id, in page memory and (where allowed) browser storage, as a fingerprint only (no payment data). A retry after a lost create resends the very same body with the same key and gets the same payment back; after a lost approval it reads Finance: posted reads as done, draft is approved only if it matches, cancelled stops. A double click sends one request. | `gangpay.test.tsx`: failed refresh and changed dues pay nothing; lost approval = one create, one approval; storage off keeps the key; lost create 600 + 400 = one payment of ₹1,000 with two allocations and one approval (no second draft). `TestHandlingFlows` (DB): the same key returns the same payment; approved once, nothing due, one posting. |

Visual acceptance: NOT RUN here (no browser can open a local address; no reachable preview). On an
owner PC: `.\scripts\petro-demo.ps1` with Handling & Transporting on, then Handling > Rack Record,
Rack Receive, Admin Charge, Wagon Entry, Distribution, Delivery Challan, Local/Rack Movement, signed
receipt, transit claims, Gang weekly settlement and Rake Profit.

## 17. Round 3 review (review of 68575c40, 2 Jan 2027): HT-07 and HT-08

| Item | Reproduced on 68575c40 | Change | Evidence |
|---|---|---|---|
| HT-07 Pay resumes an older selection (highest financial priority) | Yes. Bill A (600) was paid, its approval answer lost; the user then ticked only bill B and pressed Pay: A's payment was approved again from the stored intent (a second approval sent for A), and B was not what was paid. Also, every reason the screen wrote ("Nothing was paid: …") reached the user as "Something went wrong", because plain errors are shown generically. | `frontend/src/components/handling/handling.tsx`: the stored intent carries the operator (line 2736) and is kept under company and operator (`storeKey`); an intent of another operator, or without one, is never read. Pay (line 2844) reads the dues now and builds the payment from the bills ticked now; it uses a stored intent only when it is exactly that payment (same fingerprint, same operator); a different, unfinished earlier payment stops Pay with nothing made or approved. A separate **Resume previous payment** (line 2902, card at line 2977) finishes exactly that earlier payment: with its own body (this page only) it resends the same key or approves the same payment once Finance's copy matches; without its body it points to the Draft payments list. **Forget it** drops the stored intent. An earlier intent whose payment is approved or cancelled in Finance is forgotten. A lost create that comes back with the same key is approved only if no other draft covers a ticked bill. The screen's own reasons now reach the user (`PayStop`, line 2793). | `ht07.test.tsx` (3): B ticked after A's lost approval approves nothing and makes nothing, then Resume previous payment approves exactly A's payment once; an intent stored by another operator is never used; a lost create for A, then A and B ticked, makes nothing until Forget it, then one payment of 1,000 with a new key. The first fails on 68575c40 (two approvals for A). `gangpay.test.tsx` (10) still pass. |
| HT-08 Finance data by right | Yes. Anyone with the labour view right read, for every bill, Finance's payment numbers and allocations, and each draft's account, amount, mode, reference, maker and other bills. | `backend/internal/handling/flows.go` `gangSettlement` (line 516 on): Finance's payment details are answered only to a user with the Finance payment view or approve right **at this branch**; anyone else gets each bill's amount, paid and due, and `awaiting` (a payment waits for approval), with no payment list, allocations, pending or payable amounts and no drafts (`financeHidden`). `canPay` is true only with Finance approve and create at this branch. The screen shows "A payment waits for approval" and no Pay or draft approval without them (line 2965). | `TestHandlingFlows` now calls `checkSettlementScope` (`handling_scope_db_test.go`) while a draft waits: a labour-only viewer and a user with Finance rights at another branch only see the minimal status (no draft id, no "Draft, not approved", no account); a Finance viewer at the branch sees the draft but cannot pay; a Finance approver with create sees it and can pay. Fails on 68575c40 (labour viewer sees the draft). `ht07.test.tsx` (HT-08): the minimal answer shows "waits for approval" and no Pay, even for a company-wide approver the server says cannot pay here. |

Browser journeys: NOT RUN (no browser reaches the local app here). Owner-PC launch:
`.\scripts\petro-demo.ps1` with Handling & Transporting on (synthetic gang G1, two rake wage bills),
then Handling > Gang weekly settlement. Journeys: (1) tick bill A, Pay, stop the server before the
approval answers; restart; tick only bill B and Pay: refused, "Resume previous payment" shown;
press it: A approved once; (2) sign in as a user with only the labour view right: amounts and "A
payment waits for approval" only, no Pay; (3) a Finance approver of another branch: the same.

Checks at this head: backend `go test ./cmd/api ./internal/handling` pass; vitest 751 pass (77
files); tsc, eslint and `next build --webpack` pass.

Compatibility with the latest #126: a disposable checkout of this branch (2bd7d2e1 plus this handoff)
merged with duet-d3 at 0ae6340f merges with no conflict; in it `go vet`, the pump and H&T DB tests,
tsc and the pump and H&T component tests (64) pass. Nothing of #126 is copied here.

## 18. Round 4 review (review of 7421a138, 2 Jan 2027): HT-09 and HT-10

| Item | Reproduced on 7421a138 | Change | Proof |
|---|---|---|---|
| HT-09 cheque details | Yes. Gang weekly settlement offered cheque but sent no instrument; Finance (`finance/payments.go` 155-164) refuses a cheque with no number, so a cheque settlement could never be made; drafts showed no cheque. | `frontend/src/components/handling/handling.tsx`: Cheque number and Cheque date (Instrument for transfer and UPI), checked as Finance does (`instrumentOf`: trimmed, required for a cheque, at most 40, optional date as 2026-04-01); sent in the payment body, part of its fingerprint (identity), compared with Finance's copy before approval (`paymentDiffers`), shown on drafts and on the earlier payment, resumed as sent. A change of mode clears them; cash carries none. `backend/internal/handling/flows.go`: drafts carry `instrumentNo` and `instrumentDate`. | `ht09.test.tsx` (HT-09, 5). `TestHandlingFlows` (DB, real Finance flow): the week's cheque without a number is refused by Finance (422 instrumentNo); with `  CHQ-SYN-0001 ` and a date, the draft shows `CHQ-SYN-0001` and the date. |
| HT-10 safe Resume | Yes. With no payment id, Resume replayed `makeAndApprove` with the stored body without reading dues or drafts again, so a bill paid meanwhile could be paid twice. | `checkStillDue` before Resume makes or approves anything, on both the id and the no-id path: same branch and supplier; account still a cash or bank account here; instrument valid; every bill still in the gang's week and owing at least what it allocates; no other draft over its bills. A draft that is exactly this payment (same amount, bills, account, mode, instrument, reference; or its known id) is not counted against it, and its original idempotency key returns it. Each stop names its reason and nothing is made. The earlier payment shows its bills, amounts, mode and cheque, so equal totals are told apart. Inputs stay as sent while paying or resuming. An already posted payment returns the original (existing path). | `ht09.test.tsx` (HT-10, 6): a bill paid meanwhile, another draft over its bills, a changed supplier each stop it with no create; the exact own draft from a lost create is finished with the same body and key; the earlier payment lists its bills and cheque; inputs are frozen while paying. All 11 fail on 7421a138. |
| Claim journal parties (#140 handoff) | The claim journal named the vendor and transporter only in narration. | `flows.go` claim approval: the claim payable line names the vendor (customer) and the recovery line names the transporter's party ledger (supplier). Past claim journals are not rewritten. | `TestHandlingFlows`: both party lines found on the approved claim journal. |

Withholding: the gang settlement deducts no TDS (the TDS 194C guide only); Finance records any TDS on
the payment, so it is never deducted twice here. Still Common's (Cursor, #140 offers them, H&T does not
call them yet): expense mapping for service items (`items.expense_account_id`), receipt withholding
(`payments.tds_section` on a receipt), reverse charge and bill of supply treatment on H&T sales
invoices, and partial credit notes. Safe current behaviour: H&T keeps Purchased services and
expenses, taxable invoices and Finance-side TDS.

Against Cursor's #140 (disposable combination `/tmp/combo-ht`: `127bc13d`, `8c811e82`, `4609618d`; not in this branch): `/tmp/combo-fp`
(#126 + #140 `40fbab9f`) merged with `7421a138` (4 conflicts: docs, the ownership list and
`purchase/bills.go`, where both sides add the same cancel guard call; Common's side kept), this
round's changes, then one fix: `modguard.PurchaseBill` is declared by both #133 and #140, so the
duplicate is dropped (when #140 lands, this branch drops its own copy of that Common line). All H&T
DB tests pass there, with #140's `TestHandlingCommonContracts` (`go test ./cmd/api -run TestHandling`).
H&T migrations are safe on #140 (the CHECK rewrite skips when the CHECK is gone; #140's `00117`
already registers `handling.claim`).

Browser journeys: NOT RUN (no browser reaches the local app here). Owner-PC route: H&T > Gang weekly
settlement. Journeys: (1) mode cheque with no number: refused, nothing paid; (2) cheque with number:
one payment, draft shows the cheque; (3) stop the server after Pay, pay one bill from Finance, then
Resume previous payment: refused with the bill's new due.

## 19. Round 5 review (review of c9c71438, 2 Jan 2027): HT-11 and HT-12

| Item | Reproduced on c9c71438 | Change | Proof |
|---|---|---|---|
| HT-11 payment identity | Yes. Resume and the still-due check took a draft as "its own" when its amount, bills, account, mode, instrument and reference were equal (`sameDraft`), so someone else's equal draft was not counted against it and a second payment was made and approved beside it. Pay with a kept intent and no id posted first and checked competing drafts after. | `flows.go`: each draft carries its `requestKey`, answered only to the user who made it. `handling.tsx`: a draft is this payment only by its payment id or that request key (`isOwn`); `sameDraft` is gone. Resume with an unknown id finds its own draft by the original key and approves exactly that payment, sending nothing; otherwise it checks the bills, then sends the original key (Finance returns the payment if that key made one). Pay stops before anything is sent when any draft other than its own covers a ticked bill. Approve this payment runs the same check: its bills still owe what it allocates and no other draft covers them. | `ht11.test.tsx` (HT-11, 4): an equal draft by someone else stops Resume with nothing made or approved; the draft with this screen's key is approved exactly with no second create; Pay sends nothing beside an equal draft; Approve this payment is refused while another draft covers its bill. 3 of 4 fail on c9c71438 (the Pay case was already safe because the bill shows nothing payable). `ht09.test.tsx` updated: its own draft is found by key. `TestHandlingFlows` (DB): the maker's draft carries its request key. |
| HT-12 due semantics | Yes. A bill's due was its total less payments only; debit notes were ignored, so a credited bill showed too much due and a payment could over-allocate. | `flows.go`: due is Finance's own rule, total less what payments settled (TDS withheld on a payment is part of it) less what notes credited; available (`payable`) is that less what drafts hold; each bill answers `credited`. `handling.tsx`: a real calendar date is required for the instrument (`realDate`, 2027-02-30 is refused); branch, gang and week stay disabled while a payment is being made, resumed or approved. | `TestHandlingFlows` (DB): gross 1000, settled 220 (200 paid, 20 TDS), credited 100, a draft of 80: due 680, available 600. Fails on c9c71438 (780). `ht11.test.tsx` (HT-12, 2): the impossible date is refused with nothing made; branch, gang and week are disabled during a payment. Both fail on c9c71438. |

### Against Cursor's #140 (disposable combination)

Refs and apply order: the Fixed Pump integration (Fixed Pump handoff section 24: #140 `e65d6e59` +
#126 `cc3a7d12` + `FP-27-combo-140.patch`), merge this branch's head (4 conflicts:
`purchase/bills.go`, `archcheck/ownership.json`, `docs/API_ROUTES.md`, `docs/MODULES.md`; keep the
combination's side, where `bills.go` already calls `modguard.CheckCancel`), then
`git apply docs/handoffs/patches/HT-11-combo-140.patch` (one `modguard.PurchaseBill`).
All `Handling` DB tests pass there (25 s), including `TestHandlingCommonContracts`, which covers the
combination checks asked for: claim journals naming the party, partial notes, service bills by expense
mapping, reverse charge, bill of supply and receipt TDS, and one payment over two bills; and the
HT-12 figures above.

Browser: NOT RUN (no browser reaches a local app here).

CI note (Round 5): the first PR run of this round (53289655082) failed only in archcheck, `pump_handover_requests has no owning module`, a table the Fixed Pump base added (FP-26). It is fixed on `duet-d3` (`e0b04b5a`), not copied here; this push starts a run on that base.

## 20. Round 6 (2 Jan 2027): HT-13 to HT-15

Refs: #133 `61274862` (base `duet-d3`), merged with `duet-d3` `2c523548`; #140 `25ab1d47` read only.
Labels: ON PR, COMBINED BUILD ONLY, BLOCKED, NOT RUN.

| Item | Label | Change | Proof |
|---|---|---|---|
| HT-13 Finance balances | ON PR; COMBINED BUILD ONLY (bill withholding) | Finding: on #140 a purchase bill may carry its own withholding (`tds_amount`), which Finance takes off what it owes (`finance/payments.go` `docsQuery`), but only for purchase of goods (`tds_section` must be `194Q`, `00121_petroleum_tax.sql`; `purchase.RecordBillWithholding` on a draft only). A gang labour bill is a service (contract work, TDS under 194C, withheld on the payment), so it cannot legally carry it, and H&T never sets it. The gang settlement now answers `withheld` per bill: always 0.00 on this branch; in the patch `HT-16-combo-140.patch` it reads `tds_amount` and takes it off the due as Finance does, so the screen matches Finance even for a row set by hand. Payment-side TDS stays inside Paid, as before. The screen shows each bill's breakdown: total − paid − credit notes (− withheld on the bill) = due; in drafts; free to pay. | ON PR: `TestHandlingFlows` HT-12 block unchanged (1000, settled 220 with 20 payment TDS, credited 100, draft 80: 680 / 600) plus every bill `withheld 0.00`. `ht14.test.tsx`: the breakdown line for 1000 − 200 − 100 − 20 = 680; 80 in drafts, 600 free. COMBINED: every bill H&T posted has no bill withholding; with 194Q 20 set by hand, paid 200, credited 100, draft 80: due 680, free 600, Finance's outstanding 680. |
| HT-14 one approval action at a time | ON PR | Pay, Resume previous payment and Approve this payment claim one guard at the press; a press refused by it (`BusyStop`) touches nothing, not even the list; all three buttons, Forget and the inputs wait while one runs; a bill wholly reserved by drafts (free to pay 0) has no tick box. Each path still rechecks identity, version, scope, its own allocation and the current due before approving (HT-10, HT-11). Finance's approval locks the bills and refuses over-settlement, which is the final safety in the transaction. | `ht14.test.tsx`: Pay and Approve pressed in the same moment send one create and no approval of the other draft; the other press is refused with "A payment is already being made."; inputs frozen. `gangpay.test.tsx` updated (reserved bill cannot be ticked). `TestHandlingFlows`: two operators' drafts over the same 600 approved at once: exactly one posted, the bill never paid beyond its total. HT-11 and HT-12 tests still pass. |
| HT-15 H&T callers against current Common | COMBINED BUILD ONLY | No code change needed in H&T beyond the patch's withholding reading. | All `TestHandling*` DB tests pass on the combination (17 s): claim parties through the claim flow (vendor as customer on the payable, transporter's supplier on the recovery, every line on the claim's branch), service bills (GST, reverse charge GTA transport bill, exempt handling and transport, the notes they carry), expense bills with the GTA hire under reverse charge and its RCM payable, labour bills, payments. A transporter without a party ledger, or with a ledger that is not this company's supplier, is refused at creation (ON PR too), so a claim's recovery always has its supplier. Common-only evidence (not through H&T flows): `TestHandlingCommonContracts` on the combination (party on a plug-in journal, partial notes, service bills following an expense mapping, reverse charge and bill of supply on sales, receipt TDS, one payment over two bills). NOT RUN through H&T flows: a partial note and a receipt with TDS against an H&T service invoice (made in Common's own screens). |

Apply order for the combined build: `git checkout 25ab1d47`; `git merge <#133 head>` taking #140's side in
the Common files (including `internal/purchase/bills.go`) and joining `ownership.json` (add the call
`sales → organisation`, H&T registers its module); `git apply docs/handoffs/patches/FP-28-combo-140.patch`;
`git apply docs/handoffs/patches/HT-11-combo-140.patch`; `git apply docs/handoffs/patches/HT-16-combo-140.patch`;
regenerate `docs/API_ROUTES.md` and `docs/MODULES.md`. Checked on tree `24dd6d14`. archcheck there: the
three pump `upward-call` findings and `sales → organisation`, the same layer-map gap (owner Cursor).

NOT RUN: browser walkthrough (the remote browser cannot reach a local server).

## 21. Round 7 (2 Jan 2027): HT-17 and HT-18

Reviewed head `82a3d371`; refs read first: this branch, `duet-d3` `4fb392f7` (merged in), #140
`25ab1d47`. Labels: ON PR, COMBINED ONLY, BLOCKED, NOT RUN.

| Item | Label | What changed | Proof |
|---|---|---|---|
| HT-17 payment recovery across tabs | ON PR | `handling.tsx` `intentStore`: storage is the record every tab shares. A successful read that finds nothing drops this page's memory of the intent and its body (another tab finished or cleared it). Memory is used only where storage cannot be read, or for a key whose storage write failed. Bodies are kept in memory only, under the intent's own key. A write goes through only into an empty slot or the same intent (same key, same payment id once known); a clear only when the slot still holds the intent named by key and payment id. A late step for A that finds B stops with "replaced this one meanwhile" and approves nothing. | `ht17.test.tsx`: cleared in another tab does not return and the next Pay uses a new key; a late create answer for A leaves B in storage and approves nothing; storage refusing writes keeps the intent in memory and nothing is approved by itself. The first two fail on `82a3d371`. |
| HT-18 one final check on every approval path | ON PR (the screen); BLOCKED (inside Finance's approval) | Paths traced: Pay new (make, then approve), Pay with a known payment id, Pay with its own draft (request key), Resume with a known id, Resume with its own draft, Resume that makes, and Approve this payment. All now end in `finalApprove`: Finance's copy read then must be a draft of this branch, supplier, account, amount, instrument and allocations; the amount must equal the allocations; `checkStillDue` reads the settlement again (supplier, account, instrument, no other draft over its bills, each bill still owes what it allocates after other drafts, this payment's own reservation left out); Finance is read again and that same version is approved; the approved copy is read back and a difference is reported. Approve this payment also refuses a Finance version other than the one shown. | `ht17.test.tsx`: a draft edited in Finance since it was shown is not approved; Pay on a payment made earlier is refused when Finance's copy changes during the check; an approved copy that differs is reported. `gangpay.test.tsx` and `ht11.test.tsx` updated with Finance's copy. |

The dues rule is unchanged and counts withholding once: due = total − paid − credited − withheld,
and a bill's payable is its due less other drafts' reservations (the payment's own excluded). On
this branch purchase bills carry no TDS, so withheld is 0.00 (`handling_flows_db_test`). COMBINED
ONLY (HT-16 patch): 1,000 less 220 paid (with 20 TDS under 194Q) less 100 credit gives due 680; an
80 draft reservation leaves 600 payable; outstanding 680. Claims, partial notes and receipt TDS run
through H&T in `TestHandlingCommonContracts` in the combination.

BLOCKED (owner Cursor): Finance's `approvePayment` does not read or check the version it is sent
(`finance/payments.go`, approve handler; it checks status, party, account, limits, period and
allocations against the locked bills), and there is no in-process approval a module can call in its
own transaction. So the checks above run just before the approval, with a read-back after it; the
identity and revision check inside the approval transaction needs Finance to refuse a stale version
(`409 stale`, as edit and allocate already do). Finance already refuses over-allocation against the
locked bills, so two operators cannot both pay one bill (`handling_flows_db_test`, exactly one posted).

Browser: NOT RUN.

## 22. Round 8 review (2 Jan 2027, HT-19 and HT-20, reviewed head ba201013)

Refs read first: this branch `ba201013` (no commits since), `duet-d3` `4991b4ae` (merged in), #140
`25ab1d47`. Labels: ON PR, COMBINED ONLY, BLOCKED, NOT RUN.

| Item | Label | Change | Evidence |
|---|---|---|---|
| HT-19 approve only the reviewed version | ON PR (screen); BLOCKED (Finance, owner Cursor) | `handling.tsx` `finalApprove(id, body, reviewed)`: every Pay, Resume and Approve path passes the version the operator reviewed (the shown draft's, or the version Finance answered for the payment just made, resumed or found by its key) and any other version is refused, even with the same amounts. An already posted payment counts as done only when it is exactly the one checked: identity, branch, supplier, account, date, mode, instrument, allocations and no tax withheld (a gang payment withholds nothing in Finance; the bills' TDS is already in what they owe). The approved copy must read back as posted and the same; cancelled, changed and unknown are reported as such, and nothing is made after an uncertain approval. | `ht19.test.tsx` (HT-19, 4): shown v7, read v7, then two matching reads of v8 → no approval; a posted copy with ₹650 against ₹600 → "differs", not done; read back cancelled → not reported approved; the approval body is `{version: 7}`. 3 of the 4 fail on `ba201013`. |
| HT-20 a set-aside payment stays set aside | ON PR | The intent store separates the initial reservation (an empty slot, or this very intent with the same key, actor and signature) from a continuation (recording the payment it made), which needs the live intent with the same actor, key and signature. After Forget, in this tab or another, the slot is never filled again by a late create: nothing is approved and the draft made is named for review under Draft payments. A replacement B is never overwritten; a known payment id is kept by a later write without one. The due and TDS working is unchanged. | `ht19.test.tsx` (HT-20, 4): Forget in another tab during a slow create → slot stays empty, no approval, the message names Draft payments; a replacement B with its payment id survives A's late answer; with storage denied a page-memory Forget is final; a live intent still pays ₹600 on LB-1 and approves once. 2 of the 4 fail on `ba201013`. |

### Common dependency (release blocker, owner Cursor)

`backend/internal/finance/payments.go` `approvePayment` locks the draft but does not compare the
version it is given (on this branch and on #140 `25ab1d47`). Requested: after the lock and before
anything posts, refuse a version other than the draft's with 409 `stale` and no side effects. The
contract test `TestFinanceApproveChecksVersion` (`cmd/api/handling_finance_contract_db_test.go`,
skipped unless `SPJ_FINANCE_APPROVE_CONTRACT=1`) makes a draft, edits it to version 2, and approves
at version 1: today Finance answers 200 and posts `DIBRPY2627000001`; it must answer 409 with nothing
posted. Once Common carries the check, the variable can go and the test joins the suite unchanged.
Screen rereads narrow the window but cannot close this race.

Browser with two tabs and branch rights: NOT RUN (the remote browser cannot reach a local app here).

## 23. Round 9 (3 Jan 2027): HT-21, HT-22 and the settlement intent under storage failure

Reviewed head `43b3c383`; base `duet-d3` now `834eaa68`, merged in (generated `docs/API_ROUTES.md`
regenerated). Labels: ON PR, COMBINED ONLY, BLOCKED, NOT RUN.

| Item | Label | Change | Evidence |
|---|---|---|---|
| HT-21 Resume previous payment verified | ON PR | One verified outcome for a payment Finance shows approved, used by Pay (kept intent), Resume, a known id and Approve: it is this payment only when its body is at hand, the operator and fingerprint are the intent's, and Finance's copy matches branch, supplier, account, date, mode, instrument, reference, amount, allocations and tax withheld. A posted status alone never clears the note; a missing body after a reload asks for a check in Finance and keeps the note. Every Finance read must name the payment asked for (`readPayment`). Resume is bound to the intent shown (key, fingerprint, payment id); one replaced before the press is left as it is. An unreadable Finance copy keeps the note. | `ht21.test.tsx` (HT-21, 6): retained ₹600 intent, Finance posted ₹650: reported as differing in amount, not as already approved, note kept; tax withheld ₹6, another bill and another payment id each reported, nothing cleared; after a reload without the body, not taken as a match; a replacement written before the press is left and nothing is done; unavailable readback keeps the note, cancelled is reported with nothing approved; an exact approved copy is done once and the note goes. |
| HT-22 the final approval window | ON PR | `finalApprove` takes the intent for intent-based approvals (Pay, Resume, own draft by key) and checks, right before `approve`, that the live stored intent is still that one (key, operator, fingerprint, payment id). Forgotten or replaced: nothing is approved, the replacement is kept, the draft stays for review. Approving a listed draft on its own stays separate. An approval with no answer (network or 5xx) is read back: approved and the same counts once; still a draft is reported; nothing more is made. | `ht21.test.tsx` (HT-22, 4): the intent removed in another tab during the bills re-read: no approval, error names the set-aside, draft left; a replacement written in that window is kept and nothing approved; approval with no answer then posted and the same: success, one create; no answer with Finance still a draft: reported, one create, no success. |
| CNF-24 repeated: settlement intent under storage failure | ON PR | `intentStore` uses one ownership rule: a readable stored intent of another tab wins over this page's memory-only one (its write failed) and survives its late steps; the shared slot is removed only on a verified match; a failed remove keeps the body so a later press can verify it. A note says when this page holds such a local-only intent beside another tab's. | `ht21.test.tsx` (2): A's write fails, storage recovers, another tab stores B: A's late answer approves nothing and B stays, the note shows; a remove that fails leaves the slot and the next Resume settles it from Finance with one create and one approval. 11 of the 12 new tests fail on `43b3c383`. |
| Finance approve version (Cursor) | BLOCKED (Common) | No change here. | `SPJ_FINANCE_APPROVE_CONTRACT=1 go test ./cmd/api -run '^TestFinanceApproveChecksVersion$' -count=1 -v` on a disposable database: it ran and failed, `approve at the reviewed version 1 after an edit to version 2: 200 {"number":"DIBRPY2627000001"}`. `approvePayment` in `backend/internal/finance/payments.go` (this branch and #140) locks the draft without comparing the supplied version. Required: 409 `stale` after the lock and before any side effect for a v1 approval of v2; then this test becomes mandatory, with a normal approval and a concurrent edit checked too. Release stays blocked until then. |

Kept: dues and withholding as in section 22 (their tests pass unchanged). Checks on this head:
vitest 862 (full run), eslint and tsc clean, `go test ./...`, DB `TestHandling*`, `TestPump*`,
`TestFinanceApprove*` (skipped without the variable), `TestBusinessModules`, `TestModules*` pass
(109 s). The HT-11 and HT-16 patches touch only the backend; their application over #140 is checked in
the final integration (Fixed Pump handoff, Round 9).
