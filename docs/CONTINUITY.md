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
| Roles, the workflow, checkpoints, review, interruption and handover | This file |
| The fields of the handoff file kept on each branch | [Handoff template](HANDOFF.md) |
| Short checklist for every session | [AGENTS.md](../AGENTS.md), with a pointer in [CLAUDE.md](../CLAUDE.md) |
| The locked six levels, G1 to G7, Head Office and views | [CLAUDE.md](../CLAUDE.md), [ARCHITECTURE.md](ARCHITECTURE.md), [OPERATIONAL_VIEWS.md](OPERATIONAL_VIEWS.md) |


## The workflow

**Work in GitHub-connected cloud environments. Up to two independent batches, one writer per branch, one merge at a time.**

### Four agent roles

| Agent | Responsibility |
|---|---|
| Cursor (CURSOR) | Primary developer. Implement, test, correct and push the assigned change. |
| Claude Duet (CLAUDE) | Second developer. Implement a separate approved assignment. May review a candidate it did not help write. |
| Codex Account 1 (CODEX-1) | Review, documentation, planning and assignment of the next approved task. No implementation or coding fixes. |
| Codex Account 2 (CODEX-2) | Same duties and limits as CODEX-1. Either account can start or resume this work. |
| Owner (Rajan) | Selects reviewers, decides owner gates and alone decides merges and releases. |

