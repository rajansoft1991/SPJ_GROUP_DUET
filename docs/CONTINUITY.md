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
| The ordered task queue F00 to F35, its six batches and their gates, split items, proof per task and the Definition of DONE | [Foundation Guide](FOUNDATION_GUIDE.md) |
| Authority, programme state, task states and who records them, batch assignments, branch tips and checkpoints, the start, resume, edit and push checks, interruption, transfer, review, every record template, simulations | This file |
| The fields of the progress record kept on each task branch | [Handoff template](HANDOFF.md) |
| Short mandatory checklist for every session | [AGENTS.md](../AGENTS.md), with a pointer in [CLAUDE.md](../CLAUDE.md) |
| The locked six levels, G1 to G7, Head Office and views | [CLAUDE.md](../CLAUDE.md), [ARCHITECTURE.md](ARCHITECTURE.md), [OPERATIONAL_VIEWS.md](OPERATIONAL_VIEWS.md) |

## Authority

- **Equal eligibility.** CLAUDE, CODEX-1 and CODEX-2 may each implement, correct, test, analyse, take over incomplete
  work and independently review work they did not contribute to. None is permanently limited to review.
- **One writer.** Only the session named in the current valid ACTIVE assignment edits tracked files or pushes. Everyone
  else is read-only.
- **Reviewer is read-only.** A reviewer may check out and test in an isolated workspace, but makes no tracked edits,
  pushes or PR updates.
- **Independent sign-off.** Nobody who contributed substantively to a candidate can give its independent verdict. That
  includes every writer of its commits, every author of source material it reuses (such as a supplied draft or
  reference branch), and anyone who directed its content in detail. If all three agents contributed, Rajan appoints a
  separate qualified reviewer.
- **Owner decisions.** Only Rajan assigns, resumes, reassigns, accepts, merges or releases. Nothing else transfers or
  restores authority: not a usage limit, a reset, silence, elapsed time, a checkpoint, an old branch, a local file, a
  chat message or this file's examples.
- **Sessions.** A session ID is `<agent label>-<YYYYMMDD>-<short suffix>`, for example `CLAUDE-20270105-a` or
  `CODEX-2-20270105-b`. A new conversation, a reset or a context restart that cannot prove it is the same session gets
  a new ID, even for the same agent. Labels identify sessions in records. They do not create separate GitHub
  identities or enforce repository permissions. That is F02.

### Initial setup (F01 and F01-A only)

F01 runs before this procedure exists. Rajan's direct instructions authorised CLAUDE as the sole writer of F01,
generation 1, on `docs/f01-step-00c-continuity` from main `b2794c220c5ceafa3d7352c7233e8fe26a150e75`, after checking
that PR #34 and PR #35 were merged, and later reconfirmed CLAUDE for each correction round on the same PR. If F01 is
interrupted, any session, including a returning CLAUDE session, reconfirms the current assignment with Rajan before
writing again.

Two historical documentation tasks ran before any coordination thread existed, and they are the only bootstrap
exceptions: **F01**, this procedure, and **F01-A**, the documentation-only batch amendment of the guide, which Rajan
confirmed directly to CLAUDE on 16 December 2026 and reconfirmed for each correction round on PR #37. For both, the
authority is Rajan's direct confirmation to the writing session and the handoff lives in the PR description, not in a
branch file. Nothing else is excepted: each still needs an independent review, owner approval and a close record.
For F01-A, CLAUDE wrote the commits and CODEX-1 supplied the batch instructions, so neither may give its independent
verdict; CODEX-2 may only if it contributed nothing. Before any batch assignment, Rajan posts the F01 close record,
the activation record, the F01-A close record and the approved guide revision.

## The coordination thread and owner records

After activation there is **one persistent GitHub coordination thread for the whole programme**, preferably a
dedicated Issue that Rajan creates and designates. Task PRs, records, review results and changes of writer are linked
from it. No competing thread per task.

**Finding the canonical URL.** Rajan records the Issue URL on the "Canonical coordination thread" line below through an
owner-approved documentation change. Until that line holds a URL, an agent accepts a thread only when Rajan names its
URL directly in the current task instruction and the Issue itself carries Rajan's activation record. If the thread is
missing, unreadable or its identity is in doubt, the session stays read-only and reports. Never infer authority from a
branch name, an old PR, a file or a chat summary.

Canonical coordination thread: _not yet designated_.

**Owner records** are thread comments that start with `OWNER ACTIVATION`, `OWNER ASSIGNMENT`, `OWNER PAUSE`,
`OWNER ACCEPTED` or `CLOSE RECORD`. **Agent records** start with `[AGENT <session ID>]` followed by `CHECKPOINT`,
`REVIEW`, `BLOCKED` or `VERDICT`. Agents never write a comment that starts with an owner keyword. Rajan blocks or
stops work with `OWNER PAUSE` and its reason. There is no separate owner block record.

**Owner confirmation on a shared account.** Agents may post from Rajan's GitHub account, so the author name never proves
who wrote a record. An owner record is valid only when it is in the canonical thread, starts with an owner keyword, no
agent record claims it, and, for any record that grants or restores writing, Rajan has also confirmed it by its
permalink directly to the named session, in that session's own conversation with Rajan. Confirmation only decides
whether the named session may write. Stopping never waits for it: an `OWNER PAUSE`, or any newer owner record that
does not name you, such as an assignment to another session, stops you at once, even though you cannot see whether
Rajan confirmed it to the incoming session. If records conflict or authorship is in doubt, stay read-only and ask
Rajan.

