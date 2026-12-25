# F23 · Scope modes: entry rules, read and report boundaries, rollout plan

Batch B04 · decisions G2, G3, G4, G5, G6, G6a and G6b (docs/ARCHITECTURE.md Section G).
Status: tested on synthetic data in both modes. **No live setting was changed.** The live default
stays `OPERATIONAL_SCOPE=off`; switching it is a later decision for Rajan (B05 or after).

## What the setting does

`OPERATIONAL_SCOPE` is read once at server start. `off` (default) keeps today's behaviour.
`enforce` turns on the operational scope rule for the covered business entries: sales invoices,
purchase bills, orders, notes and receipts (the packages that call `opscope`). Masters, setup,
journals, payments, bank work and every read or report are not covered.

## Mode-by-mode matrix (evidence: `TestF23ScopeModes`)

Synthetic company COMS: types RETAIL_GOODS (primary) and BULK_GOODS. Branch UNM1 has no
mapping, HO01 is an admin-only head office with no mapping, ONE1 is mapped to BULK_GOODS only,
TWO1 to both. Each row is a real sales invoice request through the API.

| Case | `off` (today) | `enforce` |
|---|---|---|
| Unmapped branch, no type | 201, primary RETAIL_GOODS used silently | 422 `branch_not_ready` |
| Unmapped branch, type given | 201 | 422 `branch_not_ready` |
| Admin-only head office, no type | 201, primary used | 422 `branch_not_ready` |
| Branch mapped to BULK_GOODS only, no type | 201, **primary RETAIL_GOODS** (not mapped there) | 201 BULK_GOODS (the one mapped type) |
| Branch mapped to BULK_GOODS only, type RETAIL_GOODS | 201 | 422 `type_not_at_branch` |
| Branch mapped to both, no type | 201, primary used | 422 `validation` on `businessTypeId` (choose a type) |
| Branch mapped to both, type BULK_GOODS | 201 | 201 |
| UNM1 after an administrator maps BULK_GOODS | n/a | 201 BULK_GOODS |
| Setup with empty mapping (company master, branch mapping) | allowed | allowed |
| Read grant (invoice VIEW/READ, sales report VIEW): list and report | 200 | 200 |
| Read grant tries to write | 403 | 403 |
| Right from a type grant only (G1) | 201 (today's reach) | 403 `access_review` |
| Common expense journal at unmapped HO01 (G6a) | allowed | 201 |
| Company common bank and ONE1 branch bank, side by side (G6b) | allowed | 201 for both journals |

Every refused request in `enforce` left no invoice and used no document number
(`sales_invoices` count and `number_series` unchanged, checked after each refusal). Since CR1
every cell asserts its exact status and error code; the earlier `422 *` wildcard is gone.

## CR1 additions (Codex Final Correction Round 1, item 7)

Same test, subtests 7 to 13, both modes. A refused action is checked against `state`: every
invoice with its status and number, the number series, journal entries and lines, and stock
moves. No product change was needed for these cases: they passed on the CR1 code as written, so
the gap was evidence, not behaviour.

| Case | `off` (today) | `enforce` | Subtest |
|---|---|---|---|
| Positive control: approver with a company grant approves drafts at TWO1 (BULK_GOODS) and ONE1 | 200 | 200, a number each; 2 journal entries and stock moves added | 7 |
| Draft made at TWO1 as BULK_GOODS, then an administrator maps TWO1 to RETAIL_GOODS only, then approve | 200 (the mapping is not rechecked) | 422 `type_not_at_branch`; draft stays draft with no number; `state` unchanged | 8, 13 |
| Closed branch that is still mapped | 422 `validation` (`branchId`) | 422 `validation` (`branchId`); nothing written | 9, 13 |
| Type the company does not have | 422 `validation` (`businessTypeId`) | 422 `validation`; nothing written | 9, 13 |
| Administrator maps a type the company does not have | 422 `validation` (`typeIds`), mapping unchanged | same | 9 |
| Put a mapped type in the recycle bin | refused by the database at commit (`invalid_link`); type and mapping unchanged | same (database rule, both modes) | 9 |
| Company with no head office (COMN, branch NHO1 mapped to RETAIL_GOODS) | 201 | 201 RETAIL_GOODS | 10 |
| Report-only users (company reader, ONE1 branch reader) try to enter or approve | 403 `forbidden`; `state` unchanged | 403 `forbidden`; `state` unchanged | 11, 13 |
| Sales report, company reader | documents and total equal every posted invoice of the day | same | 12, 13 |
| Sales report, reader whose grant is ONE1 only | only ONE1 rows; documents and total equal ONE1's posted invoices | same | 12, 13 |
| Sales report by type after TWO1 was remapped | invoices posted at TWO1 as BULK_GOODS stay under BULK_GOODS | same | 12, 13 |

Reports are narrowed by the reader's grant (row-level security on the branches the grant
covers), not by the operational scope rule (G4: reporting is separate). A 200 is not taken as
proof: the test compares rows, document counts and totals with the posted invoices themselves.

