# Step 00-C · Multi-Agent Collaboration & Project Continuity

Proposed F01 procedure. Rajan activates it after review, approval, merge and verification. See the [Foundation Guide](FOUNDATION_GUIDE.md) for the only ordered queue and the [handoff template](HANDOFF.md) for branch progress.

## Authority and setup

The first F01 setup uses Rajan's explicit, current documentation assignment. If interrupted before activation, verify that assignment with Rajan before resuming. Inspect PR #34 closure evidence and PR #35's actual disposition first. No overlapping work. The reference branch and its examples confer no authority. Resolve conflicting instructions with Rajan before writing.

After activation use **one persistent GitHub coordination thread for the entire programme**, preferably an Issue designated by Rajan. Record its canonical URL in the approved agent instructions when supplied. Until the link is recorded, use Rajan's explicit designation and verify the thread directly. Keep task PRs, evidence and changes of writer linked from this one record. If it cannot be read or its identity is uncertain, report read-only. An old file, local branch, chat, limit reset, elapsed time or silence cannot transfer ownership.

CLAUDE, CODEX-1 and CODEX-2 may each develop, correct, test, analyse, take over and independently review work they did not author. Use distinct session IDs. Only one task, one authorised writer and one current merge candidate may be active. The independent reviewer may inspect and test in isolation without editing tracked work. If all three contributed, Rajan appoints a separate qualified reviewer. Distinct labels do not establish independent GitHub identities. No password or token sharing, account rotation or automatic reassignment.

## Start, resume and push

1. Verify the latest explicit owner record against the [assignment fields in the guide](FOUNDATION_GUIDE.md#evidence-handoff-and-resumption). Check the approved predecessor, generation, ACTIVE state, agent and session, scope, branch, full starting SHA, last verified remote tip, reviewer and stop condition. Repeat before each writing session and immediately before every push. On any mismatch, preserve local work, stop edits and report.
2. Inspect current main, task branch, commits, PR, comments, checks, relevant instructions and the actual branch handoff. Use a clean isolated checkout. Never reset another writer's work. Review unexpected changes before proceeding. Use only synthetic fixtures. Preserve the locked architecture and all prior accepted work.
3. Commit each small coherent change with its handoff. Push to the assigned task branch at the earliest safe milestone, before long tests or breaks, and roughly every 15–20 minutes of active work when feasible. Keep unfinished changes in a draft PR. Do not include credentials, private data, local settings, backups, build outputs or unrelated files.
4. Compare the exact remote head with the local commit after each push. Report the verified full SHA, task, branch, PR, handoff and check results. Identify unpushed work as local only. Never treat a timer or a final response as proof of a checkpoint.
5. Follow QUEUED → ACTIVE → REVIEW → OWNER ACCEPTED → DONE. PAUSED and BLOCKED freeze implementation and later tasks. A failed review needs an explicit correction assignment on the same ID. WIP describes progress only. Recheck any new commit. Never promote the next ID automatically.

## Interrupted work and safe transfer

Rajan can pause the writer by recording a newer generation with PAUSED and no writer. Stop the outgoing job where possible. Verify the remote tip and recoverable work read-only. Rajan assigns the successor a higher generation, unique session and fresh branch from the last verified full SHA. Preserve the old PR and branch. Compare commits and review notes. Continue the missing authorised work only. If no checkpoint is available, describe the uncertainty and let Rajan choose recovery or a redo from a known revision.

A returning agent starts read-only. A late push stays on its old branch. Compare and deliberately integrate only reviewed, missing changes. Identify a single current PR for consideration. Never merge both versions blindly. No direct push to main, force push, destructive reset, branch deletion or unapproved merge. This manual process cannot prevent every concurrent push or recover invisible edits. Git history does not back up application data.

## Owner record examples

Use the assignment, checkpoint and close fields in the Foundation Guide. Include the previous assignment link, current main, expected remote tip and contributor list. For a pause, record the new generation, PAUSED, writer NONE, last known checkpoint and reason. For a transfer, give the successor a new generation and branch, and name the superseded PR. For a correction, keep the task ID and list failed criteria. Only Rajan changes ownership, accepts, merges or authorises release.

For changed files require proof at the reviewed full SHA, independent verdict, owner approval, actual merged commit, post-merge verification against main and a durable close record. For evidence-only tasks record the owner decision and observed proof. Record the approved guide version by its merged commit and path. Do not create a competing work queue.

## Simulations only

The labels A, B and C below represent verified full remote commit IDs in examples. These are hypothetical, with no active assignment or real push.

| Scenario | Expected action |
|---|---|
| Normal transfer | CLAUDE session 1 pushes A and its handoff. Rajan assigns CODEX-2 session 2 a new generation and fresh branch from A. CODEX-2 completes only the remaining criteria at B. CODEX-1 independently reviews B. |
| Transfer back | Rajan explicitly assigns a new CLAUDE session and higher generation from B on a new branch. CLAUDE completes a correction at C. CODEX-1 reviews C independently. |
| CODEX-1 develops | On a separate authorised task CODEX-1 is sole writer. CODEX-2 reviews if independent. |
| Interrupted after push | Verify the remote tip even if the former writer never replied. Recover the remaining work from the diff and handoff after reassignment. |
| Interrupted before push | Treat unseen edits as unknown. Await Rajan's recovery or redo decision. |
| Old writer returns or pushes late | Stay read-only. Compare the late branch separately. Preserve the assigned branch. |
| Assignment missing or disputed | Stop edits. Request the authoritative record. |
| Review fails or head changes | Reopen the same ID for an authorised correction or a fresh review. Never carry the old sign-off forward. |
| Reviewer-only session | Test read-only. Report findings without editing, pushing or self-approving. |

F02 verifies repository controls separately. F03 is a separately approved practical drill.
