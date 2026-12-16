# Step 00-C · Multi-Agent Collaboration & Project Continuity

This is the one shared operating procedure for CLAUDE, CODEX-1 and CODEX-2 on SPJ_GROUP_DUET. A new session must be
able to continue from GitHub alone, with no private chat history.

**Status: proposed (F01), not active.** It becomes active only after Rajan approves F01, merges it, verifies main and
posts the activation record described below. Until then the only authority is Rajan's current, explicit instruction
for one task, and this file grants nothing. The owner-approved change that records the canonical thread URL also
updates this status line.

Each policy has one home. Link to it, never copy it.

| Policy | Where it lives |
|---|---|
| The ordered task queue F00 to F35, task states, Definition of DONE, assignment, checkpoint and close templates | [Foundation Guide](FOUNDATION_GUIDE.md) |
| Who may write, the coordination thread, start/resume/push procedure, interruption, transfer, owner templates for activation, pause, transfer and correction | This file |
| The progress record kept on each task branch | [Handoff template](HANDOFF.md) |
| Short mandatory checklist for every session | [AGENTS.md](../AGENTS.md), with a pointer in [CLAUDE.md](../CLAUDE.md) |
| The locked six levels, G1 to G7, Head Office and views | [CLAUDE.md](../CLAUDE.md), [ARCHITECTURE.md](ARCHITECTURE.md), [OPERATIONAL_VIEWS.md](OPERATIONAL_VIEWS.md) |

## 1. Authority

- **Equal eligibility.** CLAUDE, CODEX-1 and CODEX-2 may each implement, correct, test, analyse, take over incomplete
  work and independently review work they did not author. None is permanently limited to review.
- **One active task.** Rajan chooses exactly one active task, one writer with a unique session, and one independent
  reviewer. Only the current assigned writer edits tracked files or pushes.
- **Reviewer is read-only.** A reviewer may check out and test in an isolated workspace, but makes no tracked edits,
  pushes, PR updates or approvals of their own work.
- **No self-approval.** Anyone who contributed commits to a change cannot independently approve it. If all three agents
  contributed, Rajan appoints a separate qualified reviewer.
- **Owner decisions.** Only Rajan reassigns, pauses, accepts, merges or releases. Nothing else transfers authority: not a
  usage limit, a reset, silence, elapsed time, an old branch, a local file, a chat message or this file's examples.
- **Sessions.** A session ID is the agent label, the date and a short unique suffix, for example
  `CLAUDE-20261216-a`. A new session gets a new ID even for the same agent. Labels identify sessions in records. They
  do not create separate GitHub identities or enforce repository permissions. That is F02.

### Initial setup (F01 only)

F01 itself runs before this procedure is active. Rajan's direct instruction authorised CLAUDE as the sole writer of
F01, generation 1, on `docs/f01-step-00c-continuity` from main `b2794c220c5ceafa3d7352c7233e8fe26a150e75`, after
checking that PR #34 and PR #35 were merged. If F01 is interrupted, any session, including a returning CLAUDE
session, reconfirms the current assignment with Rajan before writing again. The F01 PR description holds its handoff.

## 2. The coordination thread

After activation there is **one persistent GitHub coordination thread for the whole programme**, preferably a
dedicated Issue that Rajan creates and designates. Task PRs, handoffs, review results and changes of writer are linked
from it. No competing thread per task.

**Finding the canonical URL.** Rajan records the Issue URL on the "Canonical coordination thread" line below through an
owner-approved documentation change. Until that line holds a URL, an agent accepts a thread only when Rajan names its
URL directly in the current task instruction and the Issue itself carries Rajan's activation record. If the thread is
missing, unreadable or its identity is in doubt, the session stays read-only and reports. Never infer authority from a
branch name, an old PR, a file or a chat summary.

Canonical coordination thread: _not yet designated_.

**Owner records.** An owner record is a comment in the thread that starts with `OWNER ACTIVATION`, `OWNER ASSIGNMENT`,
`OWNER PAUSE`, `OWNER TRANSFER`, `OWNER CORRECTION` or `CLOSE RECORD`, written by Rajan. Agents never write a comment
that starts with these words. Agents may share Rajan's GitHub account, so the author name alone does not prove an
owner record. Every agent comment therefore starts with `[AGENT <session ID>]`. If in doubt whether Rajan wrote a
record, ask Rajan before writing. The latest valid owner record for a task wins. Generations only increase.

