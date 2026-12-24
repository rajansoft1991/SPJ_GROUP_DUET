# PARTY-06 · Party ledger as a CSV file (handoff)

| Field | Entry |
|---|---|
| Current developer | CLAUDE-20261224-party06 (Claude Duet, COMMON-00 thread) since 2026-12-24T19:45:00Z. |
| Assignment | Rajan, 25 December 2026 01:09 IST: build every batch that needs no decision of his, each in its own PR, push, merge one by one on green. |
| Branch → main | `duet-party06` → `main`. Built on `duet-party05` (after #76, #77, #78, #79). |
| Reserved | `backend/internal/masters/party_ledger_export.go`, `TestPartyLedgerExport` in `party03_db_test.go`, this handoff. No migration. |
| Shared registrations | Route `GET /masters/parties/{id}/ledger/export` (generated `docs/API_ROUTES.md`); `party_ledger.go` reading moved into `readPartyLedger` for screen and file; `ledgerCompanies` takes a download flag; Download CSV button in the Ledger window. |
| Not changed | Journal posting, balances, documents, stock, pricing, billing, CI, infrastructure. Reads only. |

## Rules built

- The party ledger as CSV: account summary (company, role, account, opening, debit, credit, closing) and every line (date, company code, role, account, voucher, type, narration, debit, credit, running balance of that company's account). Nothing netted.
- Only companies where the user holds finance.account READ and DOWNLOAD for the whole company; others are named as a count in the file. No such company: refused.
- Same period rules as the screen; at most 20,000 lines per file, with a note to export a shorter period.
- Cells that could start a formula are made safe (`tax.SafeCell`); the file is not cached; each export is audited on the party (`master.party_ledger_exported`).

## Evidence (local, synthetic, PostgreSQL 16)

- `internal/masters`: `TestPartyLedgerExport` (no download right refused, file with company codes, accounts and lines, audit, reversed period) and the whole package.
- `internal/archcheck`, `cmd/api` route inventory and full package on a fresh test database.
- Frontend: vitest 555/555, typecheck, eslint.
