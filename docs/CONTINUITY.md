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

**Develop → Review → Merge → Next batch.**

### Four agent roles

| Agent | Responsibility |
|---|---|
| Cursor (CURSOR) | Primary developer. Implement, test, correct and push the assigned change. |
| Claude Duet (CLAUDE) | Second developer. Take an assignment or continue Cursor's work. May review a candidate it did not help write. |
| Codex Account 1 (CODEX-1) | Review, documentation, planning and assignment of the next approved task. No implementation or coding fixes. |
| Codex Account 2 (CODEX-2) | Same duties and limits as CODEX-1. Either account can start or resume this work. |
| Owner (Rajan) | Selects reviewers, decides owner gates and alone decides merges and releases. |

- **One active developer.** Only Cursor or Claude Duet may implement a change. Only the session named in the PR's
  *Current developer* line may edit or push that branch. Hand any unfinished implementation previously held by
  Codex to Cursor or Claude before continuing. Keep previous authorship visible.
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
- **Reviewers** test in their own workspace and publish the technical verdict as a PR review or comment with a
  session label. They do not edit tracked files, push to the candidate or change its PR description.
- **Approvals.** GitHub required approvals stay at zero. The internal technical review is still mandatory before a
  merge.
- **Rajan decides.** Rajan alone merges, decides any release, and gives the owner decisions named in the guide's
  gates. An answer from Rajan in his chat with the developer or in the PR is enough; record it, with its date, in the
  handoff and the PR description. No extra confirmation or record is needed.
- **Sessions.** A session label is `<agent label>-<YYYYMMDD>-<short suffix>`, for example `CLAUDE-20270105-a`. Labels
  name sessions in commits, handoffs and verdicts. They are not separate GitHub identities.

## Continuity lives in GitHub

Continuity is the batch branch, its commits, its draft PR and its handoff file. Nothing else is mandatory: no
coordination Issue, no generation numbers, no assignment or checkpoint comments.

