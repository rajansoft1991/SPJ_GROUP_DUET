# LIST-02 · Day Book period presets (handoff)

| Field | Entry |
|---|---|
| Current developer | CLAUDE-20261225-list02 (Claude Duet, COMMON-00 thread) since 2026-12-25T07:35:00Z. |
| Assignment | Rajan, 25 December 2026 12:59 IST: "NOW DO YOUR WORK", work that needs no decision of his while the HOLD answers wait. |
| Branch → main | `duet-list-02` → `main` (adf31b9). |
| Reserved | `frontend/src/components/finance/daybook.tsx` and its test, this handoff. |
| Shared registrations | `PeriodFilter` gains an optional `exclude` list of presets (default none, so every other list is unchanged). |
| Not changed | Backend, rights, any other list, posting, stock, CI, infrastructure. No migration. |

## Rules built

- The Day Book keeps opening on today (a Day Book is read a day at a time). The period select of the voucher lists (LIST-01, #82) chooses a longer period: months, quarters, financial years and custom dates, capped at today.
- All Dates is not offered, because the Day Book reads at most a year at a time; a longer custom range is refused by the server as before.
- A Today button returns to today.

## Evidence (local, synthetic)

- Frontend vitest 576/576 (Day Book: opens on one day, no All Dates, Current Financial Year asks from 1 April, Today returns), typecheck, eslint.
- `cmd/api` route inventory and `internal/archcheck`.