- **Fixed branches.** Cursor writes only to `cursor` and Claude Duet only to `duet` for new development.
  Each has one active session and at most one open implementation PR to `main`. Never push to the other
  branch or combine the two assignments in one PR. See [branch rules](#cloud-branches).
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
using either branch. Creation of a branch assigns no work. Open PRs #45, #46 and this documentation PR #47
keep their original branches and scope until closed. Their assigned writers may finish them in the cloud on
those branches only. Count active implementation work on existing PRs toward the same two-developer maximum.
Do not copy their work onto the new branches. An authorised Codex documentation PR stays separate.

### Decide what can run together

- The active Codex or Rajan names each approved task, responsible agent, prerequisites, files and interfaces in
  scope, exclusions, tests and intended merge order. Check all open PRs, including the other agent's scope.
  Keep separate handoff files. One writer per assignment. No speculative work from a future batch.
- Two assignments may run together only if each can pass and ship independently against current main.
  No shared edits or competing changes to schemas, migration numbers, API contracts, access rules, generated
  files, dependencies or deployment configuration. If overlap emerges, pause the affected work and resolve
  ownership before proceeding. A clean Git diff alone does not prove compatibility.
- A dependency waits until its prerequisite is reviewed, merged and verified on green main. An independent
  portion needs its own explicitly assigned scope before it can proceed. Never base work on the other open PR.
  The [F00–F35 queue](FOUNDATION_GUIDE.md#ordered-queue) stays sequential. No gate, F35 decision or future
  batch is authorised by this rule.

## Continuity lives in GitHub

Use the assigned branch, commits, draft PR and `docs/handoffs/<batch ID>.md` from the [template](HANDOFF.md).
The PR description begins with `Current developer: <session label> since <UTC time>`. Record the assignment,
main base SHA, latest pushed full SHA, peer PR or none, checks, next action and blockers. Keep previous authorship.
The handoff records the previous pushed SHA because a commit cannot contain its own SHA. No extra issue required.

## Develop

1. **Start or resume.** Read current main instructions and the assignment. Verify the remote branch name and
   tip, all open PRs and main CI. For a new task the branch must be idle, its previous work merged and verified
   (or unused), and its tip equal to or an ancestor of current main. Fast-forward only your branch to green main.
   Verify equality before editing. If missing, diverged, carrying unmerged work or already assigned, stop and
   reconcile. Never reset it. With a confirmed assignment, push the first scoped checkpoint and immediately open a
   separate draft PR from your branch to main. For an existing task resume its PR and verified tip without
   reinitialising. If interrupted before PR creation, verify the pushed checkpoint, assignment and handoff first.
2. **Work through the IDs in order.** The current ID is the first ID of the batch that is not yet VERIFIED, DONE or
   PENDING with an accepted risk in the handoff (states are in the
   [guide](FOUNDATION_GUIDE.md#one-task-at-a-time)). When its proof passes, mark it VERIFIED, awaiting review, with
   its evidence, and go on to the next ID without asking again. Evidence-only IDs, such as reading a setting, need no
   code change; record the evidence in the handoff.
3. **Gates.** Where the guide names an owner decision for an ID, ask Rajan once, record his answer, and continue. Until
   he answers, work only on what does not depend on it. A permanent restriction (live data, deployment, credentials,
   repository settings) is never done by an agent; Rajan does it and the agent records the result.
4. **Before each edit and push** verify assignment, remote branch, PR target, ownership and expected full SHA.
   Before the first PR use the named assignment and verified starting tip. Afterwards the *Current developer*
   line must name your session and the remote tip must match your last verified push. Recheck for overlap with
   other work. On disagreement stop and [reconcile](#reconciliation-read-only).

## Checkpoints

- Commit each coherent change together with the updated handoff file.
- Push about every 15 to 20 minutes of active work, before long checks and before breaks. Push normally, never forced.
  Only a verified GitHub push is a checkpoint.
- After each push, check that the cloud checkout and remote full SHA match, and update the PR description with the new SHA,
  checks run and next step.

## Review

1. When every ID in the PR is VERIFIED (in B06, F30 to F34), apart from any PENDING ID, push the last checkpoint,
   confirm CI is green, mark the PR ready for review and name the tested full SHA.
2. The reviewer reads the PR, the handoff, the diff and the CI, runs any check it needs, and publishes one verdict on
   the PR for that exact full SHA: PASS or FAIL for each ID. A PENDING ID gets no PASS or FAIL; the verdict lists it as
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
   its VERIFIED work DONE. PENDING stays PENDING. Fast-forward the idle branch to verified main before reuse.
   Failed or pending main checks block further merges, dependent work and new starts. Report failures to Rajan.
   A recovery fix needs a separately reviewed PR. Never bypass the checks or erase branch history.
3. **Refresh the waiting PR.** After any change to main, the assigned writer must bring verified main into the
   waiting branch, preserving all commits. Use a normal merge of main **into the writer's own branch** when it
   has unique commits. This is the allowed sync direction, never a merge into main or from the peer branch.
   Stop on an ownership conflict, resolve agreed conflicts on that branch and push normally. Check the entire
   remaining diff against main, run combined regression tests for both changes and all required CI, update
   the handoff and request fresh independent PASS for the new head. Repeat steps 1–2. If sync leaves no diff,
   report it instead of merging an empty PR. Never reuse a stale PASS.

4. **B06** stays one PR. It is reviewed and merged once F30 to F34 are VERIFIED, and merged main and its post-merge CI
   are checked as above. The developer then waits for Rajan's instruction for F35. F35 is an evidence-only review of
   the merged revision: the reviewer publishes the F35 verdict on the same B06 PR, naming the merged main full SHA and
   listing every PENDING ID with its risk. Rajan's written decision to accept or hold the foundation closes F35. There
   is no separate F35 PR, and nothing starts after F35.

## Interruption and handover

- **Developer limit or change.** Pause the affected assignment. Keep its PR, head and evidence. A different
  session of the same agent verifies the assignment, PR head, remote tip, handoff and CI, confirms the previous
  session stopped, then records its own *Current developer* line, UTC time and starting SHA before editing.
  Its first checkpoint continues that history. A superseded session must stop and never push stale work.
  If ownership is unclear, both stop and ask Rajan. The other developer can continue independent work on
  its own branch. Switching agents never transfers branch write access. Cross-agent continuation requires
  a separate plan approved by Rajan that preserves the original PR and prevents duplicate delivery.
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

Example only. Cursor and Duet push independent tasks to their own branches. Rajan merges the Cursor PR first.
Duet waits for green main, merges main into `duet`, checks both changes together and requests a fresh review.
Rajan merges the Duet PR after PASS and green checks. The reverse order works the same way.

### Cursor prompt

> Work only in Cursor Cloud on rajansoft1991/SPJ_GROUP_DUET. Read AGENTS.md, CLAUDE.md, the Foundation Guide,
> CONTINUITY.md and open PRs from GitHub. You own only `cursor` → `main`. Follow the assigned scope, verify
> independence from Duet, and wait if no eligible assignment exists. Follow the start/resume checks above.
> Use an isolated synthetic database. Push checkpoints and handoff every 15–20 minutes and before pauses.
> Open your own draft PR after the first push. If main moves, sync verified main into cursor, repeat combined
> tests and CI, then request independent review of the new SHA. Report PR, head, checks and blockers.
> Never use Rajan's PC, write to duet or main, force push, self-approve, merge a PR or deploy.

### Claude Duet prompt

> Work only in your cloud session on rajansoft1991/SPJ_GROUP_DUET. Read AGENTS.md, CLAUDE.md, the Foundation
> Guide, CONTINUITY.md and open PRs from GitHub. You own only `duet` → `main`. Check the assigned scope against
> Cursor's PR and wait for prerequisites or a missing assignment. Follow the start/resume checks above.
> Use an isolated synthetic database. Push checkpoints and handoff every 15–20 minutes and before pauses.
> Open a separate draft PR after the first push. If main moves, sync verified main into duet, repeat combined
> tests and CI, then request independent Codex review of the new SHA. Report PR, head, checks and blockers.
> Never use Rajan's PC, write to cursor or main, force push, self-approve, merge a PR or deploy.
> If assigned review only, inspect the specified PR read-only and publish the verdict without editing it.