## Programme state

There is **one current programme state across all tasks**. It is read from the valid records in the thread with this
precedence:

1. **Owner generations.** Every owner record (ACTIVATION, ASSIGNMENT, PAUSE, ACCEPTED, CLOSE RECORD) takes the next
   generation after the latest owner record, across the whole programme. For example, after a g5 assignment come
   g6 `OWNER ACCEPTED`, then g7 `CLOSE RECORD`, so the next task's assignment is g8 at the earliest. An owner record
   whose generation is not higher than the latest one is ignored and reported.
2. **Agent records.** CHECKPOINT, REVIEW, BLOCKED and VERDICT carry the generation of the assignment they work under
   and link that assignment. They never advance the owner generation and never grant or restore writing.
3. **Stops.** Writing stops at once when the writer posts REVIEW or BLOCKED, when Rajan posts `OWNER PAUSE`, or when any
   newer owner record does not name the writing session, even if an older assignment still reads ACTIVE.
4. **Restart.** Only an `OWNER ASSIGNMENT` with state ACTIVE, a generation higher than every earlier owner record,
   posted after the latest stop, and confirmed to the named session, authorises writing. Nothing else does.

`OWNER ACTIVATION` alone sets writer NONE and no task ACTIVE. At most one task or batch is ACTIVE at a time, and inside
a batch exactly one ID is current. Nothing starts the next task automatically.

| State | Meaning | Recorded by | Durable evidence | Writing |
|---|---|---|---|---|
| QUEUED | Chosen but not started | Rajan | ACTIVATION or ASSIGNMENT record | None |
| ACTIVE | One named session may write | Rajan | `OWNER ASSIGNMENT` naming task, generation, session, branch and tips | Named session only |
| VERIFIED | Inside an ACTIVE batch, one ID's proof passed; awaiting batch review, not DONE | The writer | `[AGENT <session>] CHECKPOINT` naming the ID, its evidence, the inspected full SHA and the branch tip (unchanged for evidence-only work) | Named session continues with the next ID |
| REVIEW | The writer submitted a candidate | The writer | `[AGENT <session>] REVIEW` with the tested full SHA, plus the PR description | None, from the moment it is posted |
| BLOCKED | The writer cannot go on | The writer | `[AGENT <session>] BLOCKED` with reason and last verified tip | None |
| PAUSED | Rajan stopped or blocked work | Rajan | `OWNER PAUSE` with a higher generation and the reason | None |
| ACTIVE again | Resumption, correction or transfer | Rajan | A new confirmed `OWNER ASSIGNMENT` with a higher generation | Named session only |
| OWNER ACCEPTED | Rajan accepts one exact candidate | Rajan | `OWNER ACCEPTED` with the next generation, naming the reviewed full SHA and the PASS verdict | None |
| DONE | Merged or evidence-only decision recorded and checked | Rajan | `CLOSE RECORD` with the next generation, merged SHA and post-merge check | None |