## 3. Start, resume and push

Do these steps in order. [AGENTS.md](../AGENTS.md) carries the short version.

1. **Check authority.** Read the latest owner record for the task. Confirm task ID, predecessor evidence, generation,
   state ACTIVE, your agent label and session, reviewer, branch, full starting SHA, expected remote checkpoint, current
   main, previous PR, scope, exclusions, proof and stop condition (fields in the
   [guide's assignment template](FOUNDATION_GUIDE.md#evidence-handoff-and-resumption)). If anything is missing,
   superseded or different, stay read-only and report.
2. **Check the state.** Use a clean, isolated checkout of your own. Fetch and compare the remote branch tip with the
   expected checkpoint. Read current main, the PR, its commits, review comments, checks, the branch handoff and every
   applicable instruction file, including [frontend/AGENTS.md](../frontend/AGENTS.md) for frontend work. If main moved
   since the starting SHA, note the change and review its effect before integrating anything. If the branch tip is
   not the expected one, preserve everything, edit nothing and report.
3. **Work in small steps.** Change only what the task allows. Use synthetic data only. Preserve the locked architecture
   and accepted work. Never edit another writer's working tree.
4. **Checkpoint.** Commit each small coherent change together with an updated branch handoff. Push to the assigned
   branch early, before long checks or planned breaks, and roughly every 15 to 20 minutes of active work where it is
   safe. A draft PR with unfinished work is fine. Mark it WIP in the handoff.
5. **Before every push** repeat step 1 and the remote tip check in step 2. After the push compare the local and remote
   full SHA. Report the verified remote SHA separately. A local commit, a timer or a chat reply is never a checkpoint.
6. **Never** commit secrets, private business data, local settings, backups or build output. Never push to main, force
   push, reset destructively, delete branches or merge.
7. **Finish.** When the task's proof is met, publish the evidence in the PR and the thread, set the handoff to REVIEW
   with the tested full SHA, and stop. Never start the next ID.

State flow, Definition of DONE and split tasks are in the [guide](FOUNDATION_GUIDE.md#one-task-at-a-time).

## 4. Interruption and transfer

**Pause.** Rajan posts `OWNER PAUSE` with a higher generation, writer NONE, the last known checkpoint and the reason.
The outgoing job stops where possible. Anyone may then verify the remote tip read-only.

**Transfer.** Rajan posts `OWNER TRANSFER` naming the successor agent, a new session, a higher generation, a fresh
branch created from the last verified remote checkpoint, and the superseded branch and PR. The successor:

1. Leaves the old branch and draft PR untouched.
2. Reads the old diff, commits, comments, test results and handoff.
3. Continues only the work still missing, on the new branch, and names its PR as the single current merge candidate.

**Nothing was pushed.** Unpushed edits are invisible to every other workspace. The missing work is unknown. The
successor reports this and Rajan decides whether the original writer recovers it or the successor redoes only the
missing part from a known revision.

**Returning writer.** A writer whose session was paused, transferred or reset starts read-only. It rechecks the latest
owner record before doing anything, even if its local work looks newer.

**Late push.** A push from a superseded session stays on its old branch. Nobody force-updates or merges it. The current
writer compares it, and integrates only reviewed, missing changes after Rajan agrees. Never merge both versions
automatically.

**Review.** A review names the exact full SHA tested. Any new commit after that needs a fresh review. A failed review
returns the same task ID for correction only after `OWNER CORRECTION`.

This is a manual coordination process. It cannot block concurrent pushes, recover edits that were never pushed, or
replace a database backup. Technical branch controls are F02. The practical handover drill is F03.

## 5. Owner record templates

The assignment, writer checkpoint and close record templates are in the
[guide](FOUNDATION_GUIDE.md#evidence-handoff-and-resumption). The four below complete the set. Fill every field. Use
full SHAs. Keep confidential data out.

~~~text
OWNER ACTIVATION
Process: Step 00-C, approved at merge commit <full SHA>, docs/CONTINUITY.md
Guide: docs/FOUNDATION_GUIDE.md at <full SHA>
This Issue is the single coordination thread for F00-F35
Agents: CLAUDE, CODEX-1, CODEX-2 (equal eligibility, one writer at a time)
Current task: <ID> state <QUEUED/ACTIVE> (assignment follows in its own record)

OWNER PAUSE
Task / generation <n+1> / state PAUSED / writer NONE
Paused session / last verified remote SHA / branch / PR
Reason / what may continue read-only / next owner decision

OWNER TRANSFER
Task / generation <n+1> / state ACTIVE / new writer and unique session / reviewer
New branch from verified remote SHA <full SHA> / current main <full SHA>
Superseded session, branch and PR (keep intact) / missing work to complete
Scope / exclusions / proof / stop condition

OWNER CORRECTION
Task (same ID) / generation <n+1> / state ACTIVE / writer and unique session / reviewer
Reviewed SHA that failed / failed criteria / branch and PR to continue
Scope of the correction only / proof / stop condition
~~~

## 6. Recording the approved guide

After Rajan approves and merges F01, the F01 close record names the merge commit and the path
`docs/FOUNDATION_GUIDE.md`. That commit is the approved guide revision. Every later change to the guide needs its own
assignment, review and merge, and its close record names the new revision. The guide stays the only ordered checklist.

## 7. Simulations (hypothetical only)

Every row below is an invented example. No assignment, push or review happened. `A`, `B`, `C`, `D` stand for verified
full remote commit SHAs. Sessions use invented suffixes.

| # | Scenario | Who may act | Starting checkpoint | Preserve | Stop when |
|---|---|---|---|---|---|
| 1 | CLAUDE writes, limit after push | Generation 1: CLAUDE session `CLAUDE-x1` writes on branch `f99-a`. It pushes A with its handoff, then reaches its limit. | Main | Branch `f99-a` and its draft PR | Limit reached. Authority does not move. |
| 2 | Transfer to CODEX-2 | Rajan posts OWNER TRANSFER: generation 2, CODEX-2 session `CODEX2-x2`, branch `f99-b` from A. CODEX-1 is reviewer. | A | `f99-a` and its PR untouched | CODEX-2 pushes B, the remaining criteria are met, handoff says REVIEW. |
| 3 | Transfer back to CLAUDE | CODEX-1 reviews B read-only and fails one criterion. Rajan posts OWNER CORRECTION: generation 3, new session `CLAUDE-x3`, branch `f99-c` from B. | B | `f99-a`, `f99-b` and their PRs | CLAUDE pushes C with the correction only. CODEX-1, who wrote none of A, B or C, reviews C and passes it. Rajan decides. |
| 4 | CODEX-1 implements | A different task: generation 1, CODEX-1 session `CODEX1-y1` writes. CODEX-2 or CLAUDE, whichever contributed nothing, reviews. | Main | Earlier tasks' records | CODEX-1 pushes D, handoff says REVIEW. The reviewer reports on D. |
| 5 | Missing assignment | An agent opens the repo with no owner record naming it. | None | Everything | Immediately. Read-only report to Rajan. |
| 6 | Limit before any push | `CLAUDE-x1` stops before its first push. | Main | Whatever CLAUDE can still recover locally | The work is unknown. Rajan chooses recovery by CLAUDE or a redo from main. |
| 7 | Stale writer returns after reset | `CLAUDE-x1` returns after generation 2 went to CODEX-2. | None (read-only) | `f99-b` and CODEX-2's work | At once. It reads the latest owner record, sees it is superseded and does not write. |
| 8 | Late push | `CLAUDE-x1` pushes A2 to `f99-a` after the transfer. | None | A2 stays on `f99-a`. `f99-b` is not touched. | CODEX-2 compares A2 and adds only reviewed missing changes after Rajan agrees. One merge candidate remains. |
| 9 | Failed review | CODEX-1 fails B. | B | B and the review notes | Nobody edits until Rajan's OWNER CORRECTION on the same task ID (row 3). |
| 10 | Head changes after review | A commit lands on `f99-c` after CODEX-1 passed C. | C plus the new commit | The old review as history | The pass no longer counts. A fresh review of the new head is needed before Rajan decides. |
| 11 | Reviewer-only session | CODEX-1 as reviewer checks out C in its own workspace and runs tests. | C | Branch and PR unchanged | It reports findings with the tested SHA. It never edits, pushes or approves its own work. |
