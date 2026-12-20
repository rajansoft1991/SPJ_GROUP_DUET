# SPJ_GROUP_DUET · Batch handoff

Blank template. Copy it to `docs/handoffs/<batch ID>.md` on the batch branch and update it in each checkpoint commit.
The PR description carries the same status in short. The rules are in the
[continuity procedure](CONTINUITY.md#continuity-lives-in-github).

Never put secrets, passwords, tokens or real business data here. A commit cannot contain its own SHA, so give the
previous pushed SHA.

| Field | Entry |
|---|---|
| Batch, branch and PR (or `pending`) | |
| Current developer, session and start time (the PR line controls writes) | |
| Previous contributors to this candidate, including earlier sessions | |
| Active independent reviewer and any optional opinions requested by Rajan | |
| On a review handover, previous reviewer → successor, reviewed SHA and PR evidence link | |
| Completed checks, open findings and next unchecked item for the successor | |
| Cloud session, assigned branch → main and starting main full SHA | |
| Priority, prerequisite evidence, previous batch merge SHA and green main CI | |
| Sole active developer confirmed, prior session stopped, other branch idle, existing PRs on hold | |
| Last verified main SHA included, combined test results and remaining conflicts | |
| Previous pushed full SHA (after a takeover, the starting SHA; `none` before the first push) | |
| Per ID: status (VERIFIED, DONE or PENDING with accepted risk), evidence, checks and risks | |
| Current ID and exact next action | |
| Owner decisions received (date and where) and decisions still needed | |
| Checks run and the SHA each ran on; checks pending, failed or skipped | |
| Blockers, unpushed work and anything unknown | |
| Data effects, recovery and rollback | |

## After merge

Record these results on the merged PR. Do not create another commit to fill them in.

- Independent verdict link, reviewed full SHA, required checks and Rajan's merge.
- Verified main full SHA, content check and post-merge CI link for that SHA.
- [Owner pull](CONTINUITY.md#owner-pull) sent to Rajan, status LOCAL PENDING / LOCAL BLOCKED / LOCAL VERIFIED.
  Include actual local SHA and confirmation date only when supplied by Rajan. Never report PC verification from CI.
- Outstanding risks, relevant owner decision and next eligible item. No automatic release or developer switch.
