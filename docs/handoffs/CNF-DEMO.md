# Warehouse (CNF) demo (local draft, not pushed)

Branch `duet-cnf` (from `duet-d3`, the Petroleum demo; H&T is not on it: the two businesses share no
code or table). Synthetic data only. Package `internal/cnf` 0.1.0, its own schema (version table
`plugin_cnf_db_version`, migration 00001). The analysis, the module rules and the Cursor handoff
(C-NUM-3) are in CNF-ANALYSIS.md.

**The four business defaults are demo only, pending Rajan's approval** (CNF-ANALYSIS.md section 4):
fee a tonne received and dispatched (dispatch on lifting certificates, no rent); backdating to the order
or gate pass date with stock checked from that date; short close only when LC = packing slip; book
adjustments under the same approve right. The masters and billing screens show the same note. **WR, GP,
LC, PK and WA are demo voucher codes.**

## 1. Run it

```
petrodemo -env .env.petrodemo reset            # empty demo database
api -env .env.petrodemo -release               # Common + demo seed
petrodemo -env .env.petrodemo cnfstage         # company SPJW, branch WHR1, in-charge and gate clerk
# as admin@spj.local: install Warehouse (CNF), run api -release again, switch it on for the
# C&F agent business type, for SPJW and at WHR1
petrodemo -env .env.petrodemo cnfplay          # the scripted walkthrough below
```

Users (demo password): `wh.incharge@spj.local` (all warehouse rights, works every godown),
`wh.gate@spj.local` (orders and gate passes, assigned to godown G1 only).

## 2. Scripted walkthrough (cnfplay)

| Step | What | Result |
| --- | --- | --- |
| 1 | Masters: principal SFL, godowns G1 (gate clerk assigned) and G2, urea, DAP, MOP, 3 dealers, fee Rs 35/MT received and Rs 55/MT dispatched | |
| 2 | Receipts: urea 450 MT and DAP 300 MT (H&T rakes, challans as text), MOP 100 MT (transfer note) | book = physical |
| 3 | 3 sale orders; the gate clerk issues 4 gate passes at G1 | no stock moves; no certificate and no gate pass at G2 for the clerk |
| 4 | GP/1 and GP/4 complete; GP/2 LC only; GP/3 packing slip only | reconciliation: GP/2 physical pending 30 MT, GP/3 LC pending 40 MT |
| 5 | Limits | LC past the gate pass and gate pass past the order refused |
| 6 | Godown count: MOP 0.5 MT short, 10 burst bags | physical 99.5 against book 100 |
| 7 | Fee bill | WHR1SI2627000001, Rs 40,622 (850 MT x 35 + 85 MT x 55, GST 18%) |

## 3. Browser walkthrough: receipt to dispatch, billing and stock reconciliation

After `cnfplay`, open the app: company SPJ Warehouse (demo), branch WHR1. The figures are what the
screens should show; every date is today.

**A. Receipt (as wh.incharge@spj.local)**
1. Business operations > Warehouse Stock > Stock receipts, principal SFL. Godown G2, product MOP 50 kg,
   20 MT, 400 bags, came from "H&T rake 9 (synthetic)", document no CH-90, signed by your name. Save:
   receipt WHR1/WR/2627/4.
2. Save it again with document no ch-90: refused, "already saved".
3. Warehouse reports > Warehouse stock: G2 MOP book 120 MT / 2,400 bags, physical 119.5 MT / 2,390 bags.

**B. Order and gate pass (as wh.gate@spj.local)**
4. Business operations shows only C&F Dispatch. Principal's sale orders: principal SFL, order SO-SYN-201,
   party Synthetic Krishi Kendra, product MOP, 15 MT, 300 bags. Save and open the order.
5. Issue a gate pass: the godown list offers only G1, because the clerk is assigned there. Sign out.

**C. Dispatch (as wh.incharge@spj.local)**
6. Open order SO-SYN-201, issue a gate pass at G2, truck JH02SY9001, 15 MT, 300 bags. The stock does not change.
7. On the gate pass, issue a lifting certificate for 10 MT, 200 bags, principal's invoice SFL-INV-9.
   The red note says 10 MT is out of the book stock but still in the godown.
