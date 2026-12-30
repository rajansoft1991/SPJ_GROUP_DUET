# Geography apply summary handoff

| Field | Entry |
|---|---|
| Assignment, ID, original branch → main, PR and permitted paths | Record the isolated geography rehearsal, split apply skip counts, focused tests, and a profiled apply check. Branch `cursor-geography-apply-summary-9bfb` from main `19cb186ca98f61d30cb64c83b87978b1741fc400` (the remote branch `cursor` blocks the `cursor/` prefix). Masters, geography screen, CI and docs. |
| Reserved files, schema objects, migration numbers, API routes and named registrations | No migration. Existing routes `/masters/geography/imports`. `skippedConflict` stays. New fields `skippedConflicts` and `skippedReview`. |
| Peer branch and head checked, overlap decision, upstream owner and next safe integration point | #132 merged. This branch starts from that main. |
| Queue state, prerequisites, waiting reason, next independent item | Draft for Rajan. UAT sign-off stays open. |
| Current developer, session and start time (the PR line controls writes) | Cursor, 29 December 2026 |
| Previous contributors to this candidate, including earlier sessions | None on this branch. |
| Review requested by Rajan, if any: none, the writer, or the named reviewer | none |
| On a review handover, previous reviewer → successor, reviewed SHA and PR evidence link | |
| Completed checks, open findings and next unchecked item for the successor | See checks. |
| Cloud session, assigned branch → main and starting main full SHA | `19cb186ca98f61d30cb64c83b87978b1741fc400` |
| Priority, prerequisite evidence, previous batch merge SHA and green main CI | Main is the #132 merge. Post-merge checks on that SHA passed. |
| Active writer for this PR, last safe checkpoint and any stopped session | Cursor |
| Other open drafts, overlapping files or migrations, integration order and isolation checks | Live ERP, scope flags and Duet demos are untouched. |
| Next correction, reviewed SHA, evidence and delivery status to avoid duplicate requests | |
| Last verified main SHA included, combined test results and remaining conflicts | `19cb186ca98f61d30cb64c83b87978b1741fc400` |
| Previous pushed full SHA (after a takeover, the starting SHA; `none` before the first push) | `c7749ef426844f91ee4f47647da1bafeb2e2d7ff` |
| Per ID or group, status, proof, CI result and residual risks including any accepted deferral | Isolated rehearsal recorded. Apply skip counts split. UAT items T03, T12, T14, T24, T56, T40, T63 and sign-off stay open. |
| Current ID and exact next action | Draft PR open for Rajan. UAT sign-off stays open. |
| Owner decisions received (date and where) and decisions still needed | 29 December 2026: record the isolated rehearsal, split the skip counts, keep UAT open, leave live ERP untouched. |
| Checks run and the SHA each ran on; checks pending, failed or skipped | Local: `TestSplitAppliedCounts`, `TestGeo01IndiaGeography`, `TestGeo01ApplyReviewRows`, `TestGeo01ApplyTimeConflict`, `TestGeo01RepeatAddsNothing`, frontend `geography-applied` tests and typecheck. CI on `c7749ef` failed Backend: `lib/geography-applied.ts` and its test had no owning module. |
| Blockers, unpushed work and anything unknown | None. |
| Data effects, recovery and rollback | Tests use synthetic databases only. No live import. Older stored summaries keep `skippedConflict`; reading them fills the two new counts. |

## Isolated rehearsal reused

Real ZIP SHA-256 `347247e58c80493326c693e64bfecd2f57198b49850baf049d039062e2701074`. Isolated database, not live ERP.

- First apply added 1,114,600 records. Actual conflicts 0. Review rows 22,809. Coordinate links 7,037. Combined `skippedConflict` on that run was 22,809.
- Repeat apply added 0 records. All nine live counts stayed unchanged.
- First full apply took about 2 hours 57 minutes and finished at 15:12 IST.

## Apply profile

Representative samples on this machine, synthetic villages only: 8,000 rows in 9.8 s, 40,000 rows in 57.9 s, 120,000 rows in 2 min 12 s. The name lookup used a sequential scan, and an index made that lookup faster, but the 40,000-row and 120,000-row apply times did not improve. Batching the same per-row audit inserts also left the 40,000-row apply at 57.7 s. No performance change is included. Validation, per-row audit and resumability stay as they are.
