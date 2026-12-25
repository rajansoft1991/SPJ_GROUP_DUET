# G7 company-owned locations: rehearsal (F15)

Later G7-01 built company-owned locations (`00071`). This file stays the B03 rehearsal record and is not the current location rule.

SPJ_GROUP_DUET, batch B03. This rehearses the design Rajan approved on 2026-12-17
([G7_LOCATIONS_DESIGN.md](G7_LOCATIONS_DESIGN.md): Option A, codes unique per company with closed
codes reserved, historical exceptions listed for review). **It is a rehearsal only. No live
conversion is authorised and none is possible from this code.**

## What is rehearsal-only

| Part | Where | Rehearsal-only because |
|---|---|---|
| Conversion and reversal | `backend/internal/g7rehearsal` (`Preflight`, `Convert`, `Reverse`, `Review`) | `Convert` and `Reverse` refuse any database that fails the test-database rules (`internal/testdb`: name contains "test" as a word, server on this machine). No API route, no start-up step, no `-release` step and no migration calls them. |
| Schema | added inside the conversion's own transaction, removed by the reversal | No migration was added and none was edited. An unconverted database has exactly today's schema. |
| Synthetic data | `backend/cmd/api/g7_rehearsal_db_test.go` (`TestG7Rehearsal`) | The test creates a fresh database `g7_rehearsal_test_<random>` on the disposable test server, fills it with the design's synthetic example, and drops it at the end. |
| Application screens | unchanged | Location screens still follow today's group-shared rules (for example a new location code is still refused if any company of the group uses it). Changing them, and a real migration, is a later build after review. |

## What the conversion does (one transaction per group)

1. Locks the group and its companies; a second run on a converted group changes nothing.
2. Preflight: stops with nothing changed on an ambiguous record (a branch whose code, name or address
   differs from its location; a deleted location that branches still use; a branch at another group's
   location). These are reported, never guessed or fixed.
3. Adds `locations.company_id`, `original_location_id`, `retired_at`, replaces the group-wide code index
   with one unique per company (closed branches keep their location row, so their codes stay reserved),
   and five bookkeeping tables (`g7_conversions`, `g7_splits`, `g7_branch_moves`, `g7_owned`, `g7_review`).
4. A location used by one company becomes that company's (same id). A shared location gets one new row
   per company copying today's code, name and address; that company's branches are repointed; the old
   row is kept and marked retired. A location with no branch stays unassigned and goes on the review list.
5. Reconciles per company before commit: branch count, open branches, active head office, a fingerprint
   of every branch row apart from `location_id`, and the count and fingerprint of the company's rows in
   every table that refers to a branch (30 today). Any difference, or a branch not at an open location
   of its own company, rolls everything back.
6. Writes audit entries (`g7.location_split` per split location, `g7.conversion`).

The reversal repoints branches to their original locations, removes the new rows, reopens the
originals, removes the bookkeeping and, when no converted group is left, the added schema, restoring
the original index. It is refused, with nothing changed, once a company's copy was edited, a moved
branch was moved again, another branch joined a copy, or a location was added after the conversion.

## Evidence (`TestG7Rehearsal`, PostgreSQL 16 locally, PostgreSQL 17 in CI)

| Check | Result |
|---|---|
| Today's model, through the real API | Editing Beta Fuels' Ranchi address also changed Alpha Traders' (the bug G7 removes). |
| Preflight (read-only) | 6 locations, 7 branches, 3 owned by one company, 2 shared, 1 unlinked, 0 blocking; database unchanged. |
| Ambiguous records | A drifted branch name and a deleted location in use stop the conversion; nothing changed. |
| Interruption | An error after the schema step, after the split and after reconciliation, and the database connection ended just before commit: each time schema and every table equal the start. A retry then succeeds. |
| Reconciliation | A document number changed inside the conversion is caught and rolled back. |
| Conversion | 10 location rows (6 original, 4 new): 7 company-owned, 2 retired, 1 unassigned. 7 branches, ids unchanged; 4 repointed. Per company: branches, open, head office, branch types, number series and grants equal before and after. Unchanged: every reference to a branch, every business table, the second group, the ambiguous group, earlier audit. |
| Review list | Daltonganj and Ranchi (shared, split: check each company's address), Hazaribagh (unlinked). |
| Second run | Already converted; nothing added or changed. |
| Reversal | Schema and every table equal the start (only the rehearsal's own audit entries are added); a second reversal is refused. |
| Partial reversal | Two groups converted, one reversed: it is back to its start, the other stays converted; reversing both restores the whole database. A branch moved after the conversion blocks the reversal. |
| Independent edits, real API | Beta changed its Ranchi code (RNC to RNB), name, address and GSTIN; Alpha's Ranchi, at the same address, unchanged. Alpha changed its Daltonganj code, name and address and closed it; Beta's Daltonganj unchanged and still open. Alpha renamed its Palamu fertilizer location; its Palamu head office at the same address unchanged. Beta reopened its closed Daltonganj by an explicit edit. |
| Access | A branch grant at Beta's Ranchi opens only that branch; the same user is refused at Alpha (403). A later grant at Alpha opens only that Alpha branch; Beta access unchanged. |
| Codes | Beta cannot reuse its closed code GYA, Alpha cannot reuse its own RNC, Beta may use Alpha's PLM (database rule after conversion). |
| Reversal after edits | Refused, naming the edited copies (RNB, DTA); nothing changed. |
| Head office | One active head office each for Alpha and Beta before and after; no branch promoted. |

Mutation check (each change made to a copy of the rehearsal code; the test must fail): reversal restores
a different index; split moves every company's branches to one copy; reversal leaves originals
retired; ambiguous records not stopped; moved-branch check removed; edited-copy check removed;
reconciliation disabled; per-company code rule weakened; second run not detected; reversal keeps the
schema. 10 of 10 fail; the restored copy passes.

## Limits

- Synthetic data only, on a disposable database. No real data, backup or account was used.
- The 00035 merge overwrote some addresses before this design; the rehearsal keeps today's address on
  each copy and lists it for review. It cannot recover older addresses.
- Application rule changes (per-company code check in the screens, company-scoped location screens,
  hiding retired rows) are not part of F15 and are not claimed.
