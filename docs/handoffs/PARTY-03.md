# PARTY-03 · New accounts join their party; balances company by company (handoff)

| Field | Entry |
|---|---|
| Current developer | CLAUDE-20261224-party03 (Claude Duet, COMMON-00 thread) since 2026-12-24T18:55:00Z. |
| Assignment | Rajan, 25 December 2026 00:22 IST: "next ready krein tab tak". Party rules are Rajan's decisions of 21 December 2026 (COMMON-00/COMMON-01). Kept locally until Rajan says to push. |
| Branch → main | `duet-party03` → `main`. Pushed on Rajan's word of 25 December 2026 01:05 IST ("dono pr 03 & 04 bhi push kar dein"). Built on `duet-party02` for migration order (after PARTY-01 #75 and PARTY-02). |
| Reserved | Migration `00070_party03_auto_link.sql`. `backend/internal/masters/party_balances.go`, `party03_db_test.go`, this handoff. |
| Shared registrations | `readiness_db_test.go` newestTables 70; `archcheck/ownership.json` reads masters → ledger-engine (journal entries and lines), sales (customers), purchase (suppliers); generated `docs/API_ROUTES.md`, `docs/MODULES.md`; `masters.Handler` holds its own permission engine; balance column in the party accounts dialog. |
| Not changed | Customer and supplier rules, journal posting, balances themselves, documents, stock, pricing, billing, CI, infrastructure. |
| Data effects | Trigger `party03_auto_link` on new customers and suppliers only. No existing row changes. |

## Rules built

- A new customer or supplier joins its group party by itself when its GSTIN is an active, not cancelled registration of an approved, active party of the same group (Rajan: "Pan & GSTIN Dono Match Kar Jaye To Auto group party"). Existing accounts stay manual (PARTY-02). A PAN-only match, a pending party or another group is never linked by itself. Nothing is linked by name.
- A party's balances show each linked account's posted balance (debit minus credit of posted journal lines) in its own company, side by side. Receivable and payable are never set off ("no auto netting").
- A company's balance is shown only to a user holding finance.account READ for that whole company; other companies are counted, not shown. The permission set is checked per company and cached at most 30 seconds.

## Next (not built)

Company Short Code before each transaction; creating a customer or supplier from a party; a party ledger with entry lines (not only balances).

## Evidence (local, synthetic, PostgreSQL 16)

- `internal/masters`: `TestPartyAutoLinkAndBalances` (auto link only by registration, PAN-only, pending party and group B not linked; 1,000 receivable and 400 payable shown apart; hidden companies without the ledger right; group B) and the whole package (PARTY-02 test now creates its legacy accounts before the party is approved).
- `internal/sales`, `internal/finance`, `internal/archcheck`, `internal/db`, `internal/readiness` (upgrade to 70), `cmd/api` with the route inventory.
- Frontend: vitest 552/552, typecheck, eslint.
