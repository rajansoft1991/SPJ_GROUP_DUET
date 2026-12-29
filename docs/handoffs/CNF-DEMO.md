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
