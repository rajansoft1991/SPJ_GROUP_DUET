# SPJ_GROUP_DUET · Task handoff

Blank template for the in-branch handoff. For ordinary tracked changes, copy it to `docs/handoffs/<task or batch ID>.md` on the
task branch and update it in the same commit as each coherent checkpoint. The PR description may mirror it. The rules
are in the [continuity procedure](CONTINUITY.md#checkpoints-and-the-handoff).

This record grants no authority. The current programme state in the coordination thread and the
[Foundation Guide](FOUNDATION_GUIDE.md) win if they differ. Never put secrets, passwords, tokens or real business data
here. Never try to write this commit's own SHA: a commit cannot contain its own hash.

| Field | Writer's entry |
|---|---|
| Task ID and approved predecessor evidence | |
| Batch, current ID, completed IDs (VERIFIED or DONE) and last VERIFIED ID (or none) | |
| Per ID: checkpoint, changes or decision, checks, evidence, risks, remaining work, status (VERIFIED, awaiting batch review) | |
| Gates satisfied (with links), gates still unmet and decisions held | |
| Assignment permalink, kind and generation | |
| Writer label and unique session | |
| Independent reviewer and contributors so far (excluded from sign-off) | |
| Branch and PR (or `pending` before the PR exists) | |
| Starting full SHA, observed main SHA and each inspected full SHA | |
| Previous verified checkpoint (full SHA, or `ABSENT` for the first push) | |
| Previous branches and PRs preserved | |
| Status (WIP or REVIEW), approved scope and exclusions | |
| Completed work and files changed in this checkpoint | |
| Earlier checks and the full SHA each one ran on | |
| Checks pending for this commit | |
| Failed or skipped checks and reasons | |
| Remaining acceptance criteria and exact next action | |
| Blockers, unpushed work and unknown state | |
| Compatibility, data effects, recovery and rollback | |
| Stop condition and owner decision needed | |

After the push, verify that the local and remote full SHA match. Then publish outside the commit, in the CHECKPOINT
record and the PR description, the new full SHA, the checks run on it, the evidence links, this file's permalink at
that SHA and the next action. A review names the exact full SHA it tested.