8. Warehouse reports > Book vs physical: the gate pass shows "Physical lifting", 10 MT, 0 days.
9. On the gate pass, make the packing slip for 10 MT, 200 bags, loaded by "Synthetic gang". The note goes.
10. Close short, reason "Truck full". The order shows gate passes 10 MT and a balance of 5 MT: the unused
    5 MT went back to the order.
11. Warehouse stock: G2 MOP book 110 MT / 2,200 bags, physical 109.5 MT / 2,190 bags. Each stock went
    down once, by 10 MT.

**D. Billing**
12. C&F Billing > Handling fee bills, principal SFL, today to today: receipt 20 MT at 35 = 700, dispatch
    10 MT at 55 = 550. Post: invoice WHR1SI2627000002, Rs 1,475.
13. Post again: refused, nothing left to bill. Stock receipts: WHR1/WR/2627/4 shows Billed, with no Cancel.

**E. Reconciliation of the earlier trucks**
14. Book vs physical: GP/2 (physical pending 30 MT) and GP/3 (LC pending 40 MT) from the script.
15. Open GP/2 and make its packing slip for 30 MT; open GP/3 and issue its lifting certificate for 40 MT.
16. Book vs physical lists no gate pass; urea book = physical, and MOP's -0.5 MT shows as a count
    adjustment only. GP/3's new certificate waits for the next fee bill.

## 4. Proof

