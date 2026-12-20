# Step 00-C · Collaboration & Project Continuity

This is the shared working procedure for Cursor (CURSOR), Claude Duet (CLAUDE), CODEX-1 and CODEX-2.
A new session must be able to continue from GitHub alone, with no private chat history.

**Owner decision effective 21 December 2026 (IST).** Use the four roles below for new and continuing work.
Keep the simplified process from F01-B. Past authorship, reviews, handoffs and Issue #38 remain historical evidence.
No new coordination thread, generation number or confirmation step is required.

Each policy has one home. Link to it, never copy it.

| Policy | Where it lives |
|---|---|
| The ordered steps F00 to F35, the six batches, their gates and proof, and the Definition of DONE | [Foundation Guide](FOUNDATION_GUIDE.md) |
| Proposed B07–B12 after F35 and separate owner adoption | [Next batches](NEXT_BATCHES.md) |
| Updating the owner's PC after a verified merge | [Owner pull](#owner-pull) |
| Roles, the workflow, checkpoints, review, interruption and handover | This file |
| The fields of the handoff file kept on each branch | [Handoff template](HANDOFF.md) |
| Short checklist for every session | [AGENTS.md](../AGENTS.md), with a pointer in [CLAUDE.md](../CLAUDE.md) |
| The locked six levels, G1 to G7, Head Office and views | [CLAUDE.md](../CLAUDE.md), [ARCHITECTURE.md](ARCHITECTURE.md), [OPERATIONAL_VIEWS.md](OPERATIONAL_VIEWS.md) |


## The workflow

**Work in GitHub-connected cloud environments. One developer and one active batch across the entire repository.**

### Four agent roles

| Agent | Responsibility |
|---|---|
| Cursor (CURSOR) | Primary developer. Implement, test, correct and push the assigned change. |
| Claude Duet (CLAUDE) | Alternate developer. Implement only when selected as the sole writer. May review a candidate it did not help write. |
| Codex Account 1 (CODEX-1) | Review, documentation, planning and assignment of the next approved task. No implementation or coding fixes. |
| Codex Account 2 (CODEX-2) | Same duties and limits as CODEX-1. Either account can start or resume this work. |
| Owner (Rajan) | Selects reviewers, decides owner gates and alone decides merges and releases. |

- **Fixed branches.** Cursor writes only to `cursor` and Claude Duet only to `duet` for new development.
  Only one branch may be active. Never write to the other agent's branch. See [branch rules](#cloud-branches).
- **Codex coordination.** The active Codex account can check evidence, consolidate corrections, prepare documentation
  and assign the next eligible ID to Cursor or Claude within the approved queue. Assignment respects Rajan's choices,
  the current developer, dependencies, holds and owner gates. It does not transfer branch ownership.
  A separate documentation-only assignment from Rajan permits Codex to publish that documentation on its own
  branch. For that PR only, the *Current developer* line identifies the documentation author. Its author cannot
  approve that PR. This grants no write access to the implementation being reviewed.
