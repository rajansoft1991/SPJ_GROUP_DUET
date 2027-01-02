# Warehouse (CNF): business design for Rajan's approval

Duet, 30 Dec 2026, on Codex's assignment section 6. Warehouse (CNF) is its own installable business
module: code `cnf`, its own tables (`cnf_*`), its own migrations (`internal/cnf/migrations`), its own
install, ON/OFF, menus and rights. It shares no table with H&T or Petroleum. What is **built** in the
local draft (`duet-cnf`) is marked; what is **proposed** waits for Rajan's word where section 4 asks.
Rajan's own words (29 Dec) are the source: H&T brings the rake's goods to the godown; the warehouse
receives the vendor's stock and gets it lifted to the vendor's parties on the vendor's sale order; gate
pass (no stock change), lifting certificate (book stock out, informs the company), packing slip
(physical stock out); he tracks and closes the difference.

## 1. Workflow

| # | Step | What it records | Stock | State |
| --- | --- | --- | --- | --- |
| 1 | Inward / receipt | Principal, godown, product, MT and bags, damaged bags, source document (H&T challan, principal's transfer note), who signed | book and physical up | Built |
| 2 | Sale order (principal's DO) | Order no, party, product, qty, valid till, balance | none | Built |
| 3 | Gate pass | Against the order: truck, driver, godown, qty | none | Built |
| 4 | Lifting certificate | Against the gate pass; principal's invoice and e-way bill no | book down | Built |
| 5 | Packing slip | Against the same gate pass; loading | physical down | Built |
| 6 | Reconciliation | Gate pass by gate pass: LC done / physical pending, physical done / LC pending, with age; open the gate pass to finish the missing step | none | Built |
| 7 | Count and adjustments | Shortage, damage, excess at a godown count, with reason and approver; book adjustment only on the principal's word | physical (or book) | Built (shortage/excess); damage as its own kind proposed |
| 8 | Shift between godowns | From, to, truck, reason; waits for the receiving godown's receipt | both, between godowns | Proposed |
| 9 | Charges and billing | Fee bill to the principal (GST sales invoice through Common) | none | Built for handling fee; storage and loading charges proposed |
| 10 | Outstanding | Principal's dues on fee bills, receipts, ageing | none | Common receivables (no copy) |
| 11 | Profitability | Fees earned less the warehouse's own costs, by godown and principal | none | Proposed |

## 2. Masters

- **Built:** principals (a Common party), godowns of the branch (room in MT optional), products as the
  principal names them (unit MT, bags), fee agreements with a start date, godown staff (manager works
  every godown; a clerk only the godowns assigned).
- **Proposed:** charge kinds (storage, loading, unloading, handling, re-bagging, others) each with its
  basis and rate on the agreement; storage free days; shortage tolerance per product.

## 3. Reports

- **Built:** book and physical stock by principal, godown and product (MT and bags); difference by gate
  pass with age; sale order balances; gate pass, LC and packing slip registers; fee bills.
- **Proposed:** custody statement for the principal (opening, received, lifted, adjusted, closing, in
  transit); storage not yet billed; damage and shortage register with liability; warehouse profit.

## 4. Decisions only Rajan can make (nothing below is built until he answers)

The four demo defaults of CNF-ANALYSIS.md section 4 stay demo-only until approved:

1. **Handling fee basis.** Demo: receipt handling and dispatch handling per MT from a dated agreement;
   dispatch fee on lifting certificate quantity. Approve, or charge per bag, or on packing slip quantity?
2. **Backdating.** Demo: a voucher may be dated back to its order or gate pass date, stock checked on that
   day and every later day. Approve?
3. **Short close.** Demo: a gate pass closes short only when its LCs and packing slips are equal; the rest
   goes back to the order. Approve?
4. **Book adjustment right.** Demo: same approve right as godown count adjustments. Approve?

New points for the parts not yet built:

5. **Storage charges.** Are they billed at all? If yes: per MT per day, per MT per month, or per bag per
   month; on physical or book stock; any free days?
6. **Loading and unloading at the warehouse.** Billed to the principal as separate charges, or inside the
   handling fee? Is the labour (gang) cost booked in the warehouse's own books?
7. **Shortage and damage liability.** A shortage or damage found in custody: does the warehouse pay the
   principal (claim by debit note), and is there an allowed loss (a percentage) before it pays?
8. **H&T hand-over.** When both modules are on, should the warehouse's signed receipt in H&T create a draft
   stock receipt in Warehouse for the clerk to confirm, or does the clerk enter it, naming the H&T challan?
9. **Profitability.** Which of the warehouse's own costs count against its fees: godown rent paid, labour,
   staff, electricity? By godown, by principal, or both?
10. **Voucher codes.** Demo WR, GP, LC, PK, WA (PS and SA are Common's). Keep, or Rajan's codes?

## 5. Accounting and integration

- The goods are the principal's: no stock value and no ledger posting for them, ever.
- The warehouse's income (fee, and storage and loading if approved) posts as a GST sales invoice to the
  principal through Common's sales and ledger engines. Corrections by credit note (Common). Receipts and
  outstanding are Common's Finance and receivables.
- The warehouse's own costs (rent, labour, staff) are Common purchase bills and payments; profitability
  reads them by cost centre or godown once Rajan answers point 9.
- With H&T: no shared table. H&T ends at the warehouse's signed receipt; Warehouse starts at its stock
  receipt (point 8 decides whether one leads to the other).
- Common dependencies: C-INV-1, C-NUM-3, C-NOTE-1, C-TDS-1 (see DUET-COMMON-COMPAT.md section 3).

## 6. What happens next

When Rajan answers section 4, Duet builds those parts on `duet-cnf` and its draft PR (base `duet-d3`,
demo only, never `main`).
