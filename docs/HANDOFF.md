# SPJ_GROUP_DUET · Batch handoff

Blank template. Copy it to `docs/handoffs/<batch ID>.md` on the batch branch and update it in each checkpoint commit.
The PR description carries the same status in short. The rules are in the
[continuity procedure](CONTINUITY.md#continuity-lives-in-github).

Never put secrets, passwords, tokens or real business data here. A commit cannot contain its own SHA, so give the
previous pushed SHA.

| Field | Entry |
|---|---|
| Batch, branch and PR (or `pending`) | |
| Developer (agent and session) and reviewer, if known | |
| Started from main full SHA | |
| Previous pushed full SHA (or `none` before the first push) | |
| Per ID: status (VERIFIED or DONE), evidence, checks and risks | |
| Current ID and exact next action | |
| Owner decisions received (date and where) and decisions still needed | |
| Checks run and the SHA each ran on; checks pending, failed or skipped | |
| Blockers, unpushed work and anything unknown | |
| Data effects, recovery and rollback | |
