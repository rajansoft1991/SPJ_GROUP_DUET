# PARTY-02 · Customer and supplier roles of a group party (handoff)

| Field | Entry |
|---|---|
| Current developer | CLAUDE-20261224-party02 (Claude Duet, COMMON-00 thread) since 2026-12-24T18:35:00Z. |
| Assignment | Rajan, 25 December 2026 00:03 IST: "ise green hone dein tabtak aage ka kam bhi krein waise hi jaise ise apne pas reserve rakhke kiya tha". Party rules are Rajan's decisions of 21 December 2026 (COMMON-00/COMMON-01). Kept locally until Rajan says to push. |
| Branch → main | `duet-party02` → `main`. PARTY-01 #75 is merged; main `348dc68` merged in. Pushed on Rajan's word of 25 December 2026 00:45 IST ("push krein dono ... ek ke bad ek"). |
| Reserved | Migration `00069_party02_accounts.sql`. `backend/internal/masters/party_accounts.go`, `party02_db_test.go`, this handoff. |
| Shared registrations | `readiness_db_test.go` newestTables 69; `archcheck/ownership.json` write exceptions masters → customers, suppliers; generated `docs/API_ROUTES.md`, `docs/MODULES.md`; party routes in `parties.go`; Parties screen tabs in `frontend/src/components/masters/parties.tsx`, types in `lib/masters.ts`. |
| Narrow change outside masters | `sales/customers.go` and `purchase/suppliers.go`: an update refused by the new trigger answers with a field message on the GSTIN instead of an internal error. |
| Not changed | Customer and supplier rules, codes, credit days, balances, documents, posting, stock, pricing, billing, CI, infrastructure. |
| Data effects | Nullable `customers.party_id` and `suppliers.party_id`, trigger `party02_account_party`, security definer `party02_party_accounts`. No existing row changes. A link sets only `party_id`, audited on the party and the account. |

## Rules built

- A company links its own customer or supplier account to an approved, active group party, one at a time, after a person confirms. Nothing is linked by a name match: an account without a GSTIN is never offered.
- GSTIN match (the account's GSTIN is an active registration of the party): a person with Edit on that account kind in the company links it.
- PAN-only match (the GSTIN carries the party's PAN but is not one of its registrations): linking also needs master.party APPROVE at the group (Rajan: "Pehle pushti").
- The database refuses a link to another group's party, and keeps a linked account's GSTIN present and carrying the party's PAN, whoever writes it. Unlinking frees the account again.
- A party's accounts in every company of the group show its roles (customer, supplier). Only codes, names and GSTINs are shown; balances stay with each company and are never netted.

## Next (not built)

Consolidated party ledger with company-wise breakup; Company Short Code before each transaction; creating a new customer or supplier from a party; automatic link of a new account whose GSTIN is a party registration.

## Evidence (local, synthetic, PostgreSQL 16)

- `internal/masters`: `TestPartyAccounts` (review, GSTIN and PAN-only links, pending party, name-only, other company, roles across the group, group B, trigger, unlink, history) and the whole package.
- `internal/sales`, `internal/archcheck`, `internal/authz`, `internal/db`, `cmd/api` route inventory, `internal/readiness` (upgrade to 69).
- Frontend: vitest 551/551, typecheck, eslint.