- **One independent PASS is sufficient.** For a Cursor-only candidate, Rajan may choose CODEX-1, CODEX-2 or
  Claude Duet alone. If Claude wrote any part, including a correction or takeover, select an eligible Codex account.
  For a Codex-authored documentation PR, Claude or the other eligible Codex account can review.
  Rajan may request one or two additional opinions from eligible reviewers for his own assurance. No second
  approval is required. Resolve reported failures under [Review](#review) regardless of who found them.
- **One Codex account at a time.** Use the account Rajan selects or the available one. Do not repeat a completed
  review on an unchanged SHA because accounts changed. Only give separate Codex opinions at Rajan's explicit
  request, in sequence. Use the [handover rules](#interruption-and-handover) for unfinished checks.
- **No self-approval.** Anyone who contributed commits to the candidate is ineligible to approve it, even after
  changing roles or sessions. Planning, review comments or task instructions alone do not disqualify a reviewer.
- **Reviewers** test in isolated cloud workspaces or use GitHub CI evidence and publish the technical verdict as a PR review or comment with a
  session label. They do not edit tracked files, push to the candidate or change its PR description.
- **Approvals.** GitHub required approvals stay at zero. The internal technical review is still mandatory before a
  merge.
- **Rajan decides.** Rajan alone merges, decides any release, and gives the owner decisions named in the guide's
  gates. An answer from Rajan in his chat with the developer or in the PR is enough; record it, with its date, in the
  handoff and the PR description. No extra confirmation or record is needed.
- **Sessions.** A session label is `<agent label>-<YYYYMMDD>-<short suffix>`, for example `CLAUDE-20270105-a`. Labels
  name sessions in commits, handoffs and verdicts. They are not separate GitHub identities.

## Cloud branches

| Responsible agent | Persistent GitHub branch | Pull request direction |
|---|---|---|
| Cursor | `cursor` | `cursor` → `main` |
| Claude Duet | `duet` | `duet` → `main` |

Use GitHub as the shared record. All agents work via GitHub or isolated cloud sessions, including tests,
review, documentation and corrections. Never use Rajan's PC, D: drive, local database or local Git checkout.
Database tests use a separate disposable database per cloud session with synthetic data. If the service cannot push
to the exact assigned branch or open the correct PR, stop and report the limitation. Do not substitute a
generated branch, use a local fallback or give a cloud agent production access.

These branches were created at main `20e7faafa35d9c5c7198d0f63e4061a7f825512f`.
Use this policy after its merge and green main CI, from 21 December 2026 IST. Read current main before
using either branch. Creation of a branch assigns no work. Read policy from current main even if your branch is behind. Open PRs #45, #46 and this documentation PR #47
keep their original branches and scope. Only one implementation PR may receive work, including corrections.
Keep other existing implementation PRs on hold. Do not copy them onto the new branches. For legacy PRs,
confirm the sole eligible writer and the original branch before resuming. An old Codex implementation label
is historical and cannot assign coding under this policy. A documentation-only PR grants no implementation role.

### One developer at a time

- The repository has one active developer in total. Cursor is primary. Claude Duet may be selected instead.
  A spare branch, available usage, a pending owner decision or a long CI run never permits a second developer.
  Read-only review and planning do not grant write access to a candidate.
- Before assigning work, check the active PR, handoff, last accepted main and owner decisions. Record the
  selected developer, priority, prerequisites, scope, exclusions, proof and next action in the existing assignment
  and PR. Only the selected session may edit, test as developer or push. Leave the other branch idle.
- Work on the first eligible item of the approved queue. Secure recoverability, data integrity and access before
  dependent functionality. A failed safety check or prerequisite takes priority over new work. Mark the item
  BLOCKED and report what will unblock it. No jumping to another batch. An urgent fix outside scope needs
  Rajan to pause the current work and choose the single replacement task. Recheck affected evidence on return.
- Keep the batch reserved through review, corrections, Rajan's merge and verified green main. Do not open
  the next implementation PR during that time. Follow the [F00–F35 queue](FOUNDATION_GUIDE.md#ordered-queue).
  The [next six batches](NEXT_BATCHES.md) remain a proposal until explicitly adopted after F35.

## Continuity lives in GitHub

For a new batch, start only on a single explicit assignment to one named session. An idle agent or a
prompt containing just the rules is never a second assignment. Before the first edit check all open PRs
and the latest owner instruction. If two sessions appear active, stop both and resolve ownership with Rajan.
After the first push record the assignment in the PR. When pausing, mark the PR as on hold and leave the
last verified full SHA and next unfinished item visible. An old developer label alone cannot reactivate a PR.

Use the assigned branch, commits, draft PR and `docs/handoffs/<batch ID>.md` from the [template](HANDOFF.md).
The PR description begins with `Current developer: <session label> since <UTC time>`. Record the assignment,
main base SHA, latest pushed full SHA, prerequisite evidence, checks, next action and blockers. Keep previous authorship.
The handoff records the previous pushed SHA because a commit cannot contain its own SHA. No extra issue required.

## Develop

1. **Start or resume.** Read current main instructions and the assignment. Verify the remote branch name and
   tip, all open PRs, sole ownership and main CI. For a new task the branch must be idle, its previous work merged and verified
   (or unused), and its tip equal to or an ancestor of current main. Fast-forward only your branch to green main.
   Verify equality before editing. If missing, diverged, carrying unmerged work or already assigned, stop and
   reconcile. Never reset it. With a confirmed assignment, push the first scoped checkpoint and immediately open a
   separate draft PR from your branch to main. For an existing task resume its PR and verified tip without
   reinitialising. If interrupted before PR creation, verify the pushed checkpoint, assignment and handoff first.
2. **Work through the IDs in the approved guide's displayed order.** Do not sort by number. The current ID is the first ID of the batch that is not yet VERIFIED, DONE or
   PENDING with an accepted risk in the handoff (states are in the
   [guide](FOUNDATION_GUIDE.md#one-task-at-a-time)). When its proof passes, mark it VERIFIED, awaiting review, with
   its evidence, and go on to the next ID without asking again. Evidence-only IDs, such as reading a setting, need no
   code change; record the evidence in the handoff.
3. **Gates.** Where the guide names an owner decision for an ID, ask Rajan once, record his answer, and continue. Until
   he answers, stay on the current item and pause at the gate. A permanent restriction (live data, deployment, credentials,
   repository settings) is never done by an agent; Rajan does it and the agent records the result.
4. **Before each edit and push** verify assignment, remote branch, PR target, ownership and expected full SHA.
   Before the first PR use the named assignment and verified starting tip. Afterwards the *Current developer*
   line must name your session and the remote tip must match your last verified push. Recheck sole ownership across the repository. On disagreement stop and [reconcile](#reconciliation-read-only).

## Checkpoints

- Commit each coherent change together with the updated handoff file.
- Push about every 15 to 20 minutes of active work, before long checks and before breaks. Push normally, never forced.
  Only a verified GitHub push is a checkpoint.
- After each push, check that the cloud checkout and remote full SHA match, and update the PR description with the new SHA,
  checks run and next step.

## Review

1. When each pre-merge ID is VERIFIED (F30–F34 for B06, F86–F94 for B12 if adopted), excluding approved PENDING items, push the last checkpoint,
   confirm CI is green, mark the PR ready for review and name the tested full SHA.
2. The reviewer reads the PR, the handoff, the diff and the CI, runs any check it needs, and publishes one verdict on
   the PR for that exact full SHA. Record PASS or FAIL for each pre-merge ID. A PENDING ID gets no PASS or FAIL; the verdict lists it as
   PENDING with its accepted risk.
3. **On FAIL** the failed IDs, and any later IDs whose work or proof depends on them, go back from VERIFIED to open.
   The developer fixes them on the same branch and PR and re-verifies each one in order; the other IDs stay VERIFIED.
   The developer then asks for review again. No new approval from Rajan is needed.
4. A new commit voids an earlier PASS. The reviewer reviews the new head, and the new verdict covers every ID in the
   PR.

## Merge

1. **Queue one PR.** Rajan selects the first eligible PR. Freeze its head during final review. Confirm the latest
   green main is an ancestor of that head, no unresolved findings or conflicts remain, all required checks passed
   and one eligible independent reviewer recorded PASS on that exact full SHA. Recheck base and head immediately
   before merging. If either moved, re-evaluate before proceeding. Only Rajan merges into main. For `cursor`
   and `duet` choose **Create a merge commit**, keep the branch, and avoid squash, rebase or auto-merge.
   This preserves ancestry for [long-running branches](https://docs.github.com/en/pull-requests/collaborating-with-pull-requests/incorporating-changes-from-a-pull-request/about-pull-request-merges).
2. **Verify main.** The developer checks the actual merge commit, reviewed contents, both parents for these
   persistent branches and green post-merge CI on that commit. Record evidence on the merged PR. Only then mark
   its VERIFIED work DONE. PENDING stays PENDING. Only the next assigned developer fast-forwards its own idle branch before reuse. Give Rajan the [owner pull](#owner-pull) details.
   Failed or pending main checks block further merges, dependent work and new starts. Report failures to Rajan.
   A recovery fix needs a separately reviewed PR. Never bypass the checks or erase branch history.
3. **Refresh a resumed PR.** If main changed, the sole active developer brings verified main into the
   assigned branch, preserving all commits. Use a normal merge of main **into the writer's own branch** when it
   has unique commits. This is the allowed sync direction, never a merge into main or from the peer branch.
   Stop on an ownership conflict, resolve agreed conflicts on that branch and push normally. Check the entire
   remaining diff against main, run combined regression tests for both changes and all required CI, update
   the handoff and request fresh independent PASS for the new head. Repeat steps 1–2. If sync leaves no diff,
   report it instead of merging an empty PR. Never reuse a stale PASS.

4. **B06** stays one PR. It is reviewed and merged once F30 to F34 are VERIFIED, and merged main and its post-merge CI
   are checked as above. The developer then waits for Rajan's instruction for F35. F35 is an evidence-only review of
   the merged revision: the reviewer publishes the F35 verdict on the same B06 PR, naming the merged main full SHA and
   listing every PENDING ID with its risk. Rajan's written decision to accept or hold the foundation closes F35. There
   is no separate F35 PR. No later programme starts automatically.
5. **B12 if adopted.** Prepare the F95 decision pack before review. Record the owner decision on the same PR
   after verifying merged main. Never count F95 as passed by a reviewer or by the merge alone. A HOLD keeps
   the release blocked. No deployment follows automatically.

## Owner pull

**GitHub first.** The active developer pushes only to the assigned branch. The PR targets `main` directly.
Rajan merges after final independent PASS and successful required checks. There is no preliminary transfer
or direct push to main. After successful post-merge verification, publish the merged PR link, reviewed head,
verified **main commit** and its green CI link on the merged PR. The reviewed branch head and merged main
commit can differ. Give Rajan the latter for his PC. If CI is pending, failed or cancelled, hold the update.

**Only Rajan updates his local copy.** No agent, workflow or deployment job may write to his computer.
The final pull is a separate owner action after each verified merge. It brings GitHub main to the PC.
Never pull `cursor`, `duet` or an unmerged PR into the owner's checkout. Do not push from the PC.

1. In the intended checkout, confirm `origin` points to `rajansoft1991/SPJ_GROUP_DUET`, the current branch
   is `main` and no merge or rebase is in progress. Inspect `git status --porcelain --untracked-files=all`.
   If there are edits, untracked work, unexpected local commits or a different branch, stop and preserve them.
   Never clean, reset, switch, discard, stash or overwrite automatically. Keep private settings and data safe.
2. Use a two-step pull so the exact commit can be checked. Run `git fetch origin refs/heads/main`, then
   `git rev-parse FETCH_HEAD`. It must equal the full verified main SHA from the merged PR. If main advanced,
   wait for the latest reviewed merge and its own green main checks. If HEAD is already that SHA, only verify.
3. Otherwise, confirm `git merge-base --is-ancestor HEAD <verified-main-SHA>` succeeds. Replace the placeholder
   with that exact full commit ID. If ancestry fails, stop. Update with
   `git merge --ff-only --no-overwrite-ignore <verified-main-SHA>`. Stop on any error and preserve the checkout.
   This applies the [verified fetch](https://git-scm.com/docs/git-fetch) as a
   [fast-forward](https://git-scm.com/docs/git-merge) without creating a local merge commit.
4. Verify `git rev-parse HEAD` matches the approved main SHA and the tree is clean. Rajan can confirm the
   SHA in the existing PR or chat. Record `LOCAL VERIFIED` only on that confirmation. Otherwise report
   `LOCAL PENDING` or `LOCAL BLOCKED` with a reason. Do not claim the PC is current from GitHub evidence.
   If main advanced during the update, report the actual PC SHA and check the new target separately.

Keep GitHub completion and PC status separate. A pull updates source files only. It does not authorise
database migration, data replacement, build, restart, deployment or another batch. No extra commit is
needed to record the owner result.

## Interruption and handover

- **Developer limit or change.** Pause the affected assignment. Keep its PR, head and evidence. A different
  session of the same agent verifies the assignment, PR head, remote tip, handoff and CI, confirms the previous
  session stopped, then records its own *Current developer* line, UTC time and starting SHA before editing.
  Its first checkpoint continues that history. A superseded session must stop and never push stale work.
  If ownership is unclear, both stop and ask Rajan. On a change between agents, freeze the previous head.
  Only after Rajan selects the successor and the previous session stops may the successor resume the same task.
  Preserve the old PR, history and authorship. Never push to another agent's branch. If continuation needs a
  different branch, agree the transfer with Rajan first, link the verified checkpoint and mark the old PR
  superseded before opening the replacement. Only one candidate may advance. Repeat CI and independent review.
  The replacement may import only the explicitly authorised, frozen checkpoint, with original authorship,
  into its own clean branch based on verified main. Compare the complete transferred diff, link both PRs and
  preserve prior findings. Never merge the old PR too. If the checkpoint cannot be verified, stay paused.
- **Unpushed work** cannot be assumed recoverable. Report the last verified push, unfinished checks and any
  missing changes. Do not mark an interrupted task complete.
- **Review or planning handover.** If CODEX-1 reaches its limit, CODEX-2 continues, and vice versa. Follow
  Rajan's choice when specified. Use the existing PR and handoff, including the last reviewed full SHA, evidence,
  open findings and next unchecked item. The successor verifies the remote head, reuses evidence that still applies
  and finishes unchecked or affected work. Treat missing evidence as unverified. A new head needs a new verdict.
  Changing the reviewer does not change the developer or require a second review. Reviewers leave progress on
  the PR when needed. The developer carries that reference into the next handoff without a commit just for rotation.

### Reconciliation (read-only)

When the remote tip, the PR head, the SHA in the PR description or the handoff disagree, for example after an
interrupted push or a description that was not updated, first compare them without changing anything:

- **Push interrupted before it landed.** The remote tip still equals the last pushed SHA and the PR description agrees.
  The still-assigned cloud session rechecks ownership and retries a normal push if its work survives.
- **Push landed, description not updated.** The SHA in the PR description is an ancestor of the remote tip, the
  newer commits stay inside the batch scope, and their handoff names the developer who was current then and gives a
  previous SHA in that chain. Treat the remote tip as the recorded state, update the PR description, and continue (a
  successor uses it as its starting point).
- **PR head not yet updated.** If the remote tip and the PR head differ only for a moment, read both again.
- **Anything else** (an unrelated or rewritten history, a commit outside the batch scope, a handoff naming an agent that
  was not developer, or two agents both pushing) stops all writing; ask Rajan.

## Rules that always apply

- Never push or merge into main, force push, rewrite pushed history or delete branches. Rajan alone merges PRs.
- All required checks (including `Backend` and `Frontend`) must pass on the head that is reviewed and merged, and post-merge main CI must be green
  before the next batch starts. Report every failed or skipped check.
- Use synthetic data only. Never commit secrets, passwords, tokens, real business data, backups, local settings or
  build output. Never touch live data, deployment, credentials or repository settings.
- Preserve the locked architecture: the six levels in order, G1 to G7 including G6a and G6b, the optional Head Office
  with at most one active, views 04, 05 and 07, and the Business / Modules navigation.
- Change only what the current batch needs. Never start an ID outside the current batch.

## F28 staging deferral

On 18 December 2026 Rajan chose to proceed with F29 and later B06 without a staging URL. F28 stays PENDING for development only. The risk is unverified browser, ingress, cookie and cache behaviour on the deployed topology. Record that risk without a PASS or FAIL. Do not release to production until an owner-approved HTTPS staging run with synthetic data and independent review closes F28. Use [the F28 checklist](F28_BROWSER_INGRESS.md). F29 does not stand in for staging. The normal final PR review, owner merge and green main CI still apply before B06. Carry both open risks into F35 if still pending.

## F02 branch protection: pending, owner-accepted risk

F02 is **PENDING, not VERIFIED**. Rajan deferred the GitHub branch protection on 16 December 2026 and accepted the
risk. Evidence read on 16 December 2026 at main `880c32d22052b160d013c359a14264f742709b5f`: main has no branch
protection and no rulesets, so GitHub itself does not block direct pushes, force pushes or deletion of main; every
agent works through one GitHub identity, so GitHub cannot tell agents apart or enforce independent approvals; CI runs
on every pull request and on pushes to main.

Until F02 is done, "no direct push to main" and "no force push" are workflow rules that every agent follows; GitHub
does not enforce them. F02 is excluded from every PASS or FAIL verdict while it is PENDING. It does not block F03 to
F06, the B01 review and merge, or the later batches; B01 continues from F03, and F02 stays PENDING after the B01
merge. It becomes VERIFIED only when Rajan applies the protection and an agent reads the effective rules and records
them; until then the F35 verdict lists it and Rajan decides on the risk there.

## Example and agent prompts

If Cursor finishes a batch, Duet waits while it is reviewed, corrected and merged. After green main and
verified contents, Rajan may keep Cursor or select Duet for the next eligible batch. A change of developer
is optional. A review assignment alone never starts development.

### Cursor prompt

> You are the primary developer.
> Use the cloud and GitHub only for rajansoft1991/SPJ_GROUP_DUET. No local PC work. Read AGENTS.md, CLAUDE.md,
> docs/CONTINUITY.md, the applicable guide on current main and open PRs. These rules alone assign no task.
> Before writing, confirm you alone are assigned, Claude Duet is idle as developer and earlier gates are met.
> State the batch, first unfinished ID, required evidence, branch and full starting SHA. Stop if unclear.
>
> For new work fast-forward only `cursor` to verified green main. Push only to `cursor` and open one draft
> PR from `cursor` to `main` after the first checkpoint. Resume existing work only under the handover rules.
> Use docs/FOUNDATION_GUIDE.md for F00–F35 and docs/NEXT_BATCHES.md only after F35 acceptance and owner adoption.
> Follow the displayed order, one ID at a time. Use synthetic tests. Push handoff and progress every 15–20
> minutes and before pauses. Verify the remote SHA and record checks, risks and next action on the PR.
>
> Obtain green CI and one PASS from an eligible Codex account or Claude Duet, if independent on the exact head.
> Fix findings on the same PR. Refresh from main if it moves. Retest and request fresh review after changes.
> Only Rajan merges. Then verify the merged contents and green main CI. Send Rajan the exact main SHA and
> owner-pull instructions. Leave local status pending until he confirms. Never force push, write to main,
> merge a PR, deploy or start another batch while waiting.

### Claude Duet prompt

> You are the alternate developer. If assigned review only, inspect the named PR read-only, report evidence on the exact head and stop. Never approve your own work.
> Use the cloud and GitHub only for rajansoft1991/SPJ_GROUP_DUET. No local PC work. Read AGENTS.md, CLAUDE.md,
> docs/CONTINUITY.md, the applicable guide on current main and open PRs. These rules alone assign no task.
> Before writing, confirm you alone are assigned, Cursor is idle as developer and earlier gates are met.
> State the batch, first unfinished ID, required evidence, branch and full starting SHA. Stop if unclear.
>
> For new work fast-forward only `duet` to verified green main. Push only to `duet` and open one draft
> PR from `duet` to `main` after the first checkpoint. Resume existing work only under the handover rules.
> Use docs/FOUNDATION_GUIDE.md for F00–F35 and docs/NEXT_BATCHES.md only after F35 acceptance and owner adoption.
> Follow the displayed order, one ID at a time. Use synthetic tests. Push handoff and progress every 15–20
> minutes and before pauses. Verify the remote SHA and record checks, risks and next action on the PR.
>
> Obtain green CI and one PASS from an independent Codex account on the exact head.
> Fix findings on the same PR. Refresh from main if it moves. Retest and request fresh review after changes.
> Only Rajan merges. Then verify the merged contents and green main CI. Send Rajan the exact main SHA and
> owner-pull instructions. Leave local status pending until he confirms. Never force push, write to main,
> merge a PR, deploy or start another batch while waiting.
