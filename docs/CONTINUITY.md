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
| Reviewer | Any one other active agent | Reviews and gives the technical approval (PASS) or FAIL |
| Owner | Rajan | Merges, and gives the owner decisions that a gate in the guide asks for |

- **One developer at a time.** Only the developer edits tracked files or pushes. The reviewer is read-only: it may
  check out and test in its own workspace, but makes no tracked edits, pushes or PR updates.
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
  name sessions in commits and handoffs. They are not separate GitHub identities.

## Continuity lives in GitHub

Continuity is the batch branch, its commits, its draft PR and its handoff file. Nothing else is mandatory: no
coordination Issue, no generation numbers, no assignment, checkpoint or verdict comments.

- **One branch and one draft PR per batch,** created from current main, for example `batch/b01-foundation`.
- **The handoff file** `docs/handoffs/<batch ID>.md`, built from the [template](HANDOFF.md), is updated in each
  checkpoint commit. It says who is developing, where the batch stands and what comes next.
- **The PR description** carries the same current status in short, plus the latest pushed full SHA and its CI result.

## Develop

1. **Start.** After the previous batch is merged, the next batch in the [guide](FOUNDATION_GUIDE.md#ordered-queue)
   starts without a new approval, unless Rajan has said to hold. One active agent takes it as developer. Create the
   branch from current main. Before the first push, check that no remote branch of that name exists; if one does, do
   not adopt it, and ask Rajan.
2. **Work through the IDs in order.** The current ID is the first ID of the batch that is not yet VERIFIED or DONE in
   the handoff. When its proof passes, mark it VERIFIED, awaiting review, with its evidence, and go on to the next ID
   without asking again. Evidence-only IDs, such as reading a setting, need no code change; record the evidence in the
   handoff.
3. **Gates.** Where the guide names an owner decision for an ID, ask Rajan once, record his answer, and continue. Until
   he answers, work only on what does not depend on it. A permanent restriction (live data, deployment, credentials,
   repository settings) is never done by an agent; Rajan does it and the agent records the result.
4. **Before each push** check that the remote branch tip equals your last pushed full SHA, or is absent for a new
   branch. If it is anything else, stop and ask Rajan. Never adopt an unknown commit.

## Checkpoints

- Commit each coherent change together with the updated handoff file.
- Push about every 15 to 20 minutes of active work, before long checks and before breaks. A local commit is not a
  checkpoint.
- After each push, check that the local and remote full SHA match, and update the PR description with the new SHA,
  checks run and next step.
- A commit cannot contain its own SHA. The handoff gives the previous pushed SHA and the checks still pending.

## Review

1. When every ID of the batch is VERIFIED, push the last checkpoint, confirm CI is green, mark the PR ready for review
   and name the tested full SHA.
2. The reviewer reads the PR, the handoff, the diff and the CI, runs any check it needs, and posts one review on the PR
   for that exact full SHA, with PASS or FAIL for each ID.
3. On FAIL the developer fixes it on the same branch and PR and asks again. No new approval from Rajan is needed.
4. A new commit voids an earlier PASS. The reviewer reviews the new head.

## Merge

Rajan merges after a PASS on the latest head and green CI. After the merge, every ID in the batch is DONE. The
developer checks main CI after the merge, and then the next batch starts.

## Interruption and handover

- **New session or new developer.** When the developer stops (usage limit, reset, or Rajan's choice), another active
  agent may continue. It reads the PR description, the handoff, the commits and the CI, and checks that the remote tip
  equals the last SHA the handoff or PR names. If it matches, it notes in the PR that it is now the developer and
  continues on the same branch. If there is a commit nobody recorded, it stops and asks Rajan.
- **A developer that has been replaced** stops writing. If it comes back, it reads the PR first and continues only if
  the PR still names it as developer.
- **Unpushed work** is invisible to everyone else and counts as lost unless its author can still push it.
- **Changing the reviewer** needs no approval: the new reviewer reviews the latest head from the PR.

## Rules that always apply

- Never push to main, force push, rewrite pushed history, delete branches or merge. Rajan merges.
- CI (`Backend` and `Frontend`) must pass on the head that is reviewed and merged. Report every failed or skipped check.
- Use synthetic data only. Never commit secrets, passwords, tokens, real business data, backups, local settings or
  build output. Never touch live data, deployment, credentials or repository settings.
- Preserve the locked architecture: the six levels in order, G1 to G7 including G6a and G6b, the optional Head Office
  with at most one active, views 04, 05 and 07, and the Business / Modules navigation.
- Change only what the current batch needs. Never start an ID outside the current batch.

## F02 branch protection: pending, owner-accepted risk

F02 is **PENDING, not VERIFIED**. Rajan deferred the GitHub branch protection on 16 December 2026 and accepted the
risk. Evidence read on 16 December 2026 at main `880c32d22052b160d013c359a14264f742709b5f`: main has no branch
protection and no rulesets, so GitHub itself does not block direct pushes, force pushes or deletion of main; every
agent works through one GitHub identity, so GitHub cannot tell agents apart or enforce independent approvals; CI runs
on every pull request and on pushes to main.

Until F02 is done, "no direct push to main" and "no force push" are workflow rules that every agent follows; GitHub
does not enforce them. F02 does not block the other IDs or the later batches. It becomes VERIFIED when Rajan applies
the protection and an agent reads the effective rules, or Rajan records the accepted risk again at F35.

## Simple example (hypothetical)

1. CLAUDE creates `batch/b0X` from main and pushes A with the handoff, then B. Each push updates the PR.
2. CLAUDE reaches its usage limit after B. CODEX-2 reads the PR and handoff, finds the remote tip is B as recorded,
   notes in the PR that it is now the developer, and pushes C.
3. CODEX-1 reviews C: FAIL on one ID. CODEX-2 fixes it with D. CODEX-1 reviews D: PASS. CI is green.
4. Rajan merges. Every ID in the batch is DONE, and the next batch starts.
