# Organisation integrity (F16)

Rule (docs/ARCHITECTURE.md, Rajan, 2026-12-14): every company has exactly one Primary Business
Type, its types come from its own group, and a company may be created before its branches. The six
levels stay as they are: Group of Companies → Business Category → Business Sub-Category → Type of
Business → Company → Branch / Location.

## What was checked before F16

| Place | What it did | Gap |
|---|---|---|
| `admin.checkTypes` (create company, save types) | at least one type, no duplicates, each in the group and not deleted, primary among them | ran outside the write transaction: a type deleted in between was not seen |
| `admin.writeTypes` | delete the others, clear the primary, upsert | two edits at once could fail halfway on the index (500) |
| `admin.deleteNode` | refuses a node with children, roles or companies using it | count outside the transaction: a company could link the type while it was deleted |
| Index `one_primary_type` (00002) | at most one primary per company | zero primaries allowed |
| Trigger `company_business_types_same_group` (00002) | a linked type's category is in the company's group | only when a link is written; moving or deleting the chain later was not checked |
| `seed.Setup`, `seed.Demo` | company and types in one transaction | none |

## What F16 adds

- Migration `00044_primary_business_type.sql` (new; no applied migration edited). Function
  `company_primary_problem(company)` returns `no_primary`, `invalid_primary`, `invalid_link` or
  NULL. Valid means the type, its sub-category and category are not deleted and the category is in
  the company's group. Five constraint triggers, `DEFERRABLE INITIALLY DEFERRED`, run it at commit
  for every company a transaction touches: on links, on a company's insert, status or group, and on
  deleting or moving a type, sub-category or category. A failing transaction is rolled back whole
  with constraint `company_primary_business_type`. The check locks the company and the linked
  chains (`FOR SHARE`), so two transactions cannot each pass on their own snapshot.
- The admin handlers map that error to field-level answers and never pick a primary themselves:
  create company and save types give 422 `primaryTypeId` (no or deleted primary) or `typeIds` (a
  deleted or out-of-group linked type); close or reopen gives 422 `status`; deleting a category,
  sub-category or type gives 409 `in_use`. `writeTypes` locks the company row, so concurrent edits
  run one after another. `deleteNode` locks the companies that use the node first, in the same
  order as the commit check.
- Hierarchy chain (Correction Round 1, PR #42): the commit check above is company-based, so it
  says nothing about categories, sub-categories and types that no company uses yet. Those are
  kept valid by row locks inside the request's own transaction, with no new migration:
  creating a sub-category or type takes `FOR SHARE` on its live parent chain (sub-category and
  category) and is refused with 422 `parentId` if the parent was deleted meanwhile; deleting a
  node takes `FOR NO KEY UPDATE` on it (404 if already deleted) and only then counts its live children,
  companies and uses (409 `in_use`); restoring a sub-category or type from the Recycle Bin takes
  the same `FOR SHARE` on its parent chain and is refused with 409 `cannot_restore` if the parent
  is deleted. `FOR SHARE` and `FOR NO KEY UPDATE` conflict, so a create and a delete of its parent run
  one after the other and the second one sees what the first committed. Deletes stay soft, so
  history is kept either way. The delete's lock is the non-key strength a soft delete needs, so an
  open company edit that only links the node (a key-share lock) does not block it; that case is
  still caught by the commit check above.
- Read-only preflight: `api -org-check` (and `admin.PrimaryTypeProblems`) lists every company that
  breaks the rule, one JSON line each, inside a read-only transaction; exit status 1 when any is
  listed. Existing rows are never changed or cleaned by the migration or the check; a company that
  was already broken stays broken until an administrator saves its types.

## Old and new expectations

| Case | Before F16 | After F16 |
|---|---|---|
| Company created with no branch and valid types | 201 | 201 (unchanged) |
| Company row written without a primary (SQL, any status) | committed | refused at commit, nothing written |
| Last primary removed or flag cleared (SQL) | committed | refused at commit |
| Primary replaced in steps inside one transaction | committed | committed (check at commit) |
| Type, sub-category or category deleted or moved while a company uses it (SQL, or a race with the API) | committed, company left with an invalid type | refused at commit; the API answers 422 or 409 with the field |
| Sub-category or type created while its unassigned parent is deleted (API race, either order) | both committed, active child under a deleted parent | one after the other: create first gives 201 and the delete 409 `in_use`; delete first gives 204 and the create 422 `parentId` |
| Type restored from the Recycle Bin while its sub-category is deleted (API race) | both committed | delete 204, restore 409 `cannot_restore` |
| Two edits of one company's types at once | one could fail with 500 on the index | both 204, one after another, one primary |
| Close or reopen a company whose types are broken | allowed | 422 `status` until its types are saved |
| Already broken company, unrelated edit | unchanged | unchanged; nothing chosen; listed by the preflight |

Test fixtures that wrote a company row alone now add its primary type in the same transaction
(`insertCompany` in `cmd/api`, `internal/admin` and `internal/masters` test files). Their
assertions are unchanged.

## Evidence

`TestPrimaryBusinessType` (cmd/api) creates its own database on the disposable test server: API
creation with no branch and four refused inputs; atomic replacement keeping the old link's
history; replacement in steps; 13 refused breaks with nothing written (last primary, cleared flag,
all types, second primary, other group's type, company moved, primary or linked type deleted,
sub-category or category deleted, type or category moved to another group); API delete of a used
type 409, unused 204; closing keeps types; a type deleted while an API edit is in flight (both
orders) gives 422 with the field and no other change; 8 concurrent API edits all 204 with one
primary; a pre-existing break kept through unrelated edits, listed by the read-only preflight
(state unchanged), close refused, fixed only by an explicit save. CI step "Primary type of business
integrity on PostgreSQL 17 (F16, must not skip)". Mutation proof (11 of 11 fail, restored copy
passes): company insert unchecked, checks not deferred, non-primary links unchecked, deleted
sub-category ignored, group not compared, type deletion unchecked, no locks, no field mapping,
status change unchecked, preflight finds nothing, edits not serialised.

`TestHierarchyNodeRaces` (cmd/api, own database) races, through the real API, a create of a
child against a delete of its unassigned parent for category/sub-category and sub-category/type,
in both orders, plus a type restore against its sub-category delete. A third connection holds a
SHARE lock on `audit_log`, which both requests write last inside their transaction, so the first
request is started, held there with its locks, the second is started and seen waiting, and only
then is the gate released. Each run must end with no active child under a deleted parent, the
parent row kept, and one audit entry for the change that committed. On the code before the fix
all 5 runs commit an invalid chain (`docs/evidence/b03/cr1-f16-race-red.txt`); after it all 5 pass,
3 repeated runs (`cr1-f16-race-green.txt`). Same CI step, required by name.

Limits: the check runs at commit, so a bulk script that breaks and fixes rows in one transaction
passes as long as it ends valid. Branch-level type mapping (`branch_business_types`) is unchanged.
