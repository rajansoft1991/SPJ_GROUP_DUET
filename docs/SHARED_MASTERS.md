# Shared masters (F17)

F17 proves, on the existing Units of Measure master (MR-PRD-02, migration `00039_units_of_measure.sql`), that one definition is shared inside an authorised group across companies, financial years and branches, and stays apart from another group. Nothing new was built: no new catalogue, no MASTER-03 and no specialist work. The only code change is a test and a test helper.

## What a shared definition is

| Part | Where it lives | Who may change it |
|---|---|---|
| Definition: code, name, order, active, version | `units_of_measure`, one row per group and code. The table has no company, branch, location or year column; its only keys are `id` and `(group_id, code)` | A user holding `master.uom` CREATE or EDIT through a role granted at the group itself (`atGroup` in `backend/internal/masters/masters.go`), or a super admin |
| Usage: an item names the unit by its code; documents use the item | `items.unit`, `stock_doc_lines.item_id` (company rows, row policy `company_isolation`) | Anyone with the item or document right in that company or branch; no master right is needed or given |
| Local operational settings: sale price, GST rate, reorder level, branch reorder levels, document numbers | `items`, `item_branch_levels`, `number_series` (company and branch rows) | The company's own item and document rights; they never touch the definition |

A company, branch or financial year is never part of the definition's identity. A financial year exists only on documents (`stock_docs.doc_no`, `number_series.fiscal_year`), a branch only on documents and branch settings.

## Evidence

`TestUnitSharedAcrossCompaniesYearsAndBranch` in `backend/internal/masters/masters_shared_db_test.go`, executed on PostgreSQL (16 locally, 17 in CI step "Master database tests (MASTER-02, F17)", which must report it as passed). Synthetic data only: groups A and B, companies A1 and A2 in group A, B1 in group B.

1. Identity: `units_of_measure` has no company, branch, location, fiscal or year column; its unique keys are exactly `id` and `(group_id, code)`, with no other unique index.
2. A group editor defines BRL "Barrels" once, working in A1. One row exists, in group A.
3. Users with only item rights in A1 and A2 each save an item with unit BRL. Neither can open the unit master (403).
4. Stock adjustments in A1 and A2, dated 20 and 25 March 2026 (financial year 2025-26) and 10 April and 2 May 2026 (2026-27), are approved. Each posted document's item resolves to the same BRL row; numbers carry 2526 and 2627.
5. Branch NB is opened in A1 after BRL was defined, and a user is granted only at NB. That user's item form offers BRL, an adjustment at NB is approved, and the unit master stays closed to them (403). The BRL row is byte-for-byte unchanged after all use: same id, name, active, version and updated time, and no copy.
6. Editing is a separate right: the item user, the stock user, the company-level editor, the branch user and a group viewer each get 403 on renaming BRL, and nothing changes.
7. Group B does not see BRL in its list (no code, no id in the answer), gets 404 on changing it or reading its history, cannot reach it through A1 or with A1's branch as its working branch, and gets 422 when an item in B1 uses BRL. Group B then defines its own BRL: a separate row with its own id and name; group A's row is unchanged.
8. Each company's master screen shows only its own use: A1 sees 2 items on BRL, A2 sees 1, B1 sees 1 on its own BRL. A2's answer does not contain A1's item name or id, and B1's does not contain group A's id.
9. A1 changes its item's price and its reorder level at NB: saved for A1 only; A2's item is identical before and after, A2 has no branch levels, and A1 cannot set a level at A2's branch (422). The definition is unchanged.
10. The group editor renames BRL once (from A2): version goes up by one, the same row serves A1, A2 and NB with the new name, and group B's BRL keeps its own name.

Mutation proof on an isolated copy ([f17-mutation.txt](evidence/b03/f17-mutation.txt)), each with a fresh database: 8 of 8 mutations fail the test, the restored copy passes.

| Mutation | Failing check |
|---|---|
| A company column added to the unit table | 1, column check |
| A wider unique key (a third column) | 1, unique index check |
| Using a unit updates its row | 5, definition unchanged after use |
| A company grant counted as a group grant | 6, company editor renamed it (200) |
| An item right opens the master | 3, item user opened the master (200) |
| The master screen reads every company of the group | 8, A1 sees 3 items |
| An item accepts another group's code | 7, group B used BRL (201) |
| A branch level accepted at another company's branch | 9, accepted (204) |

## Old and new expectations

No behaviour changed. The test adds expectations that were true but unproven: definition identity without company, branch or year; one row across two years and a later branch; branch-only users use without editing; per-company counts on a shared master; local settings isolated per company. The world helper in `masters_db_test.go` now keeps its permission engine so a test that opens a branch can clear cached permissions, as the admin screens do when a branch is opened.

## Limits

- Units of Measure is the only shared master proven. Other masters (MASTER-03 onwards) are not built in B03.
- Sales, purchase and other document lines store the unit as text copied from the item; F17 proves stock documents through the item. Those modules' own unit checks belong to their batches.
- B03 recorded locations as group-shared. G7-01 later made each location company-owned (`00071`). The B03 test still opens each branch at a location of its own.
- Desktop and mobile screens were not checked in a real browser for F17; no screen changed.
