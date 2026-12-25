# LIST-01 · Voucher lists start at the current quarter (handoff)

| Field | Entry |
|---|---|
| Current developer | CLAUDE-20261224-list01 (Claude Duet, COMMON-00 thread) since 2026-12-24T22:20:00Z. |
| Assignment | Rajan, 25 December 2026 03:09 IST, in the COMMON-00 thread: work on item 2, the COMMON-05 reports, by Claude Duet. |
| Decisions used | COMMON-05 decision 1 ("Chaalu quarter", 22 Dec 2026): View Lists default to the current quarter, from its first day to today. Decision 6: "Current Financial Year" and "Previous Financial Year", never calendar years. Rajan's preset list: Current and Previous Month, Current and Previous Quarter, 1st to 4th Quarter, Current and Previous Financial Year, Custom Date Range, All Dates. |
| Branch → main | `duet-list-01` → `main`, from main `62773dd`. |
| Reserved | `frontend/src/lib/period.ts`, `frontend/src/components/ui/period-filter.tsx`, their tests, this handoff. No migration, no new route. |
| Shared registrations | `fiscalYearStart` on the company in `/me` and permissions (`authz.Company`, `contract.json`); ownership of the two new frontend files. |
| Not changed | Any API's filters or results, reports' own periods, master lists, posting, stock, pricing, billing, CI, infrastructure. |

## What it does

- Ten voucher View Lists show a Period choice: sales invoices, purchase bills, receipts, payments, journals, credit and debit notes, sales orders, stock documents, counter sales and counter returns.
- The list opens at the current quarter, from its first day to today, counted from the company's financial year start. Quarters 1 to 4 take a financial year (current and five before). A quarter that has not started cannot be chosen; no preset ends after today, and custom dates cannot go past today. Today is the day in India.
- The address keeps the preset's name, not its dates, so a preset is worked out again on every visit. Old addresses with only from and to open as Custom. A Reset dates button switches between the current financial year and the current quarter.
- Export uses the same dates as the screen. Returns shown for one counter sale or session are not limited by date.
- Lists only send from and to dates as before, so the API is unchanged.

## Not yet (later COMMON-05 slices)

Receivable and payable ageing by due date, the Day Book, master list presets on the group calendar, quantity and updated-by columns.

## Evidence (local)

- Frontend: `period.test.ts` (each preset, 1 April, other financial year starts, India today), `period-filter.test.tsx`; vitest whole suite, typecheck, eslint.
- Backend: `internal/authz`, `internal/apicontract`, `internal/archcheck`, `cmd/api` contract tests.
