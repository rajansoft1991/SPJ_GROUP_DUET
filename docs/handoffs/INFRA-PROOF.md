# INFRA proof window handoff

| Field | Entry |
|---|---|
| Assignment, ID, original branch → main, PR and permitted paths | Pause autovacuum during the deploy unchanged-proof window. Branch `cursor-infra-proof-autovacuum-9bfb` → `main`. Paths: `deploy/production/dbproof.sh`, `deploy/production/deploy.sh`, `deploy/production/lib.sh`, `deploy/production/tests/dbproof-tests.sh`, `deploy/production/tests/scenarios.sh`, `docs/PRODUCTION.md`, this handoff. |
| Reserved files, schema objects, migration numbers, API routes and named registrations | No migration. No schema change. |
| Peer branch and head checked, overlap decision, upstream owner and next safe integration point | B08 draft `#68` is separate and does not touch these deploy proof files. |
| Queue state, prerequisites, waiting reason, next independent item | Main `6c6e829c580d41f0b3d8e32a3d5f1f802fe012d7` CI passed; INFRA-01 failed, so the production deploy gate refused. |
| Current developer, session and start time (the PR line controls writes) | CURSOR, 24 December 2026. |
| Previous contributors to this candidate, including earlier sessions | none |
| Review requested by Rajan, if any: none, the writer, or the named reviewer | Rajan sent the review of head `51c37f7` and asked to fix it. |
| On a review handover, previous reviewer → successor, reviewed SHA and PR evidence link | none |
| Completed checks, open findings and next unchecked item for the successor | See checks below. |
| Cloud session, assigned branch → main and starting main full SHA | `cursor-infra-proof-autovacuum-9bfb` from `6c6e829c580d41f0b3d8e32a3d5f1f802fe012d7` |
| Priority, prerequisite evidence, previous batch merge SHA and green main CI | B07 merge `6c6e829`. Main INFRA-01 run 51581836804 failed 207/5. |
| Active writer for this PR, last safe checkpoint and any stopped session | CURSOR |
| Other open drafts, overlapping files or migrations, integration order and isolation checks | `#68` B08 draft. This fix should merge before the next production deploy. |
| Next correction, reviewed SHA, evidence and delivery status to avoid duplicate requests | none |
| Last verified main SHA included, combined test results and remaining conflicts | Started from `6c6e829c580d41f0b3d8e32a3d5f1f802fe012d7`. |
| Previous pushed full SHA (after a takeover, the starting SHA; `none` before the first push) | `51c37f7bce36aebe6bf4f9757b2ddd404ed32972` |
| Per ID or group, status, proof, CI result and residual risks including any accepted deferral | Autovacuum pause for the proof window, with a state record so a kill or reboot can be repaired. Residual: a manual `ANALYZE` during the window still counts as a change. A wraparound vacuum that starts after the age check still fails closed. |
| Current ID and exact next action | Run dbproof tests and INFRA scenarios, then wait for Rajan to merge. |
| Owner decisions received (date and where) and decisions still needed | Rajan asked on 24 December 2026 to make the INFRA fix. |
| Checks run and the SHA each ran on; checks pending, failed or skipped | Local `dbproof-tests.sh`: 27 passed. Local scenarios `first migfail interrupt` on `fc58143`: 25 passed, 0 failed. PR CI pending. |
| Blockers, unpushed work and anything unknown | Production deploy stays blocked until main INFRA-01 is green. |
| Data effects, recovery and rollback | Deploy pauses autovacuum only for the proof window and turns it back on with RESET. A leftover pause record is cleared by resolve or the next deploy. No database rows are rewritten. |
