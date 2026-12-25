# AGEING-01 · Receivable and payable ageing (handoff)

| Field | Entry |
|---|---|
| Current developer | CLAUDE-20261224-ageing01 (Claude Duet, COMMON-00 thread) since 2026-12-24T22:45:00Z. |
| Assignment | Rajan, 25 December 2026 03:09 IST, in the COMMON-00 thread: work on item 2, the COMMON-05 reports, by Claude Duet. |
| Decisions used | COMMON-05 decision 3: age from the due date. Decision 4: default buckets 1-15, 16-30, 31-45, 46-60, 61-90, 91-180, 180+ days for the whole group; buckets set while viewing are not saved and the next visit shows the default. Earlier: customer and supplier roles separate, no netting. |
| Branch → main | `duet-ageing-01` → `main`, from main `62773dd`. Independent of #81 and #82. |
| Reserved | `backend/internal/reports/ageing.go`, `due_db_test.go`, `frontend/src/components/reports/ageing.tsx` and its test, two report pages, this handoff. No migration. |
| Shared registrations | Routes `GET /reports/receivable-ageing`, `/reports/payable-ageing` and their `/export` (generated `docs/API_ROUTES.md`); reports reads `payments`, `payment_allocations` (`ownership.json`, `docs/MODULES.md`); two Reports menu entries (navigation test updated). |
| Not changed | Posting, allocation, payments, documents, stock, pricing, billing, CI, infrastructure. Reads only. |

## What it does

- Two reports, as on today: what customers owe on approved invoices and what is owed to suppliers on approved bills.
- Overdue days = today − due date (bill date when there is no due date). Zero or fewer is "Not due". 15 days is in 1-15, 16 in 16-30, 180 in 91-180, 181 in 181+.
- Buckets set on the screen (last day of each, rising from 1, at most 10 buckets, up to 3650 days) are sent with the request only. They live in the page, not the address or a setting, so the next visit shows the default. The export says when buckets were not the default.
- Money received or paid but not set against a bill is shown apart as Advance and is never taken off a bill. Customers and suppliers are separate reports.
- A party row opens its open bills, oldest due date first, with paid or credited, balance, days and bucket.
- Rights: receivable needs the sales report right, payable the purchase report right; export needs Download and is audited. Branch-limited users see their branches only (row-level security).

## Known limit

Only as on today: allocations of payments to bills have no date of their own, so an earlier as-on date cannot be rebuilt exactly. That needs dated allocations (COMMON-05 note, section 6.1) and is a later batch.

## Evidence (local, synthetic, PostgreSQL 16)

- `internal/reports`: `TestReceivableAndPayableAgeing` (bucket edges, not due, part paid, settled left out, advance, manual buckets and refusals, as-on refusal, bill-wise detail, payable separate, rights, export and audit) and the whole package.
- `internal/archcheck`, `cmd/api` route inventory.
- Frontend: `ageing.test.tsx`; vitest whole suite, typecheck, eslint.