- `go test ./cmd/api/ -run TestCNF` (both pass):
  - TestCNFWarehouse: the whole flow, both drifts, sums, short close, fully lifted and reopened order,
    count adjustment, two trucks racing for the last stock, fee bill, late entry, backdated certificate
    before the goods arrived, bags within the gate pass, one receipt per challan, no H&T link.
  - TestCNFFocused (Rajan's batch, 29 Dec): backdated receipt, partial dispatch with MT and bags per
    godown and product, LC and packing slip taking each stock once, short close returning 15 MT to the
    order, a receipt cancel refused while a backdated certificate holds it, bags refused when received
    without bags; two bill requests at once (one bill, Rs 8,850), a late receipt charged once on the next
    bill at the fee of its own date (Rs 3,540, later entries at the new fee), bill 1 unchanged, nothing
    left unbilled, a billed receipt not cancellable, a cancelled challan received again; a gate clerk and
    a stock clerk seeing, choosing and entering only godown 1, and nothing once taken off it.
- `frontend/src/lib/menu-cnf.test.ts`: menus with and without the module, and for a gate clerk.
- Common-only build: no Warehouse route, screen or menu entry.

## 5. Warehouse Sale Order and its child screens (Rajan's acceptance list, 29 Dec)

Package 0.2.0, migration 00002 (local, not pushed). Menu: Business operations > **Warehousing Sale Order** >
Sale Order Records, Gate Pass, Lift Certificate, Delivery Challan, Reconciliation. Records is the entry
point; each child opens Records ("Select a sale order below to open its …") and then the chosen order with
the child open. Packing slips and loading stay where they were (C&F Dispatch > Gate passes and packing slips).

- **Records:** Warehousing Details with New Sale Order at the right; Export (the filtered set, CSV), Reset,
  Show 10/25/50/100/All Records/Custom No. (1 to 500), Search; sortable columns in the reference order; the
  range and pages. Product shows "Multiple" for an order of several products; Quantity (A. Unit) is the MT total.
- **Receiving form:** Sale Order Reference No. (system, `SOR` + 8 digits), Principal (kept: CNF orders are a
  principal's, see below), Warehouse (godowns the user works), Order Received No. (preview, given on save,
  `<branch>/WO/<FY>/<n>`), Received Date, Type Of Order (Manual Release default, Recon No; Delivery or Stock
  Transfer, Recon Yes; a hand-set Recon is kept unless the user agrees to reset it), Order No./Date (blank on a
  new order, not after the received date), Com. Invoice No./Date (together or neither), consignee lookup with a
  saved name and address snapshot, Attach Order Copy (PDF, 100 KB, checked on the server; the saved copy stays
  until a new one replaces it). Order Receive / Close; on a saved order Clear / Update Order. Principal,
  warehouse and consignee lock once a gate pass is issued, and the received date stays on or before it.
- **Sale Order Products:** Product (principal's, with its bag), Batch No. (date, defaults to the received date),
  Warehouse (default the order's), Qty (Unit) in whole bags or MT, Qty (A. Unit) in MT; a line cannot go below
  what its gate passes hold, change product or warehouse once used, or be removed after a gate pass.
- **Gate Pass:** GP Number (the principal's, unique among live gate passes; the system number WHR1/GP/… stays),
  GP Date (not before the order was received), Product (order line with what is left), Qty with its Max, Qty
  (A. Unit), Remarks; Issue Charge and GP Info open once a valid line (and quantity) is chosen. Editable while
  nothing was lifted, packed or dispatched on it (its own quantity given back); after that only the number,
  remarks, transport and charge. Cancel as before. Totals: Release Order Total / Issued / Remaining.
- **Issue Charge:** Issue Mode from the warehouse's Cash and Credit ledgers (Warehouse masters, godown issue
  ledgers), Issue Date, GP Quantity, GP Rate (gate pass issue rate of the product at the godown on that date,
  Warehouse masters), Amount = quantity × rate, Total = amount + mail + e-way − discount (discount not above
  the charge). Recorded on the gate pass only: nothing posts; the handling fee bill is unchanged.
- **Lift Certificate:** pending gate pass (what is left), LC No., LC Date, product from the gate pass, Qty, LC
  Info (starts from the gate pass's transport), Remarks. A saved certificate's number, remarks and transport may
  change; its quantity and date took the book stock out, so a wrong one is cancelled and entered again.
- **Delivery Challan (new, `WD` system number):** pending gate pass with what is ready, DC No., DC Date, Qty,
  DC Info, Remarks, Warehousing Party (the order's, read only), Consignee and Consignor (each its own lookup:
  Warehouse Party first, FO Area, State, District, Block narrowing each other). It moves no stock and stays
  within what was both lifted and loaded on its gate pass; a lift certificate or packing slip it stands on
  cannot be cancelled until it is.
- **Reconciliation:** the six fields, Save & Close (refused if the order was saved since it was opened) and
  Close; balances by product (ordered, gate passes, LC, packing slip, DC, left); close short as before (only with
  no open gate pass).
- **Transport (GP, LC, DC Info):** Warehouse Transport (Warehouse (CNF)'s own transporter and truck masters,
  truck from the master or typed) or Self Party Transport (name and typed truck); mobiles 10 digits from 6 to 9,
  truck like JH01AB1234; only the active truck input is saved; each line keeps its own snapshot.
- **Repeated requests:** a create sent again with the same request key (double press, retry) gives the first
  answer; GP, LC and DC numbers are unique among live papers.

**Kept from the approved CNF rules (differences from the reference):** the principal stays on the order (the
reference header has none); bags are whole numbers; the gate pass and delivery challan move no stock, the lift
certificate takes the book stock and the packing slip the physical stock, as before; the system voucher
numbers stay beside the principal's GP, LC and DC numbers; H&T's transporter master is not read (Warehouse
(CNF) shares no table with H&T), so it keeps its own; stock is not batch-wise (the batch date is on the line).

**Not built / still open:** posting of the issue charge receipt (kept as a record); a searchable truck picker
(a list); batch-wise stock; a party's Company Code beyond the master code; no "All" party type is stored.

Proof (29 Dec): `go test ./cmd/api -run TestCNFSaleOrder` (types, numbers, copy, lines, charge, transport,
LC, DC caps, parties, repeated requests, header locks, reconciliation stamp, a viewer refused); TestCNFWarehouse
and TestCNFFocused unchanged; `frontend/src/components/cnf/sale-order.test.tsx` (9) and the menu test; the
demo walkthrough on the API (27 checks) and an upgrade from 46995861 with old orders (4 checks). A browser
walkthrough could not run in the build environment (no browser; the cloud browser does not open localhost).
