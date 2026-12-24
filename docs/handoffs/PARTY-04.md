# PARTY-04 · One party ledger across the group (handoff)

| Field | Entry |
|---|---|
| Current developer | CLAUDE-20261224-party04 (Claude Duet, COMMON-00 thread) since 2026-12-24T19:18:00Z. |
| Assignment | Rajan, 25 December 2026 00:47 IST: "now ready krein apna next work". Rules are Rajan's decisions of 21 December 2026: consolidated ledger with company-wise breakup, Company Short Code before each transaction, no auto netting. Kept locally until Rajan says to push. |
| Branch → main | `duet-party04` → `main`. Pushed on Rajan's word of 25 December 2026 01:05 IST ("dono pr 03 & 04 bhi push kar dein"). Built on `duet-party03` (after PARTY-02 #76 and PARTY-03). |
| Reserved | `backend/internal/masters/party_ledger.go`, `TestPartyLedger` in `party03_db_test.go`, this handoff. No migration. |
| Shared registrations | Route `GET /masters/parties/{id}/ledger` in `parties.go` (generated `docs/API_ROUTES.md`); `party_balances.go` shares `partyCompanies` and `ledgerCompanies` with the ledger; Ledger window on the Parties screen. |
| Not changed | Journal posting, balances, documents, stock, pricing, billing, CI, infrastructure. Reads only. |

## Rules built

- One ledger for a party: every posted journal line of every linked customer or supplier account, in date order, each line led by its company's short code (company code), with voucher number, narration, debit and credit.
- Each company and role keeps its own opening, running and closing balance. Nothing is set off across companies.
- Period defaults to the financial year so far (April to today, IST); at most three years at a time; at most 1,000 lines per answer, with a note to choose a shorter period.
- Only companies where the user holds finance.account READ for the whole company are included; others are counted, not shown.

## Next (not built)

Creating a customer or supplier account in a company from a party; export of the party ledger.

## Evidence (local, synthetic, PostgreSQL 16)

- `internal/masters`: `TestPartyLedger` (three posted lines in two companies, company codes, running balances 1,250 receivable and 400 payable kept apart, later period opening, reversed period refused, hidden companies without the ledger right, group B) and the whole package.
- `internal/archcheck`, `cmd/api` route inventory; `TestFoundationContract` passes on a fresh test database (its per-minute login limiter can miss on a reused database).
- Frontend: vitest 553/553, typecheck, eslint.
