# Step 00-C · Collaboration & Project Continuity

This is the one shared working procedure for every agent on SPJ_GROUP_DUET: CLAUDE, CODEX-1, CODEX-2 or any other.
A new session must be able to continue from GitHub alone, with no private chat history.

**Status: simplified by amendment F01-B (proposed, 16 December 2026).** It applies once Rajan merges it. It replaces
the earlier record process (owner generations, assignment and confirmation records, mandatory coordination comments).
Records already posted, including Issue #38, stay as history and are not required for any future work.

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

| Role | Who | Does |
|---|---|---|
| Developer | Any one active agent | Writes, tests and pushes on the batch branch |
| Reviewer | Any one other active agent | Reviews and publishes the technical verdict, PASS or FAIL, on the PR |
| Owner | Rajan | Merges, and gives the owner decisions that a gate in the guide asks for |

- **One developer at a time.** Only the agent named on the PR's *Current developer* line edits tracked files or
  pushes.
- **The reviewer** checks out and tests in its own workspace, and publishes its technical verdict itself as a review or
  comment on the PR, starting with its session label. It makes no tracked edits or pushes and does not edit the PR
  description.
- **One reviewer is enough.** CODEX-1 and CODEX-2 are interchangeable. Never require two reviews or two approvals. An
  agent that reaches its usage limit is replaced by another active agent, which continues from the PR.
- **No self-approval.** An agent that wrote commits for a candidate never approves that candidate. Supplying planning
  instructions, review comments or correction prompts does not stop an agent from reviewing.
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
   in the [guide](FOUNDATION_GUIDE.md#ordered-queue) starts without a new approval, unless Rajan has said to hold. One
   active agent takes it as developer. Create the branch from current main. Before the first push, check that no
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

- **When.** Another active agent may become the developer only when the current developer has stopped (usage limit,
  reset or no longer available) or Rajan says so.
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
- **Changing the reviewer** needs no approval: the new reviewer reviews the latest head from the PR.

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

1. CLAUDE creates `batch/b0X` from main and pushes A with the handoff, then B. Each push updates the PR.
2. CLAUDE reaches its usage limit after B. CODEX-2 reads the remote tip and the PR head: both are B, and B's handoff
   gives A as the previous SHA. CODEX-2 changes the *Current developer* line to itself with starting SHA B, commits C
   on top of B with a handoff giving B as the previous SHA, checks the remote tip is still B, and pushes C. When CLAUDE
   comes back it sees the line, writes nothing and does not push.
3. CODEX-1 reviews C and publishes FAIL on one ID. That ID and the later ID that depends on it go back to open.
   CODEX-2 fixes and re-verifies both with D. CODEX-1 reviews D: PASS. CI is green.
4. Rajan merges. CODEX-2 checks merged main and waits for post-merge main CI to finish green. Every VERIFIED ID is
   DONE, and the next batch starts.
