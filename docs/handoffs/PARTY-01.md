# PARTY-01 · Group Party identity (handoff)

| Field | Entry |
|---|---|
| Current developer | CLAUDE-20261224-party01 (Claude Duet, COMMON-00 thread) since 2026-12-24T18:26:00Z. |
| Assignment | Rajan, 24 December 2026 18:47 IST: work batch after batch. Party rules are Rajan's decisions of 21 December 2026 (COMMON-00/COMMON-01). Held locally on Rajan's word of 24 December 2026 19:48 IST: no new PR until he clears the earlier PRs. |
| Branch → main | `duet-party01` → `main`. Built on `duet-pm06` (PR #74); main `4ac8a51`, which holds the whole Product Master stack (#67, #70–#74) and B08 #68, merged in with a merge commit. Pushed on Rajan's word of 24 December 2026 23:55 IST ("push krke ready krein"). |
| Reserved | Migration `00068_party01_parties.sql`. `backend/internal/masters/parties.go`, `party01_db_test.go`, `party_check_test.go`, `frontend/src/components/masters/parties*.tsx`, `frontend/src/app/c/[companyId]/masters/parties/`, this handoff. |
| Shared registrations | New resource `master.party` (VIEW, CREATE, EDIT, APPROVE; given to nobody by default); `readiness_db_test.go` newestTables 68; `archcheck/ownership.json` tables `parties`, `party_gstins`; `lib/menu.ts` and `lib/masters.ts` master lists; menu item Masters > Parties; generated `docs/API_ROUTES.md`, `docs/MODULES.md`. |
| Not changed | customers, suppliers, documents, posting, stock, pricing, billing, CI, infrastructure. |

## Rules built

- One party per PAN in the group; the same PAN with another GSTIN is a second registration of the same party.
- PAN format checked (4th letter a holder type). A GSTIN needs the party's PAN and must carry it; state code 01 to 38 or 97; check character verified.
- An unregistered party with no PAN and no GSTIN may be created. Nothing is merged by name.
- Each registration keeps its effective date (from 1 July 2017, not after today) and, once cancelled, its cancellation date, recorded once and never rewritten (database refuses rewrites). A wrong registration is marked "entered by mistake" (inactive).
- The PAN cannot change once a registration exists.
- A separate master approver (master.party APPROVE at the group) approves; never the submitter. New party, legal name or PAN change, or any registration change sends it back for approval. Rejection needs a reason; Send again resubmits.

## Next (PARTY-02, not built)

Customer and supplier roles and each company's account; linking existing customers and suppliers by PAN and GSTIN (PAN and GSTIN match: automatic; PAN-only: after authorised confirmation; legacy GSTIN without PAN: PAN filled from the GSTIN after confirmation).

## Evidence (local, synthetic, PostgreSQL 16)

- `internal/masters`: `TestPartyIdentity`, `TestPartyGSTHistoryAndApproval`, `TestGSTINCheck`, whole package; `internal/db`, `archcheck`, `inventory`, `authz`, `cmd/api` pass; readiness upgrade to 68 pass.
- Frontend: typecheck, eslint; vitest 549/549 (4 Parties tests, navigation updated).

## Checkpoint, 24 December 2026 18:30 UTC

Main `4ac8a51` merged in, no conflicts; migration 00068 is still free on main. Local checks on this head: masters, inventory, archcheck, route inventory, readiness (upgrade to 68), frontend vitest 549/549 and typecheck. Next: CI on the pushed head, then ready for review.
