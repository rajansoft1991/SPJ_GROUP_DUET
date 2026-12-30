# Common UAT cycle handoff

| Field | Entry |
|---|---|
| Assignment, ID, original branch → main, PR and permitted paths | Isolated geography rehearsal, T01–T64 re-check, one-company opening-to-close cycle, client opening, roles and print. Branch `cursor/common-uat-cycle-9bfb` from main `f4e5357621f3522267a09618a1788b54a2f0d659`. Staging, HTTPS, mailbox, devices and backup-restore are out of scope. |
| Reserved files, schema objects, migration numbers, API routes and named registrations | No migration. Test `TestOpeningToYearCloseCycle`. Register `docs/B09_F56_REGISTER.md`. |
| Peer branch and head checked, overlap decision, upstream owner and next safe integration point | #131 stays separate and unmerged. This branch starts from merged main. |
| Queue state, prerequisites, waiting reason, next independent item | Real geography ZIP is still missing. |
| Current developer, session and start time (the PR line controls writes) | Cursor |
| Previous contributors to this candidate, including earlier sessions | None on this branch. |
| Review requested by Rajan, if any: none, the writer, or the named reviewer | none |
| On a review handover, previous reviewer → successor, reviewed SHA and PR evidence link | |
| Completed checks, open findings and next unchecked item for the successor | T proofs and the cycle test passed locally. Real ZIP rehearsal is unchecked. |
| Cloud session, assigned branch → main and starting main full SHA | `f4e5357621f3522267a09618a1788b54a2f0d659` |
| Priority, prerequisite evidence, previous batch merge SHA and green main CI | Main is the #130 merge. |
| Active writer for this PR, last safe checkpoint and any stopped session | Cursor |
| Other open drafts, overlapping files or migrations, integration order and isolation checks | #131 is open and not included. |
| Next correction, reviewed SHA, evidence and delivery status to avoid duplicate requests | |
| Last verified main SHA included, combined test results and remaining conflicts | `f4e5357` |
| Previous pushed full SHA (after a takeover, the starting SHA; `none` before the first push) | none |
| Per ID or group, status, proof, CI result and residual risks including any accepted deferral | See below. |
| Current ID and exact next action | Push this branch and open the PR. |
| Owner decisions received (date and where) and decisions still needed | 29 December 2026: do items 1, 2, 3 and 5; leave staging, HTTPS, mailbox, devices and backup-restore. |
| Checks run and the SHA each ran on; checks pending, failed or skipped | Local proofs on main `f4e5357` and this branch. CI pending after push. |
| Blockers, unpushed work and anything unknown | `SPJ-GEOGRAPHY-INDIA-2026.zip` SHA-256 `347247e58c80493326c693e64bfecd2f57198b49850baf049d039062e2701074` is not on this machine. UAT sign-off stays open. |
| Data effects, recovery and rollback | Tests use synthetic databases only. No live import. |

## Results

1. Geography. The only ZIP named `SPJ-GEOGRAPHY-INDIA-2026.zip` on this machine has SHA-256 `e677630e10f4d8569ea0f1f13152945695b6dee255a190eaf4df6a348d963f7d` and is not the real package. Preview, apply and repeat apply of the real file were not run. Post offices 163,521, coordinate links 7,037 and conflict zero were not measured. No live import.

2. T01–T64. Draft-evidence proofs were re-run on main `f4e5357` and passed. No screen, import or register code defect was found. The register now records that re-check. T03 and T12 stay gaps. T14, T24 and T56 stay blocked.

3. Cycle. `TestOpeningToYearCloseCycle` passed: opening stock through FY close; stock, party ledger, trial balance, profit and loss and balance sheet matched.

5. Client opening, roles and print are in that same test. UAT sign-off is not given.
