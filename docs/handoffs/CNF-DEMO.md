# Warehouse (CNF) demo (local draft, not pushed)

Branch `duet-cnf` (from `duet-d3`, the Petroleum demo; H&T is not on it: the two businesses share no
code or table). Synthetic data only. Package `internal/cnf` 0.1.0, its own schema (version table
`plugin_cnf_db_version`, migration 00001). The analysis is in CNF-ANALYSIS.md.

## 1. Run it

```
petrodemo -env .env.petrodemo reset            # empty demo database
api -env .env.petrodemo -release               # Common + demo seed
petrodemo -env .env.petrodemo cnfstage         # company SPJW, branch WHR1, in-charge and gate clerk
# as admin@spj.local: install Warehouse (CNF), run api -release again, switch it on for the
# C&F agent business type, for SPJW and at WHR1
petrodemo -env .env.petrodemo cnfplay          # the walkthrough below
```

Users (demo password): `wh.incharge@spj.local` (all warehouse rights), `wh.gate@spj.local` (orders and
gate passes only).

## 2. What the walkthrough does

| Step | What | Result |
| --- | --- | --- |
| 1 | Masters: principal SFL (bills to its customer ledger), godowns G1 and G2, urea, DAP, MOP, 3 dealers, fee Rs 35/MT received and Rs 55/MT dispatched | |
| 2 | Receipts: urea 450 MT and DAP 300 MT (from H&T rakes, challans as text), MOP 100 MT (principal's transfer note) | book = physical |
| 3 | 3 sale orders; the gate clerk issues 4 gate passes | no stock moves; the clerk cannot cut a lifting certificate |
| 4 | GP/1 and GP/4 complete (LC + packing slip); GP/2 LC only; GP/3 packing slip only | reconciliation: GP/2 physical pending 30 MT, GP/3 LC pending 40 MT |
| 5 | Limits | LC past the gate pass and gate pass past the order refused |
| 6 | Godown count: MOP 0.5 MT short, 10 burst bags | physical 99.5 against book 100 |
| 7 | Fee bill for the period | WHR1SI2627000001, Rs 40,622 (850 MT x 35 + 85 MT x 55, GST 18%) |

## 3. Screens (Business operations)

- Warehouse Stock: Stock receipts, Stock adjustments
- C&F Dispatch: Principal's sale orders (order page issues gate passes), Gate passes (gate pass page
  issues lifting certificates and packing slips, shows which one is pending, prints)
- C&F Billing: Handling fee bills (preview, then post)
- Warehouse reports: Book vs physical, Warehouse stock (as on a day), Warehouse vouchers
- Setup: Warehouse masters

## 4. Browser check

1. Sign in as wh.incharge@spj.local, company SPJ Warehouse (demo), branch WHR1.
2. Warehouse reports > Book vs physical: GP/2 "Physical lifting" 30 MT and GP/3 "Lifting certificate" 40 MT.
3. Open GP/2: make the packing slip for 30 MT; it turns Complete. Open GP/3: issue the lifting
   certificate for 40 MT; it turns Complete, order SO-SYN-102 closes as fully lifted.
4. Book vs physical is now empty of gate passes; urea book = physical, MOP shows the -0.5 count.
5. C&F Billing: the new certificates of GP/3 wait for the next bill.
6. Sign in as wh.gate@spj.local: only C&F Dispatch shows; no receipts, adjustments or masters editing.

## 5. Proof

- `go test ./cmd/api/ -run TestCNFWarehouse`: receipt, orders, gate passes, both drifts, reconciliation
  sums, short close, fully lifted and reopened order, count adjustment, receipt cancel refused once
  used, two trucks racing for the last 10 MT (one wins), stock limits on both sides, fee bill
  (Rs 9,100 + GST = Rs 10,738), each entry billed once, a late entry taken by the next bill, a
  backdated certificate refused before the goods arrived, bags within the gate pass, the same challan
  not received twice, no change to the company's own stock, no
  table linked to H&T, the register.
- `frontend/src/lib/menu-cnf.test.ts`: menus with and without the module, and for a gate clerk.
- Common-only build: no Warehouse route, screen or menu entry.

## 6. Duet defaults to confirm (not Rajan's decisions)

1. Fee basis: receipt and dispatch a tonne; dispatch on lifting certificates. Storage rent not billed.
2. Vouchers may be backdated to their order or gate pass date; the stock is checked on that date and every later day.
3. A gate pass closes short only when LC = packing slip; the rest returns to the order.
4. Book adjustments (the principal's correction) need the same approve right as count adjustments.
