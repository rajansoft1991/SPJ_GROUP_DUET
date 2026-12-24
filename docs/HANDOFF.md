# SPJ_GROUP_DUET · Batch handoff

Use one handoff per assignment on its own branch. Keep the existing `docs/handoffs/<ID>.md` for a
batch or Pre-B07 group. Update it with each checkpoint. A documentation-only assignment may keep this
record in its PR description. Merged Pre-B07 groups stay in history. Do not open a second handoff for the same group. A read-only review or business analysis does not create a file.
The PR description carries the same status in short. The rules are in the
[continuity procedure](CONTINUITY.md#continuity-lives-in-github).

Never put secrets, passwords, tokens or real business data here. A commit cannot contain its own SHA, so give the
previous pushed SHA.

| Field | Entry |
|---|---|
| Assignment, ID, original branch → main, PR and permitted paths | |
| Reserved files, schema objects, migration numbers, API routes and named registrations | |
| Peer branch and head checked, overlap decision, upstream owner and next safe integration point | |
| Queue state, prerequisites, waiting reason, next independent item | |
| Current developer, session and start time (the PR line controls writes) | |
| Previous contributors to this candidate, including earlier sessions | |
| Review requested by Rajan, if any: none, the writer, or the named reviewer | |
| On a review handover, previous reviewer → successor, reviewed SHA and PR evidence link | |
| Completed checks, open findings and next unchecked item for the successor | |
| Cloud session, assigned branch → main and starting main full SHA | |
| Priority, prerequisite evidence, previous batch merge SHA and green main CI | |
| Active writer for this PR, last safe checkpoint and any stopped session | |
| Other open drafts, overlapping files or migrations, integration order and isolation checks | |
| Next correction, reviewed SHA, evidence and delivery status to avoid duplicate requests | |
| Last verified main SHA included, combined test results and remaining conflicts | |
| Previous pushed full SHA (after a takeover, the starting SHA; `none` before the first push) | |
| Per ID or group, status, proof, CI result and residual risks including any accepted deferral | |
| Current ID and exact next action | |
| Owner decisions received (date and where) and decisions still needed | |
| Checks run and the SHA each ran on; checks pending, failed or skipped | |
| Blockers, unpushed work and anything unknown | |
| Data effects, recovery and rollback | |

## After merge

Record these results on the merged PR. Do not create another commit to fill them in.

- Review link, if Rajan asked for review; full SHA, required checks and Rajan's merge.
- Verified main full SHA, content check and post-merge CI link for that SHA.
- [Owner pull](CONTINUITY.md#owner-pull) sent to Rajan, status LOCAL PENDING / LOCAL BLOCKED / LOCAL VERIFIED.
  Include actual local SHA and confirmation date only when supplied by Rajan. Never report PC verification from CI.
- Outstanding risks, relevant owner decision and next eligible item. No automatic release or developer switch.
