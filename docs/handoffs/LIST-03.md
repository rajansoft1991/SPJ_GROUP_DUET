# LIST-03 · Universal Master View Lists on the group's April-March calendar (handoff)

| Field | Entry |
|---|---|
| Current developer | CLAUDE-20261225-list03 (Claude Duet, COMMON-00 thread) since 2026-12-25T07:40:00Z. |
| Assignment | Rajan, 25 December 2026 12:59 IST: "NOW DO YOUR WORK", work that needs no decision of his while the HOLD answers wait. |
| Decisions used | Rajan 22 Dec 2026 (C03-05): Universal Master lists without a company use the group's April-March calendar, Asia/Kolkata, Q1 April-June to Q4 January-March, Current Quarter by default; list filters never restrict master availability. OWNER-AA 2-A: the same calendar whether 0, 1 or many companies are chosen; list display only. Codex default DD (recorded in HANDOFF-01 5.13): master list dates are the created-at date. |
| Branch → main | `duet-list-03` → `main` (adf31b9). |
| Reserved | `backend/internal/masters/created_range.go`, `list03_db_test.go`, this handoff. No migration. |
| Shared registrations | `from` and `to` on the four master list routes (products, parties, units, and the five catalogue lists); `useListPeriod` and `GROUP_FY_START` in `period-filter.tsx`. |
| Not changed | Choice and picker routes, forms, rights, posting, stock, CI, infrastructure. |

## Rules built

- Units of measure, product groups, product sub-groups, product categories, manufacturers, packing sizes, products and parties show the period select of the voucher lists, on the group's April-March calendar (not the company's), opening on the current quarter.
- The date is the day the master was created, in India's time (20:00 UTC on 31 March counts as 1 April).
- With no dates, as every picker, form and other caller asks, nothing is limited: a master is never hidden from use by a list filter.
- A date that is not a date, or a start after the end, is refused with a field message.

## Evidence (local, synthetic, PostgreSQL 16)

- `internal/masters`: `TestMasterListsCreatedPeriod` (no dates lists all, India's day at the year boundary, last year, refusals, product groups, units, parties) and the whole package.
- `internal/archcheck`, `internal/apicontract`, `cmd/api` route inventory and F24 sweep.
- Frontend vitest 575/575 (product groups open on the current quarter, All Dates drops the dates; units and products keep their queries), typecheck, eslint.

## Note for Rajan

- Opening on the current quarter means a list first shows only masters created in this quarter; "All Dates" shows every one. This follows the 22 Dec decision; a pending approval from an earlier quarter shows under All Dates or its quarter.