**Explicit All.** There is no "All" option in branch mapping today: a branch runs exactly the
types mapped to it, and an empty mapping means none (G3). B04 adds none. The explicit way to make
every type eligible at a branch is to map each one (TWO1 in the matrix). "All" for grants is
explicit at the company or group level (company grant: subtests 3, 7); the F22 model's
explicit-All rule is in `backend/internal/f22access/model_test.go` ("empty means none and All is
explicit"). An "All types" mapping flag, if wanted, is a later product decision.

**Not covered here.** Purchase bills, orders, notes and receipts use the same `opscope` calls
(`opscope.Check` at approval), but this test drives sales invoices only; the per-package unit tests
are in `backend/internal/opscope`. No live flag was changed; B05 enforcement is not started.

## Proof against the guide

All references are to `TestF23ScopeModes` in `backend/cmd/api/f23_scope_db_test.go`.

| Proof required | Result |
|---|---|
| Empty mapping permits setup but no covered business action when enforced | Subtest 3: customer added and branch mapped while empty; every entry at UNM1/HO01 refused with 422 `branch_not_ready` until the mapping is set |
| No silent Primary substitution there | Subtest 3: with `enforce`, no request without a type got the primary: one mapped type is used, two need a choice (422 `validation`), none is refused |
| A separate read grant cannot write | Subtests 1, 4, 11, 13: 403 in both modes, `state` unchanged; reports return the reader's rows and totals (subtest 12, 13) |
| Approval rechecks the rule | Subtest 8 (enforce refuses after remapping), subtest 7 (positive control), subtest 13 (off) |
| Impact of both settings | Matrix above, plus the read-only impact report below |
| Safe rollout plan | Below |
| No live flag change | The test sets the mode only inside its own process and resets it on exit |

## Impact report (read only)

`scripts/operational-scope-review.sql` runs inside a transaction that ends in ROLLBACK. On the
synthetic data it listed, before enforcing:

- A1 branches with nothing mapped: HO01, UNM1.
- B1 grants at category, sub-category or type level: the type-only user (needs review, see F22).
- C1 drafts that would be refused on approval: 5 invoices made in `off` mode (unmapped branch,
  or a type not mapped at the branch). Issued entries (C2) are never changed by the rule.

The test checks that the report lists these and changes no row.

## Safe rollout plan

1. Run the impact report on a copy of live data. Read only.
2. Fix setup through the screens: map each branch's lines of business (G2, G3), leave an
   admin-only HO unmapped where that is intended, review B1 grants with the F22 dry-run report,
   and correct or delete C1 drafts. No bulk update, no script that rewrites data.
3. Run the report again until A1 shows only intended admin-only branches and C1 is empty.
4. Staging: start with `OPERATIONAL_SCOPE=enforce` on a restored copy; run the regression suite
   and `TestF23ScopeModes`.
5. Live switch only on Rajan's word, at a quiet time, by restart with the setting.
6. Monitoring for the first days: count 422 `branch_not_ready`, `type_not_at_branch`,
   `validation` on businessTypeId, and 403 `access_review` in the request log, per branch and user.
7. Abort and rollback: restart with `OPERATIONAL_SCOPE=off`. The rule stores nothing, so no data
   change is needed and nothing is lost; refused entries were never written.

## Gaps and later steps

- G5 detail still undecided: whether Retail and Wholesale of the same business may share one
  branch. Today a branch mapped to two types takes both once a type is chosen.
- G6a allocation of a Company Common journal to branches is built (`00075`). A supplier bill
  still takes the Primary Type while `OPERATIONAL_SCOPE` is off.
- G6b bank owner (Company or one Branch) and the operator list are built (`00074`). An empty
  operator list keeps the earlier payment right.
- Type-only grants are refused for entries when enforced but still open reads (G1 gap, F22,
  enforcement in B05).
