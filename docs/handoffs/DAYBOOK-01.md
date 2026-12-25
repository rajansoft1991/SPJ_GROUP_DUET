# DAYBOOK-01 · Day Book (handoff)

| Field | Entry |
|---|---|
| Current developer | CLAUDE-20261224-daybook01 (Claude Duet, COMMON-00 thread) since 2026-12-24T22:20:00Z. |
| Assignment | Rajan, 25 December 2026 03:09 IST: "1,2,3 pe kam krein", item 2 (COMMON-05 reports by Duet). Standing rule: every batch that needs no decision of his, each in its own PR, merged one by one on green. |
| Branch → main | `duet-daybook-01` → `main`. Built on `main` 62773dd; independent of #81, #82 and #83. |
| Reserved | `backend/internal/finance/daybook.go`, `daybook_db_test.go`, `frontend/src/components/finance/daybook.tsx` and its test, the page `finance/day-book`, this handoff. No migration. |
| Shared registrations | Routes `GET /finance/day-book` and `/finance/day-book/export` (generated `docs/API_ROUTES.md`); `finance.ts` Day Book types; menu entry under Finance; the accounting → trade-documents read gains `orders` (generated `docs/MODULES.md`). |
| Not changed | Journal posting, balances, documents, stock, pricing, billing, rights, CI, infrastructure. Reads only. |

## Rules built

- One place for every voucher posted to the books on a day or over a period, of every type, day by day with each day's debit and credit and the period total. Default period: today. At most a year at a time; at most 5,000 vouchers on screen, with a note to shorten the period.
- Drafts are left out. A cancelled voucher stays on the day it was posted and its reversal on the day it was cancelled, because both are in the books; a switch hides both.
- Each line shows number, type, party (from the journal lines), narration, branch, debit and credit, and opens the journal entry.
- COMMON-05 decision 2 (Rajan, 22 Dec 2026): quotations, sales orders and purchase orders post nothing, so they never mix with the vouchers or their totals. They show in their own section only behind the switch "Show documents that post nothing", only of the kinds the person may view, at the branches where they may view them. Approved documents only.
- Rights: the journal list's (`finance.journal` View on screen, Download for the CSV). Branch filter and working branch as in the journal list. The CSV has day totals, the period total and, with the switch, the documents section; cells are made safe and each export is audited (`finance.day_book_exported`).

## Evidence (local, synthetic, PostgreSQL 16)

- `internal/finance`: `TestDayBook` (two days with day totals, cancelled voucher and reversal on their days, drafts and other days out, hide switch, documents section with only the viewable kind, no journal right refused, reversed period, more than a year, CSV with day totals and documents, export audit) and the whole package.
- `internal/archcheck`, `internal/apicontract`, `cmd/api` route inventory and full package.
- Frontend: vitest 558/558 (Day Book: day and period totals, switch asks the server only when on, too-many note), typecheck, eslint.

## Open for later slices

- The period presets of LIST-01 (#82) can replace the two date boxes once #82 is on `main`.
- Godown transfers (GT), named in decision 2, join the documents section once that document exists.
