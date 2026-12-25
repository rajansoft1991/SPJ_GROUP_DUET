# Group 07 proposals

Proposals only. Measured on main `20e7faafa35d9c5c7198d0f63e4061a7f825512f` with disposable PostgreSQL 17 and synthetic data. No product, stock-policy, pricing, index, snapshot or schema change is made here.

## 07.1 Negative stock in Sales and POS

HOLD-RAJAN. CUR-001 and DUET-008 stay on hold. This group does not add a stock check, a permission, a ban, or a Product setting.

On 25 December 2026 Rajan recorded D2: negative stock is blocked by default; an admin may allow it by branch and Type of Business; where the block applies, a user with the override right may post anyway and the override is recorded; goods below zero use the last known cost; a purchase-bill cancel that would take already sold goods below zero is refused and corrected by debit note. Runtime follows that decision. This file remains the earlier proposal record.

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

The consumed-bill cancel was an open stock-policy risk on that baseline. D2 now refuses a purchase-bill cancel that would take already sold goods below zero; the correction is a debit note.

## 07.3 Product pricing and related controls

HOLD. DUET-009 and DUET-048 stay held. No price floor, discount default, rate precision, HSN, unit assignment, party GSTIN rule or Product control is changed.

## 07.4 Architecture backlog

Separate owner decisions are still required before any of these: G7 company-owned location conversion, department and responsibility, business modules, common and branch banking, expense allocation, and group master or Party design. The universal group definition, company-specific terms, historical integrity and financial-year independence stay. Product and Party implementation stay held. No conversion was run.

## 07.5 Report latency

The earlier table is kept as history. Its sample count, warm-up count, request filters and query plans were not recorded. Those earlier medians are not reused below.

| Earlier load, main `20e7faa` | Sales report median | Inventory movement median | Ageing median | Dashboard median |
|---|---|---|---|---|
| Seed, 0 invoices, 30 stock moves | 5.0 ms | 3.3 ms | 3.6 ms | 16.4 ms |
| 5,000 posted service invoices | 24.6 ms | 2.4 ms | 3.0 ms | 55.7 ms |
| 7,000 posted invoices and 2,035 stock moves | 46.2 ms | 7.7 ms | 6.9 ms | 86.9 ms |

A new synthetic run was made on this branch `d8f80550fcddc491e250801b7fa19bb6968389a6`. Schema on that build ends at migration 53. Current main `d90b096cd6a618b9bd9cd28fad1dc67111f6a28c` was read and was not imported. No runtime, schema, index, stock policy, product or pricing file was changed.

Environment: Linux x86_64, 4 CPUs, Go 1.27.4, PostgreSQL 17.12 in Docker `audit-pg17` on `127.0.0.1:55432`, database `g07_r21p`, API on `127.0.0.1:18093`. `SEED_DEMO=true` loaded the synthetic demo. The API process set `MFA_FOR_ADMINS=false` so the demo super admin could call the reports. That setting was local to this process. Company SPJT, branch PUNE, weighted average. Signed in as `admin@spj.local`.

Each measured request used 3 warm-ups and 21 samples. The median is the middle wall-clock time of those 21 HTTP calls, including reading the response. Filters:

- Sales: `GET /api/v1/c/{company}/reports/sales?from=2026-04-01&to=2026-12-22`. Default `groupBy` is customer.
- Movement: `GET /api/v1/c/{company}/reports/inventory?from=2026-04-01&to=2026-12-22&view=movement`.
- Ageing: `GET /api/v1/c/{company}/reports/inventory?view=ageing&asOf=2026-12-22`.
- Dashboard: `GET /api/v1/c/{company}/dashboard`, no query filter. The dashboard uses its own month window.

Loads, in order, all on SPJT:

1. Demo seed. 0 posted invoices. 18 SPJT stock moves. The whole demo database held 30 stock moves.
2. 5,000 posted service invoices. Item `G07SVC`, HSN `998314`, quantity 1, rate ₹100.00, GST 18%, date 2026-12-22, branch PUNE. Customer `G07C1`, state 27.
3. Then one posted purchase bill of 3,000 NOS at ₹6.00 for goods item `G07GDS`, HSN `7306`, and 2,000 posted sales of 1 NOS at ₹6.00. After that, SPJT held 7,000 posted invoices and 2,019 stock moves. The whole database held 2,031 stock moves.

| Load | Sales report median | Inventory movement median | Ageing median | Dashboard median |
|---|---|---|---|---|
| Seed, 0 invoices, 18 SPJT stock moves | 2.5 ms | 2.4 ms | 2.5 ms | 11.4 ms |
| 5,000 posted service invoices | 22.1 ms | 2.7 ms | 2.8 ms | 28.5 ms |
| 7,000 posted invoices and 2,019 SPJT stock moves | 36.4 ms | 7.3 ms | 54.2 ms | 86.6 ms |

The 5,000 service invoices made sales-report documents 5,000, taxable ₹500,000.00 and total ₹590,000.00. After the goods steps the sales report read 7,000 documents and total ₹604,000.00. The extra ₹14,000.00 is 2,000 goods invoices at ₹6.00 plus 18% GST.

Before the goods steps, stock value and the movement report both read ₹1,053,950.00. After them, item `G07GDS` read opening `0`, inward `3000.000`, outward `2000.000`, closing `1000.000` and value `6000.00`. Opening plus inward minus outward equals closing. Company stock value, the movement report and the ageing report all read ₹1,059,950.00.

Query references, from this branch:

- Sales summary: `backend/internal/reports/summary.go` `docsCTE` and `sumSQL`, grouped by customer.
- Movement: `backend/internal/reports/inventory.go` `loadMovement`.
- Ageing: the same file, `loadAgeing`, both queries.
- Dashboard sales block: `backend/internal/reports/dashboard.go`. The dashboard also runs other blocks. Only the sales block was planned.

Plain `EXPLAIN`, as role `erp_app` with `app.company_ids` set to SPJT, after the 7,000-invoice load:

- Sales invoices: sequential scan on `sales_invoices`. Credit notes used `notes_company_id_kind_branch_id_note_date_idx`. The existing sales index `sales_invoices_company_id_branch_id_invoice_date_idx` is `(company_id, branch_id, invoice_date DESC)`. This plan did not use it.
- Movement: `stock_moves_company_id_branch_id_move_date_idx`, then a merge with `items`. The reversal check used `stock_moves_doc_type_doc_id_idx`.
- Ageing on-hand query and the later receipt query both used `stock_moves_company_id_branch_id_move_date_idx`. The receipt query also used `stock_moves_doc_type_doc_id_idx`.
- Dashboard sales block: sequential scan on `sales_invoices` for 2026-07-01 through 2026-12-22.

These times are from one local API and one disposable database. They are not a production capacity result. No index is recommended from this measurement. The earlier 2.403 ms sequential-scan figure was not remeasured.

## 07.6 Future opportunities

Record only. Shared form components, print consistency, a Hindi interface, keyboard use and mobile layout stay future work.

Remote branches that look like cleanup candidates, and that this group does not delete: merged `batch/b01-foundation` through `batch/b05-foundation`, older `docs/*`, `drill/f03-a`, `drill/f03-b`, and finished `feature/*` branches. `batch/b06-foundation`, `cursor`, `cursor-g02` through `cursor-g06`, `infra/production-ci-cd`, `duet` and `main` stay. No branch or history is deleted.