- **One branch and one draft PR per batch,** created from current main, for example `batch/b01-foundation`. B06 also
  has one PR; its F35 verdict is recorded on that PR after the merge (see [Merge](#merge)).
- **The first line of the PR description** is `Current developer: <session label> since <UTC time>`. It is the only
  place that says who may write. The PR description also gives the latest pushed full SHA, its CI result and the next
  step.
- **The handoff file** `docs/handoffs/<batch ID>.md`, built from the [template](HANDOFF.md), is updated in each
  checkpoint commit. It says who is developing, where each ID stands and what comes next. A commit cannot contain its
  own SHA, so the handoff gives the previous pushed SHA.

## Develop

1. **Start.** Once the previous batch is merged and post-merge main CI is green (see [Merge](#merge)), the next batch
   in the [guide](FOUNDATION_GUIDE.md#ordered-queue) starts without a new approval, unless Rajan has said to hold.
   Cursor or Claude takes the developer role. Create the branch from current main. Before the first push, check that no
   remote branch of that name exists; if one does, do not adopt it, and ask Rajan. Open the draft PR right after the
   first push, with the *Current developer* line.
2. **Work through the IDs in order.** The current ID is the first ID of the batch that is not yet VERIFIED, DONE or
   PENDING with an accepted risk in the handoff (states are in the
   [guide](FOUNDATION_GUIDE.md#one-task-at-a-time)). When its proof passes, mark it VERIFIED, awaiting review, with
   its evidence, and go on to the next ID without asking again. Evidence-only IDs, such as reading a setting, need no
   code change; record the evidence in the handoff.
3. **Gates.** Where the guide names an owner decision for an ID, ask Rajan once, record his answer, and continue. Until
   he answers, work only on what does not depend on it. A permanent restriction (live data, deployment, credentials,
   repository settings) is never done by an agent; Rajan does it and the agent records the result.
4. **Before each edit and each push** check that the PR's *Current developer* line names your own session; before
   the PR exists, check instead that the remote branch is still absent. Before each push also check that the remote
   branch tip equals your last pushed full SHA (after a takeover, your starting SHA). If a check fails, stop writing
   and [reconcile](#reconciliation-read-only); ask Rajan only if that does not settle it. Never adopt an unknown
   commit.

## Checkpoints

- Commit each coherent change together with the updated handoff file.
- Push about every 15 to 20 minutes of active work, before long checks and before breaks. Push normally, never forced.
  A local commit is not a checkpoint.
- After each push, check that the local and remote full SHA match, and update the PR description with the new SHA,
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

1. Rajan merges after a PASS on the latest head and green CI.
2. The developer then checks merged main: the merge commit carries exactly the reviewed head's changes, and post-merge
   main CI has finished green. Only then is every VERIFIED ID in the PR DONE and may the next batch start. A PENDING
   ID stays PENDING.
3. **Failed or still pending post-merge main CI blocks the next batch.** The developer reports it to Rajan, and a fix
   goes through a reviewed PR before the next batch starts.
4. **B06** stays one PR. It is reviewed and merged once F30 to F34 are VERIFIED, and merged main and its post-merge CI
   are checked as above. The developer then waits for Rajan's instruction for F35. F35 is an evidence-only review of
   the merged revision: the reviewer publishes the F35 verdict on the same B06 PR, naming the merged main full SHA and
   listing every PENDING ID with its risk. Rajan's written decision to accept or hold the foundation closes F35. There
   is no separate F35 PR, and nothing starts after F35.

## Interruption and handover

- **Developer change.** Only Cursor or Claude may take over implementation. The outgoing developer stops first,
  including on a usage limit or reassignment by Rajan. A returning session checks the PR before resuming.
- **Starting point.** The successor reads the PR, the handoff, the commits and the CI. It reads the remote branch tip
  and the PR's actual head SHA from GitHub. They must be the same full SHA, and the handoff in that commit must give a
  previous pushed SHA from the same branch history. That verified SHA is the takeover starting point. If anything does
  not match, it [reconciles](#reconciliation-read-only) first.
- **First push by the successor.** Before any edit, it changes the *Current developer* line to its own session, the
  time and the starting SHA. Its first commit sits on top of the starting SHA, and its handoff names the successor and
  gives the starting SHA as the previous pushed SHA. Just before the push it checks that the remote tip still equals
  the starting SHA, then pushes normally, checks that the local and remote full SHA match, and updates the PR
  description.
- **The replaced developer** stops writing as soon as the line no longer names it, even with work in progress, and never
  pushes to that branch again. If it still holds unpushed work, it describes that work in a PR comment, without pushing,
  and the current developer decides whether to redo it. It becomes the developer again only by the same takeover step.
- **Two developers.** If two agents both believe they are the developer, both stop writing and ask Rajan.
- **Unpushed work** is invisible to everyone else and counts as lost unless the current developer redoes it.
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
  The developer that made the local commit pushes again normally.
- **Push landed, description not updated.** The SHA in the PR description is an ancestor of the remote tip, the
  newer commits stay inside the batch scope, and their handoff names the developer who was current then and gives a
  previous SHA in that chain. Treat the remote tip as the recorded state, update the PR description, and continue (a
  successor uses it as its starting point).
- **PR head not yet updated.** If the remote tip and the PR head differ only for a moment, read both again.
- **Anything else** (an unrelated or rewritten history, a commit outside the batch scope, a handoff naming an agent that
  was not developer, or two agents both pushing) stops all writing; ask Rajan.

## Rules that always apply

- Never push to main, force push, rewrite pushed history, delete branches or merge. Rajan merges.
- CI (`Backend` and `Frontend`) must pass on the head that is reviewed and merged, and post-merge main CI must be green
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

## Simple example (hypothetical)

1. CURSOR pushes A and B to the batch branch with the handoff and updates the PR. If Cursor alone finishes
   the work, Rajan can choose CLAUDE as the sole reviewer.
2. Instead, suppose CURSOR stops at B and CLAUDE takes over. CLAUDE verifies B and its parent evidence, updates
   the *Current developer* line, then implements and pushes C. CURSOR must not resume writing on return.
3. CODEX-1 checks C and reaches its limit. CODEX-2 confirms the SHA and continues the unfinished checks.
   It reports a failure. CLAUDE fixes it and re-verifies affected IDs on D. CODEX-2 reviews D and records PASS.
   CLAUDE cannot approve D. CODEX-1 does not need to review D again.
4. Rajan merges after green CI. CLAUDE verifies the merged contents and post-merge CI. Only then may the
   next eligible batch proceed under the guide.
