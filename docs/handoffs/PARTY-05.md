# PARTY-05 · Make a company's customer or supplier from a party (handoff)

| Field | Entry |
|---|---|
| Current developer | CLAUDE-20261224-party05 (Claude Duet, COMMON-00 thread) since 2026-12-24T19:36:00Z. |
| Assignment | Rajan, 25 December 2026 01:05 and 01:09 IST: keep building every batch that needs no decision of his, each in its own PR, push them and merge one by one on green. |
| Branch → main | `duet-party05` → `main`. Built on `duet-party04` (after #76 PARTY-02, #77 PARTY-03, #78 PARTY-04). |
| Reserved | `backend/internal/masters/party_new_account.go`, `TestPartyNewAccount` in `party03_db_test.go`, this handoff. No migration. |
| Shared registrations | Route `POST /masters/parties/{id}/accounts/new` (generated `docs/API_ROUTES.md`); `accountRoles` in `party_accounts.go` gains the code and insert statements; `archcheck/ownership.json` write exceptions for customers and suppliers name the insert; generated `docs/MODULES.md`; a form in the party accounts window. |
| Not changed | Sales and purchase rules for editing accounts, documents, posting, balances, stock, pricing, billing, CI, infrastructure. |

## Rules built

- A company makes its own customer or supplier from an approved, active party: the account takes the party's legal name, one active, not cancelled registration (GSTIN and state) and, for a supplier, the PAN; it is linked to the party at once and audited on the party and the account.
- The next free company code (C0001 or S0001 style) is used; credit days default to 30 (0 to 365).
- A company that already has an account of that kind with the GSTIN is told its code and asked to link it instead; nothing is made twice.
- Needs the right to add that account kind in the company (sales.customer or purchase.supplier CREATE).

## Evidence (local, synthetic, PostgreSQL 16)

- `internal/masters`: `TestPartyNewAccount` (right needed, customer made and linked with name, GSTIN, state and credit days, no second account for the GSTIN, supplier with PAN in another company, unknown registration, group B) and the whole package.
- `internal/archcheck`, `internal/sales`, `cmd/api` (fresh test database, route inventory).
- Frontend: vitest 555/555, typecheck, eslint.
