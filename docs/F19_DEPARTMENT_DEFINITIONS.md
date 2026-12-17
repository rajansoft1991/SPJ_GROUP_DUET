# F19 · Shared definitions and local assignments

Status: design with an executable rehearsal. Nothing here changes live data, a migration or access. It builds on the F18 glossary ([F18_DEPARTMENTS_GLOSSARY.md](F18_DEPARTMENTS_GLOSSARY.md), owner gate 1) and Rajan's owner policy of 2026-12-17 ([B04_OWNER_POLICY.md](B04_OWNER_POLICY.md)). If gate 1 changes the glossary, this design follows it. Synthetic data only.

## Decision: what is shared and what is local

| Item | Shared definition or local record | Owner | Stable id | Status | Validity | History |
|---|---|---|---|---|---|---|
| Department | Shared: one row per group | Group administration (data steward) | uuid, never reused; code fixed after creation | active or inactive; never deleted | not dated; a definition is current until made inactive | every name and status change in `definition_history` |
| Designation | Shared: one row per group, general or limited to one department | Group administration | uuid; code and its department fixed after creation | active or inactive; never deleted | not dated | as for Department |
| Department membership and placement (`employee_assignments`) | Local: per employment | The employer company's HR, for its own employments | uuid | open or ended | `valid_from` and `valid_to` | the row itself: never rewritten, only an open row may be ended, once |
| Reporting line | Local: per employment | The employer company's HR | uuid | open or ended | dated | as for assignments |
| Old free text on employees (`department`, `designation`) | Kept as it is | Nobody changes it | the employee row | unchanged | unchanged | `legacy_text_review` lists it for a person to decide |

An employees row stays one employment with one employer company, as payroll already works. A shared-service placement is an additional assignment in another company of the same group.

## Rules (enforced in the database in the rehearsal)

1. A definition's id, group and code never change; a designation's department never changes. A new meaning gets a new definition.
2. Definitions are never deleted; they are made inactive. An inactive definition keeps every old reference and takes no new assignment.
3. A department-specific designation can only be used in its own department.
4. Nothing links across groups: a department, designation, company, branch or reporting manager from another group is refused.
5. A branch on an assignment must belong to the assignment's company.
6. An employment has one primary department at a time; additional departments and placements may overlap.
7. An assignment falls inside its employment's dates. A transfer ends the old assignment and employment on a date and starts a new employment; the old rows keep their company, branch and department, so earlier work stays attributed where it was done.
8. Reporting: one primary manager at a time, optional functional managers, no line to oneself and no circle.
9. Old free text is matched against active definitions by code or name, trimmed and case-insensitively, and listed: one match is only a suggestion, several matches are ambiguous, none is no match. Every row starts in review; nothing is applied and no employee row is rewritten.
10. No access code reads departments, designations, assignments or reporting lines. They grant no access or financial authority (F18 rule 5).

## Rehearsal

| Part | Where | Why it is rehearsal only |
|---|---|---|
| Schema and rules | `backend/internal/f19rehearsal` (`Schema`, `Apply`, `Review`) | `Apply` and `Review` refuse any database that fails the test-database rules (`internal/testdb`). No migration, start-up step, `-release` step or API route calls them. |
| Evidence | `backend/cmd/api/f19_rehearsal_db_test.go` (`TestF19Rehearsal`) | The test makes a fresh database `f19_rehearsal_test_<random>`, releases the current schema into it, adds the rehearsed schema and drops the database at the end. |

The synthetic world: group SYNG with Alpha Traders (ALP1, admin-only head office HO01, branch DLT1) and Beta Fuels (BET1, branch RNC1, no head office), and a second group SYNH.

| Proof asked by the guide | Shown by |
|---|---|
| Rename | Accounts renamed to "Accounts and Finance": same id, its three assignments unchanged, one history row; changing the code or deleting is refused |
| Inactive reference | STORE_YARD made inactive: a new assignment is refused, an existing one stays; three status history rows |
| Ambiguous old text | "Store" matches department STORE by code and STORE_YARD by name: listed as ambiguous with no suggestion; "sales " is one match after trimming; all rows stay in review; employee rows unchanged by fingerprint; a second review adds nothing |
| Department-specific designation | Store Keeper (Stores only) refused in Sales, accepted in Stores; moving it to another department refused |
| Transfer with history | E003 in Sales at Alpha DLT1 until 2027-03-31, then a new employment at Beta RNC1: October 2026 attributes to Alpha and May 2027 to Beta; the ended row cannot be changed or deleted |
| Reject cross-group links | department, company, designation, reporting manager from group SYNH refused; a branch of another company refused; a designation limited to another group's department refused |
| Unconfirmed mappings stay in review, no bulk rewrite | as under ambiguous old text |
| Also | same Accounts label in two firms is one definition and two teams; a shared-service placement; one primary at a time; reporting circles refused; the access code reads none of these tables; the rehearsal refuses a database that is not a disposable test database |

## Later build (not in B04)

Real migrations, screens and the review screen come in a later batch after review, with Rajan's go-ahead. Until then today's free-text fields and screens are unchanged.