A verdict and an acceptance belong to the exact full SHA they name. If the PR head or the merge candidate changes, both
are void and a fresh review is needed. A failed verdict returns the same task ID for correction only after a new owner
assignment. Definition of DONE and its proof are in the [guide](FOUNDATION_GUIDE.md#one-task-at-a-time).

## Branch, starting SHA and expected tip

- **Starting SHA** is fixed by the assignment and never changes for that generation. It is the commit the branch was or
  will be created from: current main for a new task, or a verified checkpoint for a transfer.
- **Expected tip** is where the assigned branch should be right now, either a full SHA or `ABSENT`.
- **New branch.** The assignment says `new` and gives expected tip `ABSENT`. Before the first push,
  `git ls-remote origin refs/heads/<branch>` must return nothing. If a branch of that name already exists, do not adopt
  it, whatever it contains: stay read-only and report. Otherwise create the branch from the starting SHA.
- **Existing branch.** For a resumption or same-session correction, the assignment gives the branch's current verified
  tip as the expected tip.
- **Inspected revision and branch tip are separate.** Every CHECKPOINT records the full SHA of the revision it inspected
  (for example main, or another branch read for evidence) apart from the assigned branch tip. Evidence-only work, such
  as reading repository settings, pushes nothing: its CHECKPOINT gives previous and new tip as the same value
  (`ABSENT` → `ABSENT` before the first push, or the unchanged full SHA once the branch exists), the inspected full
  SHA, the evidence permalinks, and `pending` for any handoff permalink or PR that does not exist yet. It never invents
  a commit, a CI run or a PR, never advances the expected tip, and never replaces the CHECKPOINT of a real push.
- **Resuming before the first push.** If writing stopped before anything was pushed, the same session may resume under
  a fresh confirmed `OWNER ASSIGNMENT` kind RESUME that keeps the original authorised starting SHA and expected tip
  `ABSENT`. The session rechecks with a successful lookup that the branch is still absent, records the drift if main
  moved, and still keeps the pre-push lookup evidence for its first push.
- **Advancing within one assignment.** For the exact current task, generation, session and branch, a push from A to B
  advances the expected tip to B for the next push when all of these hold: before the push the remote tip equals A;
  the push is a normal fast-forward, never forced; after the push the remote tip equals the local full SHA B; and the
  writer posts a CHECKPOINT record that links the assignment and gives the previous tip A and the new tip B. No fresh
  assignment is needed for B, B to C and so on. A checkpoint never grants authority. It only records progress under
  the assignment that already does.
- **PR not yet open.** Before the draft PR exists, the PR field in records and handoffs reads `pending`.
- **Push succeeded but was not reported.** If the remote tip is a commit that no record names, it is never trusted
  automatically. The session that finds it stays read-only and reconciles, and a failed remote lookup proves nothing,
  so it pushes nothing until a lookup succeeds.
  - *Later push* (the last recorded tip is a full SHA X): X must be an ancestor of the remote tip, the diff from X must
    be inside the assigned scope, and the in-branch handoff must name the assigned session, the generation and the
    previous tip X.
  - *First push* (the expected tip was `ABSENT`): `ABSENT` means the branch did not exist and is not a commit, so it
    cannot be an ancestor. The lack of an earlier record of the branch never proves that it was absent. Prior absence
    counts only with evidence of a successful remote lookup made just before the first push that found no such
    branch. The writer preserves that evidence in the handoff of the first checkpoint commit: the lookup command, its
    successful exit, the empty result and the UTC time. All of these must then hold: the remote lookup now succeeds
    and returns the branch; that pre-push lookup evidence is in the first handoff; the assignment's starting SHA is an
    ancestor of the remote tip; the diff from the starting SHA is inside the assigned scope; the first in-branch
    handoff names that assignment, its generation and session, and previous tip `ABSENT`; and the finding session
    passes the authority check now. On a transfer branch the handoff may carry the predecessor's handoff as history,
    but its current entry, including the lookup evidence, must belong to the transfer assignment.
  - *Who may continue.* Only the same session that made the push, if it can show the commit locally and its
    assignment is unchanged, posts the missing CHECKPOINT (previous tip X or `ABSENT`, PR or `pending`) and continues.
    A replacement session, any other session, missing or uncertain lookup evidence, or any other doubtful evidence
    leaves the branch untouched: the session stays read-only, reports, and waits for Rajan's decision, given as a new
    assignment that names the expected tip.
- **Late push.** A push from a superseded session stays on its own branch. Nobody adopts, force-updates or merges it.
  The current writer may compare it and bring in reviewed missing changes only after Rajan agrees.

## Start, resume, edit and push

Run these checks at the start, on every resume, before every edit and before every push.
[AGENTS.md](../AGENTS.md) carries the short version.

1. **Authority.** Read the current programme state. The latest owner record must be a confirmed ACTIVE assignment
   that names your agent label and exact session, with no later stop record and no newer owner record. Otherwise stop
   at once, stay read-only and report.
2. **Scope and generation.** Your task or batch, generation, scope and exclusions match that record. In a batch, derive
   the current ID as in [Batches](#batches) rule 2: at the entry check it must equal the assignment's entry ID; at every
   later check it follows from the valid progress under this generation.
3. **Branch and tip.** Use your own clean, isolated checkout. A remote lookup succeeds, and the assigned branch's remote
   tip equals the expected tip (`ABSENT` means the lookup returns no branch). Note current main. If main moved since the starting SHA, record the drift and
   review its effect before integrating anything.
4. **Handoff.** The in-branch handoff matches the last CHECKPOINT of a push. On a new branch there is none before the
   first push; until then the evidence-only CHECKPOINTs are the record.
5. **Instructions and history.** Read every applicable instruction file, including
   [frontend/AGENTS.md](../frontend/AGENTS.md) for frontend work, and the actual change so far: diff, commits, tests,
   review comments and what remains.

If any check fails, preserve everything, edit nothing and report. While working, change only what the task allows, use
synthetic data only, and preserve the locked architecture and accepted work. Never edit another writer's working tree.
Keep one task branch and one proposed merge candidate. Never push to main, force push, reset destructively, delete
branches or merge. Never commit secrets, private business data, local settings, backups, build output, untracked
personal scripts or unrelated files. Never rotate credentials automatically. Report WIP and every failed or unrun check.

## Checkpoints and the handoff

- **Commit with the handoff.** For ordinary tracked changes, every coherent checkpoint commit includes the updated
  in-branch handoff at `docs/handoffs/<task or batch ID>.md`, built from the [template](HANDOFF.md). The PR description may
  mirror it. F01 and F01-A are the only exceptions (see Initial setup).
- **No self-referencing SHA.** A commit cannot contain its own SHA. The handoff inside the commit gives the previous
  verified checkpoint, the earlier tests with the SHA each ran on, and the checks still pending for this commit.
- **After the push.** Verify the full remote head, then publish outside the commit, in a CHECKPOINT record and the PR
  description: the new full SHA, the previous SHA, the checks run on the new SHA, the evidence links, the handoff
  permalink (the file URL at the new SHA) and the exact next action. Never make a follow-up commit only to embed its own
  hash.
- **Pace.** Push early, before long checks or planned breaks, and roughly every 15 to 20 minutes of active work where it
  is safe. A WIP draft PR is fine. A local commit, a timer or a chat reply is never a checkpoint.
- **Submitting.** When the task's proof is met, push the last checkpoint, post `[AGENT <session>] REVIEW` with the tested
  full SHA, and stop. Writing is frozen from that moment.

## Batches

The [guide](FOUNDATION_GUIDE.md#ordered-queue) groups F02 to F35 into six batches, B01 to B06, and lists each batch's
gates. These rules add to everything above; nothing here weakens an F01 protection.

1. **One assignment, one batch.** One `OWNER ASSIGNMENT` may authorise one whole batch. It names one writer session,
   one independent reviewer, and for every ID its permitted work, exclusions and gates. Only one ID is current at a
   time; two implementation steps never run at once. When the current ID's proof passes inside the authorised scope,
   the writer records it and starts the next ID of the same batch without asking again.
2. **Which ID is current.** Every batch assignment names an *entry ID* (the start or restart ID), its ordered scope,
   the completed IDs it keeps with their evidence links, and any failed or affected IDs it supersedes (rule 7). *Valid
   progress* for an ID is a DONE close record, a VERIFIED CHECKPOINT that the current assignment lists as kept, or a
   VERIFIED CHECKPOINT posted later under the current generation. A VERIFIED CHECKPOINT that the current assignment
   supersedes is history and not progress.
   - *Entry check.* At the first check under a generation, the session rebuilds the entry point from the approved
     evidence the assignment lists. The first ID in the ordered scope without valid progress must equal the entry ID.
     The entry ID is checked only here.
   - *Later checks.* The current ID is the first ID in the ordered scope without valid progress. It moves forward as
     the writer posts VERIFIED CHECKPOINTs, and is never again compared with the entry ID.
   - *Resume.* After an interruption, the session repeats the entry check from the evidence the assignment lists, then
     replays in order the valid CHECKPOINTs posted under this generation. The result is the current ID.
   - *Contradiction.* Writing stops, read-only with a report, when the evidence genuinely disagrees: the derived entry
     point differs from the entry ID; a kept ID has no working evidence link; a VERIFIED CHECKPOINT is for an ID
     outside the scope or out of order; an earlier generation's VERIFIED CHECKPOINT in scope is neither kept nor
     superseded by the assignment; or two CHECKPOINTs give different tips for one push.
   - *End of scope.* When every authorised ID has valid progress, there is no current ID. The writer pushes the last
     checkpoint, posts REVIEW and stops. No next batch or unassigned ID starts.
3. **Record every ID.** For each ID the writer records its checkpoint, its changes or decision, the checks run, the exact
   evidence, its risks and what remains. Tracked work uses the branch handoff and a CHECKPOINT record. An
   evidence-only ID needs no commit: its CHECKPOINT follows "Inspected revision and branch tip are separate" above. A
   verified ID is marked VERIFIED, awaiting batch review. DONE needs the independent review, owner acceptance and,
   where files changed, the merge and post-merge checks.
4. **Three kinds of gate.** An *unmet* gate (a dependency, failed proof, independent decision or owner approval still
   missing) stops the writer: it posts BLOCKED naming the ID and what it waits for, and only a newer confirmed
   assignment restores writing. A *satisfied* gate is one whose approval or decision is already recorded and linked in
   the assignment; it does not stop the writer again. A *permanent restriction* is never inside a batch: no live data
   change, deployment, credential change or repository setting. Work that needs one is left to Rajan, and the ID
   waits for his recorded result, which then becomes a satisfied gate.
5. **One candidate, per-ID review.** Compatible changes share one draft PR and one consolidated review, with a
   separate PASS or FAIL for each ID. When risk or a dependency needs a separate review or merge, Rajan splits the PR
   inside the same batch by a new assignment. There is still one current candidate. IDs already DONE by a close record
   stay DONE and are not reopened; the IDs not yet closed stay in the batch. In B06, F30 to F34 and every earlier ID
   are DONE before F35 starts, and F35 needs its own confirmed assignment for an independent review of the final
   revision; it never starts automatically. Rajan alone decides foundation acceptance and, separately, any release.
6. **Track the batch.** Every CHECKPOINT, handoff and PR description shows the batch, the derived current ID, the last
   VERIFIED ID, the evidence links, the decisions held and the next action. A transfer resumes from the entry point
   its assignment names (rule 2). REVIEW, PAUSE and BLOCKED freeze writing, and only a confirmed owner assignment
   restores it. A head change voids every verdict on the old head. The next batch never starts automatically.
7. **Correction after a failed review.** A VERDICT FAIL grants no writing, even when every ID already has a VERIFIED
   CHECKPOINT. Writing restarts only with a newer confirmed `OWNER ASSIGNMENT`, kind CORRECTION for the same live
   session or TRANSFER for a new one, that names:
   - the failed IDs, and the affected open IDs (later IDs whose work or proof depends on a failed ID);
   - the entry ID, which is the earliest failed or affected ID;
   - the unaffected IDs it keeps, each with its evidence link, and the satisfied gates, each with its link.

   For progress, that assignment supersedes the earlier VERIFIED status of every named failed and affected ID. The old
   CHECKPOINTs and the FAIL verdict stay in the thread as history; nobody edits or deletes them. The writer starts at
   the entry ID, rechecks each affected ID's dependencies on the corrected work, and posts a new VERIFIED CHECKPOINT
   for each one under the new generation; unchanged work may be re-verified evidence-only, with the tip unchanged.
   Kept evidence stays valid. DONE records stay DONE and are never named as failed or affected. Every gate still
   applies: an unmet gate stops again, and a gate counts as satisfied only when this assignment links its record.
   When every authorised ID has valid progress again, the writer posts REVIEW on the new head. Any earlier PASS is
   void for that head, and a fresh VERDICT on the new full SHA covers every ID in the candidate.

## Interruption, correction and transfer

- **Pause or owner block.** Rajan posts `OWNER PAUSE` with a higher generation, writer NONE and the reason. The writer
  finds it at its next check, before its next edit or push, and stops there: it makes no further edit and no push, and
  reports any unpushed work. Anyone may verify the remote tip read-only.
- **Resumption or same-session correction.** Rajan posts a new `OWNER ASSIGNMENT` with a higher generation, kind
  RESUME or CORRECTION, naming the **same** writer and the **same** session, the same branch, and the verified current
  tip as both starting SHA and expected tip. Work continues on that branch. In a batch, a correction after a failed
  review also follows [Batches](#batches) rule 7. If nothing was pushed yet, the
  assignment keeps the original starting SHA and expected tip `ABSENT` instead (see "Resuming before the first push").
- **Transfer.** Any change of writer, and any replacement session for the same agent, is a TRANSFER, also after a
  failed review. Rajan posts `OWNER ASSIGNMENT` kind TRANSFER with the same task ID, a higher generation, a unique new
  session, a fresh branch (expected tip `ABSENT`) created from a verified full SHA, and the superseded sessions,
  branches and PRs to preserve. The successor leaves those untouched, reads their diffs, commits, comments, tests and
  handoffs, continues only the missing work, and its PR becomes the single merge candidate.
- **Nothing was pushed.** Unpushed edits are invisible to every other workspace and count as unknown. Rajan decides
  whether the original writer recovers them or the successor redoes the missing part from a known revision.
- **Returning writer.** A session that was paused, superseded or reset starts read-only and rereads the programme state
  before anything else, even if its local work looks newer. A newer assignment to someone else stops it even if it
  cannot see that assignment's confirmation. If it pushes anyway, that is a late push.

This is a manual coordination process. It cannot block concurrent pushes, recover edits that were never pushed, or
replace a database backup. Technical branch controls are F02. The practical handover drill is F03.

## Record templates

Every writing grant uses the one complete `OWNER ASSIGNMENT` template. Every owner record takes the next owner generation. Agent records keep their assignment's generation. Repeat every field each time. No field is
inherited from an earlier record. Use full SHAs and keep confidential data out.

~~~text
OWNER ACTIVATION
Process: Step 00-C, approved at merge commit <full SHA>, docs/CONTINUITY.md
Guide: docs/FOUNDATION_GUIDE.md at <full SHA>
This Issue is the single coordination thread for F00-F35
Owner generation <n> / writer NONE / no task ACTIVE
Next intended task: <ID> QUEUED (writing starts only with an OWNER ASSIGNMENT)

OWNER ASSIGNMENT
Kind: NEW / RESUME / CORRECTION / TRANSFER
Task ID or batch ID / approved predecessor / predecessor evidence URL
Batch IDs in order, or none: for each ID its permitted work, exclusions and gates
Entry ID (start or restart; checked once at entry) / completed IDs kept, with evidence links (VERIFIED or DONE)
Failed and affected IDs superseded, after a FAIL (else none) / gates already satisfied, with links / pending decisions
Owner generation <next after the latest owner record> / state ACTIVE / confirmed to the session
Writer label and unique session / independent reviewer / contributors excluded from sign-off
Branch: <name> new or existing / starting full SHA / expected remote tip <full SHA or ABSENT>
Current main full SHA / current PR or pending / previous PRs and branches to preserve
Superseded sessions (TRANSFER only, else none)
Permitted files and actions / exclusions / proof required / stop condition

OWNER PAUSE
Task or batch / current ID / owner generation <next> / state PAUSED / writer NONE
Paused session / last verified remote tip / branch / PR
Reason (pause or block) / what may continue read-only / next owner decision

OWNER ACCEPTED
Task or batch / IDs accepted / owner generation <next> / reviewed full SHA / PASS verdict link / reviewer
Accepted for merge as that exact SHA only / residual risks accepted

CLOSE RECORD
Task or batch / owner generation <next> / reviewed SHA / per-ID evidence URLs and CI / residual risks
Independent verdict / owner acceptance / merged SHA or evidence-only decision
Post-merge verification / date / DONE or BLOCKED for each ID / IDs still open in the batch / next eligible ID or batch (not started automatically)

[AGENT <session>] CHECKPOINT
Task / assignment generation (not advanced) / assignment permalink / branch / PR or pending
Batch / derived current ID / last VERIFIED ID / this ID's status, evidence and risks
Inspected full SHA / previous tip <full SHA or ABSENT> / new tip <full SHA or ABSENT; unchanged for evidence-only work>
Checks run on the new tip / pending checks / handoff permalink or pending / PR or pending / exact next action

[AGENT <session>] REVIEW
Task / assignment generation (not advanced) / assignment permalink / tested full SHA / PR / CI link
Proof met, per ID in a batch / known gaps / held decisions / writing now frozen

[AGENT <session>] BLOCKED
Task / assignment generation (not advanced) / assignment permalink / batch and current ID / last verified tip / what blocks / what would unblock

[AGENT <session>] VERDICT PASS or FAIL
Task / assignment generation (not advanced) / assignment permalink / reviewed full SHA / PASS or FAIL per ID / checks run / failed criteria / confirmation of no contribution
~~~

## Recording the approved guide

After Rajan approves and merges F01, the F01 close record names the merge commit and the path
`docs/FOUNDATION_GUIDE.md`. That commit is the approved guide revision. Every later change to the guide needs its own
assignment, review and merge, and its close record names the new revision. The guide stays the only ordered checklist.

## Simulations (hypothetical only)

Every row is an invented example. No assignment, push or review happened. Letters stand for verified full commit SHAs,
`M` is main and `g` is the programme generation.

| # | Scenario | Who may act | Starting SHA → expected tip | Preserve | Stop when |
|---|---|---|---|---|---|
| 1 | CLAUDE writes, limit after push | g2 NEW (after activation g1): `CLAUDE-20270105-a` on new `f99-a`. Pushes A, then B (A advances to B by checkpoint), then hits its limit. | M → ABSENT, then A, then B | `f99-a` and its draft PR | Limit reached. Authority does not move. |
| 2 | Transfer to CODEX-2 | g4 TRANSFER (after g3 PAUSE): `CODEX-2-20270105-b` on new `f99-b`. CODEX-1 reviewer. | B → ABSENT | `f99-a` and its PR untouched | CODEX-2 pushes C and posts REVIEW. |
| 3 | Transfer back to CLAUDE after failed review | CODEX-1 fails C. g5 TRANSFER: new session `CLAUDE-20270106-c` on new `f99-c`. | C → ABSENT | `f99-a`, `f99-b` and their PRs | CLAUDE pushes D with the correction only and posts REVIEW. CODEX-1, who wrote none of A to D and supplied no source, reviews D. Rajan decides. |
| 4 | CODEX-1 implements | A later task, g8 NEW, after g6 `OWNER ACCEPTED` and g7 `CLOSE RECORD` for F99: `CODEX-1-20270107-a`. Reviewer is whichever of CLAUDE or CODEX-2 contributed nothing. | M → ABSENT | Earlier tasks' records | CODEX-1 posts REVIEW. The reviewer reports on that exact SHA. |
| 5 | Missing assignment | Nobody may write. | none | Everything | Immediately. Read-only report to Rajan. |
| 6 | Limit before any push | `CLAUDE-20270105-a` stops before its first push. Nobody writes until Rajan decides. | M → ABSENT (still) | Whatever CLAUDE can still recover locally | The work is unknown. Rajan chooses recovery or a redo from M. |
| 7 | Writer returns after transfer | `CLAUDE-20270105-a` comes back after g4 TRANSFER named CODEX-2. It cannot see Rajan's confirmation to CODEX-2. It may only read. | none | `f99-b` and CODEX-2's work | At once: a newer owner record does not name it, so it does not write. |
| 8 | Late push | `CLAUDE-20270105-a` pushes B2 to `f99-a` after the transfer. | none | B2 stays on `f99-a`. `f99-b` is not touched. | CODEX-2 compares B2 and adds reviewed missing changes only if Rajan agrees. One merge candidate remains. |
| 9 | Failed review, same session | CODEX-1 fails C while `CODEX-2-20270105-b` is still the same live session. g5 CORRECTION names that same session (instead of row 3). | C → C | C and the review notes | CODEX-2 pushes the fix on `f99-b` and posts REVIEW again. A new session would instead be row 3. |
| 10 | Head changes after review | A commit lands on `f99-c` after CODEX-1 passed D. | D → new head | The old verdict as history | The PASS is void. A fresh review of the new head is needed before Rajan decides. |
| 11 | Reviewer-only session | CODEX-1 as reviewer checks out D in its own workspace and runs tests. | D (read-only) | Branch and PR unchanged | It posts its VERDICT with the tested SHA. It never edits or pushes. |
| 12 | Pause between two edits | Under g2, `CLAUDE-20270105-a` edits one file. Before its next edit it rechecks and finds g3 `OWNER PAUSE`. Writer NONE. | A → A (no new push) | `f99-a` at A; the first edit stays local and is reported as unpushed | Before the second edit. Only a confirmed g4 assignment (RESUME for the same session, or TRANSFER) restarts writing. |
| 13 | Conflicting reassignment | Under g2, `CLAUDE-20270105-a` finds g3 `OWNER ASSIGNMENT` TRANSFER naming `CODEX-2-20270105-b`. It cannot see whether Rajan confirmed g3. | A → A | `f99-a` and its PR | At once. It stops, reports, and does not push again. |

### One task end to end

| Step | Event | Writer | Branch · expected tip | Evidence |
|---|---|---|---|---|
| 1 | `OWNER ACTIVATION` g1 | NONE | none | Activation record |
| 2 | `OWNER ASSIGNMENT` g2 NEW for F99, confirmed to the session | `CLAUDE-20270105-a` | `f99-a` · ABSENT | Assignment record, `ls-remote` empty |
| 3 | First push | `CLAUDE-20270105-a` | `f99-a` · A | CHECKPOINT (g2) ABSENT → A, PR pending, then draft PR opened |
| 4 | Second push | `CLAUDE-20270105-a` | `f99-a` · B | CHECKPOINT (g2) A → B, handoff permalink at B |
| 5 | Third push C succeeds, session ends before reporting | `CLAUDE-20270105-a` (no live session) | `f99-a` · B recorded, C on remote | Remote tip C, no CHECKPOINT for C |
| 6 | `OWNER PAUSE` g3, then read-only reconciliation | NONE | `f99-a` · unresolved | B is an ancestor of C, diff in scope, handoff in C names g2 and previous tip B. Report to Rajan. |
| 7 | `OWNER ASSIGNMENT` g4 TRANSFER from verified C, confirmed to CODEX-2 | `CODEX-2-20270105-b` | `f99-b` · ABSENT | Assignment names C as starting SHA and preserves `f99-a` and its PR |
| 8 | CODEX-2 pushes D | `CODEX-2-20270105-b` | `f99-b` · D | CHECKPOINT (g4) ABSENT → D |
| 9 | Old CLAUDE session returns | `CODEX-2-20270105-b` (CLAUDE read-only) | `f99-b` · D | CLAUDE sees g4 does not name it and stops without seeing its confirmation. Any push of its own stays on `f99-a`. |
| 10 | CODEX-2 posts REVIEW on D | NONE (frozen at once) | `f99-b` · D | REVIEW (g4), tested SHA D, CI link |
| 11 | CODEX-1 VERDICT FAIL on D | NONE | `f99-b` · D | VERDICT (g4) with failed criteria |
| 12 | `OWNER ASSIGNMENT` g5 TRANSFER after the failed review, confirmed to the new session | `CLAUDE-20270106-c` | `f99-c` · ABSENT | Starting SHA D, preserve `f99-a`, `f99-b` and their PRs |
| 13 | CLAUDE pushes E, runs the final checks, posts REVIEW | NONE after REVIEW | `f99-c` · E | CHECKPOINT (g5) ABSENT → E, REVIEW (g5) with tested SHA E and CI link |
| 14 | CODEX-1 VERDICT PASS on E | NONE | `f99-c` · E | VERDICT (g5). CODEX-1 wrote nothing in A to E |
| 15 | `OWNER ACCEPTED` g6 for E, Rajan merges, post-merge check | NONE | main · merge commit F | Acceptance names E. A new commit after E would void it. |
| 16 | `CLOSE RECORD` g7 DONE | NONE | none | Merged SHA F and the post-merge check. The next assignment is g8 at the earliest. F100 is not started automatically. |

### First push not reported

| Step | Event | Writer | Branch · expected tip | Evidence |
|---|---|---|---|---|
| 1 | `OWNER ASSIGNMENT` g2 NEW, branch `f98-a` new, starting SHA M, confirmed to the session | `CLAUDE-20270108-a` | `f98-a` · ABSENT | Assignment record, successful `ls-remote` returns no branch |
| 2 | First push A succeeds, then the session ends. No CHECKPOINT and no PR exist. | `CLAUDE-20270108-a` (no live session) | `f98-a` · ABSENT recorded, A on remote | Remote tip A only |
| 3a | The same session returns, can show A locally, and g2 is still the latest owner record | `CLAUDE-20270108-a` | `f98-a` · A after its check | M is an ancestor of A, diff M..A in scope, handoff in A names g2, the session and previous tip ABSENT, and records the successful pre-push lookup that found no `f98-a`. It posts CHECKPOINT ABSENT → A with PR `pending`, then opens the draft PR. |
| 3b | Instead, a replacement session `CLAUDE-20270109-b` finds A | NONE | `f98-a` · unresolved | It runs the same comparison read-only, preserves `f98-a`, reports, and waits for Rajan's new assignment. |
| 3c | Instead, the handoff in A has no record of the pre-push lookup, or the lookup is recorded as failed or unclear. No other record mentions `f98-a`. | NONE | `f98-a` · unresolved | Having no earlier record of `f98-a` proves nothing. Even the same session stays read-only, preserves `f98-a`, reports the missing evidence and waits for Rajan's decision. |

### One batch end to end

Hypothetical batch B9 with invented IDs F91 to F95. F93 has a gate: owner approval of a design.

| Step | Event | Writer | Branch · expected tip | Evidence |
|---|---|---|---|---|
| 1 | `OWNER ASSIGNMENT` g8 NEW for B9 (F91 to F95, work, exclusions and gates per ID), confirmed | `CLAUDE-20270110-a` | `b9-a` · ABSENT | Assignment record, successful `ls-remote` returns no branch |
| 2 | F91 is evidence-only. Proof passes | `CLAUDE-20270110-a` | `b9-a` · ABSENT | CHECKPOINT (g8) F91 VERIFIED: inspected M, tip ABSENT → ABSENT, handoff and PR pending, evidence links, no commit |
| 3 | F92 first push A, proof passes | `CLAUDE-20270110-a` | `b9-a` · A | CHECKPOINT (g8) ABSENT → A, F92 VERIFIED, handoff lists F91 and F92 |
| 4 | F93 needs Rajan's approval of a design | NONE (frozen) | `b9-a` · A | BLOCKED (g8) current ID F93, waits for owner approval |
| 5 | `OWNER ASSIGNMENT` g9 TRANSFER from A with the approval linked, confirmed to CODEX-2 | `CODEX-2-20270111-b` | `b9-b` · ABSENT | Starting SHA A, entry ID F93, F91 and F92 kept with links, F93 gate satisfied, `b9-a` preserved |
| 6 | F93, F94, F95 pushed as B, C, D, each proof passes | `CODEX-2-20270111-b` | `b9-b` · D | CHECKPOINT (g9) per push, each ID VERIFIED |
| 7 | REVIEW on D | NONE (frozen) | `b9-b` · D | REVIEW (g9) with proof per ID |
| 8 | CODEX-1 VERDICT on D | NONE | `b9-b` · D | PASS for F91 to F95, one line of evidence each |
| 9 | `OWNER ACCEPTED` g10 for D, Rajan merges, post-merge check | NONE | main · merge E | Acceptance names D and the five IDs |
| 10 | `CLOSE RECORD` g11 | NONE | none | F91 to F95 DONE, each with its evidence link. B10 is not started automatically. |

### A batch resumed before its first push

Hypothetical, with the real B01 IDs but invented sessions, letters and links. M is main. The "Current ID" column is
the derived value after each step.

| Step | Event | Writer | Branch · expected tip | Current ID | Evidence |
|---|---|---|---|---|---|
| 1 | `OWNER ASSIGNMENT` g20 NEW for B01, entry ID F02, starting SHA M, confirmed | `CLAUDE-20270201-a` | `b01-a` · ABSENT | F02 (entry check passes) | Successful `ls-remote` returns no branch |
| 2 | F02 is evidence-only: repository rules read | `CLAUDE-20270201-a` | `b01-a` · ABSENT | F03 | CHECKPOINT (g20) F02 VERIFIED: inspected M, tip ABSENT → ABSENT, settings evidence permalink, handoff and PR pending |
| 3 | F03 needs Rajan's approval of the disposable drill | NONE (frozen) | `b01-a` · ABSENT | F03 | BLOCKED (g20) current ID F03, waits for owner approval |
| 4 | Rajan approves and posts `OWNER ASSIGNMENT` g21 RESUME for the same session, confirmed | `CLAUDE-20270201-a` | `b01-a` · ABSENT | F03 (entry check passes) | Same starting SHA M, entry ID F03, F02 kept with its link, F03, F04 and F06 gates satisfied with links. A fresh lookup still finds no branch |
| 5 | The drill runs on its own branches `drill/f03-*`, never on `b01-a` | `CLAUDE-20270201-a` with the drill sessions | `b01-a` · ABSENT | F04 | CHECKPOINT (g21) F03 VERIFIED: inspected drill SHAs, B01 tip ABSENT → ABSENT |
| 6 | Same session, same g21: F04 first edit, then first push A | `CLAUDE-20270201-a` | `b01-a` · A | F04 until verified | Rechecks derive F04 from F02 (kept) and F03 (g21); the entry ID F03 is not compared again. Pre-push lookup evidence in the first handoff, CHECKPOINT (g21) ABSENT → A |
| 7 | F04 proof passes | `CLAUDE-20270201-a` | `b01-a` · A | F05 | CHECKPOINT (g21) F04 VERIFIED on A |

### Correction after a failed review

Hypothetical, continuing the example above.

| Step | Event | Writer | Branch · expected tip | Current ID | Evidence |
|---|---|---|---|---|---|
| 1 | F05 and F06 pushed as B and C, each VERIFIED | `CLAUDE-20270201-a` | `b01-a` · C | none (scope complete) | CHECKPOINTs (g21): F02 to F06 all VERIFIED |
| 2 | REVIEW on C | NONE (frozen) | `b01-a` · C | none | REVIEW (g21) with proof per ID |
| 3 | Reviewer VERDICT on C: F05 FAIL, the others PASS. F06's profile checks rely on F05's start-up checks | NONE | `b01-a` · C | none | VERDICT (g21). The FAIL grants no writing |
| 4 | `OWNER ASSIGNMENT` g22 CORRECTION for the same live session, confirmed | `CLAUDE-20270201-a` | `b01-a` · C | F05 (entry check passes) | Starting SHA and expected tip C. Failed F05, affected F06, entry ID F05, F02 to F04 kept with links, gates linked |
| 5 | F05 fixed and pushed as D | `CLAUDE-20270201-a` | `b01-a` · D | F06 | CHECKPOINT (g22) C → D, F05 VERIFIED. The g21 CHECKPOINTs for F05 and F06 stay as history |
| 6 | F06 rechecked against D: dependency and proof rerun, no change needed | `CLAUDE-20270201-a` | `b01-a` · D | none (scope complete) | CHECKPOINT (g22) F06 VERIFIED evidence-only: inspected D, tip D → D |
| 7 | REVIEW on D | NONE (frozen) | `b01-a` · D | none | REVIEW (g22). The PASSes on C are void for D; a fresh VERDICT on D covers F02 to F06. B02 does not start |

### Closing B06 and F35

Hypothetical.

| Step | Event | Writer | Evidence |
|---|---|---|---|
| 1 | B06 assignment covers F30 to F34 only | named session | F35 is listed as excluded until its own assignment |
| 2 | F30 to F34 VERIFIED, REVIEW, VERDICT PASS per ID, `OWNER ACCEPTED`, merge, `CLOSE RECORD` | NONE after REVIEW | F30 to F34 DONE; every earlier ID already DONE. F35 does not start |
| 3 | Rajan posts a separate confirmed assignment for F35 on the final main revision | independent reviewer who contributed to none of F00 to F34 | Review of all close records on that exact revision |
| 4 | Reviewer posts its VERDICT; Rajan accepts or holds the foundation in writing | NONE | `CLOSE RECORD` for F35. No business work or release starts automatically |
