# SPJ_GROUP_DUET · Task handoff

Blank template for the assigned task branch. Copy it into the branch or the PR description and keep it current. This
record grants no authority. Check the [continuity procedure](CONTINUITY.md), the
[Foundation Guide](FOUNDATION_GUIDE.md) and the latest owner record in the coordination thread first. If they differ
from this record, they win. Never put secrets, passwords, tokens or real business data here.

| Field | Writer's entry |
|---|---|
| Task ID and approved predecessor evidence | |
| Link to the latest owner record for this task | |
| Generation, owner state, writer label and unique session | |
| Independent reviewer and contributors so far | |
| Working branch and draft PR | |
| Starting full SHA, observed main SHA, previous branch and PR | |
| Last verified remote checkpoint before this change | |
| Checkpoint status (WIP or REVIEW), approved scope and exclusions | |
| Completed work and files changed | |
| Remaining acceptance criteria and exact next action | |
| Passed checks and tested full SHA | |
| Failed, pending or skipped checks and reasons | |
| Blockers, unpushed work and unknown state | |
| Compatibility, data effects, recovery and rollback | |
| Stop condition and owner decision needed | |

Update this record in the same commit as each coherent change. After the push, verify that the local and remote full
SHA match and report that SHA separately, because a commit cannot contain its own SHA. A WIP checkpoint is fine. Keep
the draft PR open and preserve earlier work. A review names the exact full SHA it tested.
