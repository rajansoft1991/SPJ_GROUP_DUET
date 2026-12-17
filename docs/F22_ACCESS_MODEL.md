# F22 · Explicit access model and conversion dry run (G1)

Status: designed, rehearsed in Go and dry-run on synthetic data. Nothing in the running API changes: `internal/authz` keeps today's rules until B05 (F24) builds enforcement, and no existing grant is rewritten. Decision G1 (roles say what; explicit company and branch scope says where; type grants only inside that scope) and G3 (an empty selection means none; All only when chosen) are applied as decided. The six levels are unchanged.

## The model

One grant is one record. Its parts are never split apart and recombined, so a grant cannot reach a company, branch or type it does not name (no cross-product).

| Part | Meaning | Rule |
|---|---|---|
| Role | What: the resources and actions | Unchanged role catalogue |
| Company | Where: exactly one company | A grant never names two companies; a group-wide grant becomes one grant per company, listed |
| Eligible branches | Where inside the company | Named branches of that company, or All chosen on purpose; empty means none; a company-level call (no branch) needs All |
| Business selection | Which types of business | Named types of that company, or All chosen on purpose; empty means none for typed work. Business work (every resource not on the model's untyped setup list) must carry its type: a call without one is refused even under All types, because All is a permission selection and never supplies a missing type (CR1b). Untyped setup work (masters, administration) needs All (fail closed, CR1) |
| Exceptions | One resource at one branch | Deny or extra actions for one resource at one branch; they never reach another resource, branch or company; a deny wins over an allow whatever the order; they may expire. An exception that names no resource only denies and is listed for review (CR1). Only a well-formed exception can allow: it names a resource and one of the grant's branches in its company; a blank, unknown or foreign branch allows nothing at evaluation and is listed for review; a blank-branch deny still applies to company-level calls (CR1b) |
| Expiry | From and to | `To` is exclusive (the first instant the grant no longer applies); `Revoked` stops it at that instant. Outside its dates the grant answers nothing |
| Approval limit | Largest amount for APPROVE | Kept with the grant; an approval above it, or without an amount, is refused (CR1) |
| Delegation | Names the delegator's grant | Never wider than that grant (company, branches, types, actions, approval limit), ends no later than it, at most 30 days unless the business owner renews (F20), never re-delegated, never to oneself. At creation an action the delegator is denied is refused; at every use the delegation answers only what the source would answer for the delegator at that moment (its denies, exceptions, expiry, revocation and limit, including ones added later); the substitute's own exceptions cannot widen it (CR1). Same boundaries as F20: from day 0 to an exclusive end on day 30, in force on day 29, gone on day 30 |
| User deny | One action in one company | Wins over every grant in that company until it expires |

Code: `backend/internal/f22access/model.go`. Unit tests `model_test.go` (5 of 5): no cross-product between same-type companies A and B and branches X and Y; empty means none and All is explicit; a branch exception stays local and expires; deny and expiry; delegation limits. CR1 tests `model_cr1_test.go` (3): exceptions bound to resource and branch with deny precedence and review list; delegation held to the source's denies, exceptions, later restrictions, approval limit, expiry and revocation; missing type context fails closed. CR1b tests `model_cr1b_test.go` (2): business work needs its type even under All, with typed and untyped-setup controls; a malformed exception (blank, unknown or foreign branch) never allows, a valid local one does, and deny wins. On 61c3039 a sales invoice CREATE at branch X with no type passed under All/All, and a blank-branch exception allowed a company-level payment approval. On d94c5ff an inventory exception allowed a payment action, a substitute viewed where the source was denied, and a type-limited grant answered a call without type context. `Model.Review` lists what needs review instead of widening.

## Conversion plan

Every existing role assignment and user override gets exactly one outcome. Nothing is converted silently.

| Today | Outcome | Proposal |
|---|---|---|
| Company grant | direct | Same company, branches All, types All (same reach). An inactive company: review |
| Branch grant | direct | That branch's company, that branch, types All (same reach; entry limits by branch mapping stay with F23). A closed branch, an inactive company or a branch that cannot be resolved: review, nothing converted |
| Group grant | direct | One grant per active company of the group, listed; inactive companies are named and left out; a company added later is not included until granted |
| Category, sub-category or type grant | review | One candidate per (company, type) on the path, each with only that type's own open mapped branches (the actual combinations, never every type with every branch). Closed branches are named and left out. Today such a grant opens every matching company whole, so a person chooses; none is converted |
| Grant that starts after the dry-run date | future | Not active on that date; its grants are shown with their start date |
| User deny override | direct | User deny in that company |
| User allow override | review | A person decides the role or branch it belongs to |
| Grant or override already ended | expired | Not converted |

`f22access.DryRun` reads the group in a READ ONLY transaction and returns the report; it cannot write. Every query checks its iteration error, and the report reconciles: inputs = lines = sum of outcomes (`Report.Reconcile`), or the dry run fails.

Identity and dates in the report:

- **Scoped IDs.** A branch is `COMPANY/BRANCH` and a type is its path `CATEGORY/SUB_CATEGORY/TYPE`, so a branch code used by two companies, or a type code repeated under two sub-categories, never collide. `Report.BranchOf` lists each open branch with its company, to build the model.
- **Role and limits.** Each proposed grant keeps its role code and the role's approval limits per resource (`role_approval_limits`, in paise); an APPROVE above the limit is refused, and a delegation may not carry a higher limit.
- **Dates.** `valid_from` and `valid_to` are dates in the business time zone (IST), and `valid_to` is the last valid day. The grant runs from 00:00 IST on `valid_from` to 00:00 IST on the day after `valid_to` (the model's exclusive end), so the last day is kept. An override's `expires_at` is an instant and stays one.

## Dry-run evidence

`TestF22ConversionDryRun` (`backend/cmd/api/f22_access_db_test.go`, 4 of 4) on a fresh disposable database. Group SYNA: companies COMA and COMB, both type GOODS_TRADER; branch X (BRX1) of COMA and branch Y (BRY1) of COMB mapped to it; BRX2 of COMA not mapped. Synthetic users only.

1. Today, through the real API, a grant at type GOODS_TRADER opens items at A/X and at B/Y (status 200 both). This is the G1 gap that B05 closes.
2. The report (below) gives each of the eight existing records one outcome: direct 4, review 3, expired 1.
3. With the candidate chosen for A/X, the model allows A/X and refuses B/Y and A/X2; the branch grant at Y stays at Y; the deny on READ holds; the ended grant answers nothing; the group grant answers in each listed company.
4. The dry run changes no row of role assignments, overrides or role permissions (fingerprint equal), and a write in its transaction mode is refused.

| Source | User | Given today at | Outcome | Proposed explicit grants |
|---|---|---|---|---|
| assignment | branch user | branch COMB/BRY1 | direct | COMB: branches COMB/BRY1, types all |
| assignment | category user | category GENERAL_TRADE | review | COMA: BRX1, GOODS_TRADER; COMB: BRY1, GOODS_TRADER (2 companies: a person picks) |
| assignment | company user | company COMA | direct | COMA: branches all, types all |
| assignment | group user | group SYNA | direct | COMA and COMB: branches all, types all (listed) |
| assignment | leaver | company COMA | expired | none (ended 2026-09-30) |
| assignment | type user | type GOODS_TRADER | review | COMA: BRX1, GOODS_TRADER; COMB: BRY1, GOODS_TRADER (2 companies: a person picks) |
| override | branch user | company COMB | review | allow outside any role (inventory.item DOWNLOAD) |
| override | company user | company COMA | direct | deny inventory.item READ in COMA |

The full report is printed in the test log (`Report.Markdown`).

### CR1 cases

`TestF22DryRunCases` (`backend/cmd/api/f22_dryrun_cases_db_test.go`, 7 of 7) on a fresh disposable database. Group SYNB: category CATONE, sub-categories SUBONE (types TRADE and FUELS) and SUBTWO (another TRADE); companies CO01 and CO02 both have a branch coded BR01; CO01 also has BR03 and a closed BR02; one type no company has. Role STORE_APPROVER (VIEW, APPROVE on inventory.item, limit 50000.00).

| Case | Expected | Before (d94c5ff) | After |
|---|---|---|---|
| Assignment at closed branch CO01/BR02 | review, named, no panic | nil-pointer panic, no report | review: "branch CO01/BR02 is closed" |
| Sub-category SUBONE | one candidate per type: TRADE at CO01/BR01, FUELS at CO01/BR03 | one grant: types FUELS, TRADE × branches "", BR01, BR03 (cross product, closed branch as empty code) | two candidates; FUELS work at BR01 refused; BR02 named as left out |
| Branch BR01 at CO01 and at CO02 | kept apart | bare code BR01 for both | CO01/BR01 and CO02/BR01 |
| TRADE under SUBTWO | its own type | bare code TRADE, same as SUBONE's | CATONE/SUBTWO/TRADE at CO02 only |
| Type no company has | review, nothing proposed | review | review |
| Assignment from 2027-02-01 (dry run 2027-01-10) | future, not active | direct | future |
| valid_to 2027-01-10 | allowed 23:30 IST on 2027-01-10, refused 00:00 IST on 2027-01-11 | direct, but To at 00:00 UTC on the last day (last day lost) | both hold; first valid day allowed |
| Role limit 50000.00 | APPROVE 40000 allowed, 60000 refused | no role or limit on the grant | role STORE_APPROVER, limit 5000000 paise; both hold |
| Reconcile | 7 inputs, 7 outcomes | no count | 7 = 7 |

## What later steps do

- F23 checks entry limits by branch mapping and separate read or report access in each scope mode.
- B05 (F24) builds the explicit grant store and enforcement, runs this dry run on the real data with Rajan's review of every review line, and converts only after his approval. No ad hoc update and no silent cleanup.
