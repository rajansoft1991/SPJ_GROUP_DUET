# Group 07 proposals

Proposals only. Measured on main `20e7faafa35d9c5c7198d0f63e4061a7f825512f` with disposable PostgreSQL 17 and synthetic data. No product, stock-policy, pricing, index, snapshot or schema change is made here.

## 07.1 Negative stock in Sales and POS

HOLD-RAJAN. CUR-001 and DUET-008 stay on hold. This group does not add a stock check, a permission, a ban, or a Product setting.

## 07.2 Consumed receipt cancellation and residual value

HIGH RISK, held for stock policy. DUET-004 and DUET-040 stay separate from any sales setting.

On this baseline, company SPJT, weighted average, branch PUNE:

1. A synthetic goods receipt of 1 NOS at ₹600.00 left quantity `1.000` and value `600.00`.
2. A posted sale of that unit left quantity `0.000` and value `0.00`.
3. Cancelling the consumed bill returned 204. The bill became `cancelled`. Stock then held quantity `-1.000` and value `-600.00`.
4. Cancelling the later sale returned 204 and left quantity `0.000` and value `0.00`.

`backend/internal/purchase/bills.go` cancels a posted bill and sends the goods back out. `backend/internal/stock/cost.go` reverses a document at the values first written. Negative quantity did not, in step 4, imply a zero value by itself: step 3 kept both quantity and value negative, and step 4 returned both to zero.

Duet reported TestPR03 ending with zero quantity and minus ₹600. That exact ending was not reproduced by this consumed-bill sequence. The two sequences are separate.

Replay on current main `f2dafdc551f8d645a9bc3904adc99505e2e15cde`, disposable PostgreSQL 17: original `TestPR03_OrdersReceiptsNotesAndDashboard` passed. A separate stock trace of that same order, on branch PUNE, recorded:

| Step | Quantity | Value |
|---|---|---|
| Sale of 4 | `-4.000` | `-2400.00` |
| Credit-note return of 1 | `+1.000` | `+600.00` |
| Goods receipt of 4 | `+4.000` | `+2400.00` |
| Bill made from that receipt | no second stock move | value stayed `600.00` |
| Price debit note | `0.000` | `-600.00` |
| Final stock | `1.000` | `0.00` |

This trace ends at quantity `1.000` and ₹0.00. It is not the consumed-bill cancel, and it is not the reported ending of zero quantity and minus ₹600. The consumed-bill steps above used a goods receipt, then a bill made from that receipt. A direct bill was not used in that cancel sequence.

The consumed-bill cancel is still an open stock-policy risk. No reversal, valuation, account mapping or negative-balance change is proposed for implementation until Rajan decides.

## 07.3 Product pricing and related controls

HOLD. DUET-009 and DUET-048 stay held. No price floor, discount default, rate precision, HSN, unit assignment, party GSTIN rule or Product control is changed.

## 07.4 Architecture backlog

Separate owner decisions are still required before any of these: G7 company-owned location conversion, department and responsibility, business modules, common and branch banking, expense allocation, and group master or Party design. The universal group definition, company-specific terms, historical integrity and financial-year independence stay. Product and Party implementation stay held. No conversion was run.

## 07.5 Report latency

Measured on synthetic SPJT data. Opening stock value before the goods-volume steps was ₹1,053,950.00. After a receipt of 3,000 NOS at ₹6.00 and 2,000 sales of 1 NOS, the item held quantity `1000.000` and value `6000.00`. Company stock value and the inventory movement report both read ₹1,059,950.00.

| Load | Sales report median | Inventory movement median | Ageing median | Dashboard median |
|---|---|---|---|---|
| Seed, 0 invoices, 30 stock moves | 5.0 ms | 3.3 ms | 3.6 ms | 16.4 ms |
| 5,000 posted service invoices | 24.6 ms | 2.4 ms | 3.0 ms | 55.7 ms |
| 7,000 posted invoices and 2,035 stock moves | 46.2 ms | 7.7 ms | 6.9 ms | 86.9 ms |

The 5,000 service invoices totalled ₹590,000.00, matching the posted invoice sum. At 5,000 rows the posted-invoice date filter used a sequential scan in 2.403 ms. The existing sales index is `(company_id, branch_id, invoice_date DESC)`.

The earlier measurement records the loads and the medians. It does not record the sample count behind each median, the exact report query text, or a fresh `EXPLAIN` from this correction. Those benchmark inputs stay incomplete. The times were not remeasured here.

These times are from one local API and one disposable database. They are not a production capacity result. No index, snapshot or database restructuring is recommended from this measurement alone. A later index proposal needs a larger representative volume, the actual report SQL, and a check that opening balances still reconcile.

## 07.6 Future opportunities

Record only. Shared form components, print consistency, a Hindi interface, keyboard use and mobile layout stay future work.

Remote branches that look like cleanup candidates, and that this group does not delete: merged `batch/b01-foundation` through `batch/b05-foundation`, older `docs/*`, `drill/f03-a`, `drill/f03-b`, and finished `feature/*` branches. `batch/b06-foundation`, `cursor`, `cursor-g02` through `cursor-g06`, `infra/production-ci-cd`, `duet` and `main` stay. No branch or history is deleted.
