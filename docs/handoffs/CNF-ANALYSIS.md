# Warehouse (CNF): business analysis and module plan

Local draft (Duet), not pushed. Synthetic data only. Rajan, 29 Dec 2026: H&T and Warehousing are two
businesses. H&T brings the rake's goods to the local warehouse or godown; there the stock is received
and the warehouse works on its own, like a C&F (Clearing and Forwarding) agent.

## 1. The CNF business, step by step

A C&F agent keeps a manufacturer's (the principal's, Rajan's "vendor") goods in its godowns and sends
them to the principal's dealers. The stock is never the agent's; the agent earns a fee for handling.

1. **Stock in.** The principal sends goods (by rake through H&T, or by its own trucks) on its stock
   transfer note or invoice. The godown counts what arrived (MT and bags, damaged bags) and signs.
   From then the goods are in the agent's custody, at a named godown.
2. **Sale order.** The principal sells to its dealer and sends the agent its sale order or delivery
   order (DO): party, product, quantity, valid till. The agent releases goods only against it.
3. **Gate pass.** The dealer's truck comes. Against the order, the agent issues a gate pass (truck,
   driver, quantity, godown) so the truck may go to the godown. A gate pass moves no stock.
4. **Lifting certificate (LC).** The godown in-charge orders the lifting and the agent issues a lifting
   certificate against the gate pass. The principal is informed that the goods went to the party; the
   principal invoices the party and its books take the stock out. This is the **book (virtual) stock**:
   the LC takes it down.
5. **Packing slip.** The goods are physically loaded on that truck against the same gate pass and a
   packing slip is made. This takes the **physical stock** of the godown down.
6. **The two stocks drift.** Often the LC is cut and the principal informed, but the goods still lie in
   the godown (no packing slip yet): book stock is lower than physical stock. Often the opposite: the
   packing slip is made and the truck loaded, but no LC yet: physical stock is lower than book stock.
7. **Reconciliation.** The agent works out, gate pass by gate pass, which ones have an LC with the
   physical lifting pending, and which have the physical lifting done with the LC pending, traces them
   and later completes the remaining step (the packing slip, or the LC).
8. **Physical checks.** A godown count finds shortages or excesses (burst bags, sweepings, theft,
   moisture). These change the physical stock only, with a reason and an approver; the principal's book
   stock moves only on its own word (a book adjustment).
9. **Agent's fee.** The agent bills the principal its handling fee, typically on stock received and on
   stock dispatched (per MT or per bag), with GST, period by period.

## 2. Rajan's way of work, matched

| Rajan's words | In the module |
| --- | --- |
| Vendor's order received | Sale order (principal's order no, party, product, qty, valid till); balance tracked |
| Gate pass, stock does not fall | Gate pass against the order; no stock change |
| Lifting certificate, company notified, company's books stock out = virtual book stock | Lifting certificate against the gate pass: book stock down; carries the principal's invoice and e-way bill numbers |
| Physical lifting by packing slip = physical stock out | Packing slip against the same gate pass: physical stock down |
| LC cut but goods still lying | Reconciliation: "LC done, physical lifting pending" |
| Packing slip made but LC not issued | Reconciliation: "Physical done, LC pending" |
| Find the difference, trace it, finish the remaining work later | Difference report by gate pass with age; each line opens the gate pass to add the missing LC or packing slip |

## 3. Rules the module keeps

- Two stocks per godown, principal and product: **book** (receipts less LCs, plus or minus book
  adjustments) and **physical** (receipts less packing slips, plus or minus physical adjustments).
  Their difference is exactly the pending LCs and packing slips plus the adjustments not matched.
- A gate pass never exceeds the order's balance; an LC or packing slip never exceeds its gate pass;
  an LC never takes book stock below zero, a packing slip never takes physical stock below zero.
- A gate pass is complete when its LCs and packing slips both reach its quantity; it can be closed short
  only when they are equal (nothing left pending), and the rest goes back to the order.
- Nothing is edited or deleted: a wrong entry is cancelled with a reason. A receipt is cancelled only
  while both stocks can bear it; a gate pass only while it has no live LC or packing slip.
- One change at a time per branch, principal and product (a transaction lock), so two trucks cannot
  both take the last of the stock.
- The agent's fee posts as a GST sales invoice to the principal through Common's sales and ledger
  engines; each receipt and LC is billed once. The goods themselves never touch the agent's stock or
  ledger (they are the principal's).
- Independent of H&T: no shared table. A receipt can name where it came from (H&T rake and challan,
  the principal's transfer note) as text.

## 4. Duet defaults (not Rajan's decisions; change on his word)

- Fee basis: receipt handling and dispatch handling a tonne, from an agreement with a start date; the
  dispatch fee is on LC quantity (what the principal recognises). Storage rent is not billed yet.
- Numbers: `<branch>/<tag>/<FY>/<n>`, a series per branch, tag and financial year: WR receipt, GP gate
  pass, LC lifting certificate, PK packing slip, WA adjustment (PS and SA are Common's POS sale and
  stock adjustment, so they are not used here).
- Stock is checked day by day: a voucher, however backdated, cannot take either stock below zero on its
  own date or any later day.
- A receipt on a document (H&T challan, transfer note) already received for the principal is refused.
- A fee bill takes every unbilled entry up to its last day, so an entry entered late into an already
  billed period goes on the next bill (the preview counts these).
- Products carry the bag weight (kg) of the principal; quantities are MT with bags beside them.

## 5. Common dependencies (Cursor's side)

- C-INV-1: the fee invoice repeats H&T's plug-in invoice helper (sales invoice insert, numbering, ledger
  post); a shared plug-in invoice helper in Common would serve both.
- C-SRC-2: no journal source of its own is needed (the goods post nothing).
- C-NUM-3: Common's voucher type registry (codes.VoucherTypes) has no WR, GP, LC, PK or WA; until it
  lists them the module keeps its tagged numbers, which codes.RewriteLegacy can convert to the
  16-character form after the cut-over.
