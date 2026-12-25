# LIST-03 · Master list dates: the Party list and financial-year labels (handoff)

| Field | Entry |
|---|---|
| Current developer | CLAUDE-20261225-list03 (Claude Duet, COMMON-00 thread) since 2026-12-25T07:40:00Z; reworked 10:20Z after #85. |
| Assignment | Rajan, 25 December 2026: work that needs no decision of his; 15:48 IST "pr 87 fix tha gap - conflict hai merge me". |
| Branch → main | `duet-list-03` → `main` (1384b03, after #85 and #86). |
| What changed after #85 | #85 (F61) already gave units, product groups and the other catalogue lists, and products, a created-date filter on the group's April-March calendar. LIST-03's own version of that was dropped in favour of #85's; only the two gaps below are left. |
| Reserved | `TestF61PartyListDates`, this handoff. No migration. |
| Not changed | Pickers and forms (they send no dates, so nothing is hidden), rights, posting, stock, CI, infrastructure. |

## Rules built

- The Party View List takes the same `from`/`to` created-date filter as the other Universal Master lists (India's day) and shows the same `ListDateFilter`.
- The two year presets read "Current Financial Year" and "Previous Financial Year", per Rajan's decision of 22 Dec 2026 ("never calendar years"); the dates they cover are unchanged (1 April to 31 March).

## Evidence (local, synthetic, PostgreSQL 16)

- `internal/masters` whole package, including `TestF61ListDates` and the new `TestF61PartyListDates`.
- `cmd/api` route inventory, `internal/archcheck`, `internal/apicontract`.
- Frontend vitest (all), typecheck, eslint.
