# Step 00-C · Collaboration & Project Continuity

This is the shared working procedure for Cursor (CURSOR), Claude Duet (CLAUDE), CODEX-1 and CODEX-2.
A new session must be able to continue from GitHub alone, with no private chat history.

**Rajan's working model, 24 December 2026 (IST).** This revision becomes the default after merge and green main CI.
Cursor and Duet both develop. Review is not mandatory. The earlier rule that one independent reviewer must pass a PR before merge is withdrawn.
Rajan's explicit parallel assignment for [UM-01](UM-01.md) allows independent draft work immediately
alongside Cursor. Record this narrow exception in the UM-01 PR and handoff. It grants no merge or release.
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

**Cursor and Duet both develop, each on a separate branch and PR, at the same time. Review is not mandatory. Each branch has one writer. Rajan merges one PR at a time. A gap, error, or unmerged PR does not stop the next assigned work. Required checks must pass before merge.**

### Four agent roles

| Agent | Responsibility |
|---|---|
| Cursor (CURSOR) | Foundation, platform, CI/CD, deployment scripts, shared access and assigned corrections. |
| Claude Duet (CLAUDE) | Assigned business features, starting with UM-01. May also review when Rajan asks, including Duet's own PR. Planning stays read-only. |
| Codex Account 1 (CODEX-1) | Optional review, documentation, planning and assignment of the next approved task. No implementation or coding fixes. |
| Codex Account 2 (CODEX-2) | Same duties and limits as CODEX-1. Either account can start or resume this work. |
| Owner (Rajan) | Chooses whether a PR is reviewed, and by whom, decides owner gates, and alone decides merges and releases. |

- **Branch ownership.** Each assignment has one writer and one original branch. Follow the [branch map](#cloud-branches).
  Cursor and Duet work at the same time on their own branches. One developer may fix an open PR and also start the next assigned task, on separate branches. Follow [parallel work](#parallel-work).
- **Codex coordination.** The active Codex account can check evidence, consolidate corrections, prepare documentation
  and assign the next eligible ID to Cursor or Claude within the approved queue. Assignment respects Rajan's choices,
  the current developer, dependencies, holds and owner gates. It does not transfer branch ownership.
  A separate documentation-only assignment from Rajan permits Codex to publish that documentation on its own
  branch. For that PR only, the *Current developer* line identifies the documentation author.
  It may proceed alongside implementation only on separate documents. Check for overlapping
  paths and policies before writing. If they overlap, pause the affected edits and agree ownership first.
- **Review is not mandatory.** Missing review does not stop coding, a push, the next assigned task, or merge.
  After the writer has written the code and fixed known gaps, Rajan chooses one of these:
  no review; the writer reviews that writer's own PR; or another agent reviews it.
  Cursor may review Cursor's work. Duet may review Duet's work. Rajan may ask Duet or Codex to review Cursor,
  or Cursor or Codex to review Duet. A self-review is recorded as the writer's review, not as an independent review.
  Resolve reported failures under [Review](#review) regardless of who found them. Required checks must still pass.
- **One Codex account at a time.** Use the account Rajan selects or the available one. Do not repeat a completed
  review on an unchanged SHA because accounts changed. Only give separate Codex opinions at Rajan's explicit
  request, in sequence. Use the [handover rules](#interruption-and-handover) for unfinished checks.
- **Self-review is allowed when Rajan asks.** The writer may review the writer's own PR. Label that review as the writer's review. Do not call it an independent review.
- **Reviewers** use isolated cloud checks and GitHub CI. Identify the session, PR, base, head, evidence and verdict.
  Use the owner-authorised channel. When review is private, the writer records the attributed outcome and remaining
  work in the handoff or PR description. Do not publish private chats or impersonate a reviewer. Reviewers do not
  edit the candidate, push to its branch or change its description.
- **Approvals.** GitHub required approvals stay at zero. An internal technical review is not required before a merge.
- **Rajan decides.** Rajan alone merges, decides any release, and gives the owner decisions named in the guide's
  gates. An answer from Rajan in his chat with the developer or in the PR is enough; record it, with its date, in the
  handoff and the PR description. No extra confirmation or record is needed.
- **Sessions.** A session label is `<agent label>-<YYYYMMDD>-<short suffix>`, for example `CLAUDE-20270105-a`. Labels
  name sessions in commits, handoffs and verdicts. They are not separate GitHub identities.

## Cloud branches

Work through GitHub in isolated cloud workspaces with disposable synthetic databases. Keep project work off
Rajan's PC and away from live systems. Give each PR a clean checkout. Verify the repository, PR, branch,
authorised paths, current writer, expected full remote SHA and target `main` before editing or pushing.
An agent window may still name a prior branch. Check the actual checkout. Stop if it cannot use the assigned ref.

| Assignment | Branch and limits |
|---|---|
| Cursor, normal implementation | `cursor` to `main`. Keep the branch for reuse. |
| Cursor, authorised Pre-B07 groups | Use the existing mapping below. Never push a group to a different PR. |
| Duet, business planning or review | Read-only. No branch writes. |
| Duet, authorised business development | `duet` to `main`. Keep the branch for reuse. Transfer of existing work still requires handover. |
| Codex documentation | Only a separately assigned docs branch, such as #47. No implementation rights. |
| Merged work | #45 (`batch/b06-foundation`) and #46 (`infra/production-ci-cd`) are historical. Preserve both branches and their evidence. |

<a id="one-developer-at-a-time"></a>

### Parallel work

1. **Identify the owner.** Cursor uses `cursor` for new platform assignments.
   Duet works on `duet` for [UM-01](UM-01.md) and later explicitly assigned business work. Each uses an isolated
   GitHub cloud checkout, synthetic database, fixtures and build output. No shared writable workspace or live data.
2. **Reserve the work.** Before the first edit, list the bounded paths, schema objects, migration IDs,
   API contracts, menu and permission entries in the assignment. Mirror these reservations in each PR and
   its own handoff at first push. Check open PRs, active assignments and both remote tips at start, resume
   and before push. Diff against the common ancestor with main, including renames. A free branch does not
   claim a shared file. Never assume another writer has stopped just because a session is idle.
3. **Give every shared change one writer.** Cursor owns shared infrastructure, authentication, authorisation
   behaviour, workflows, deployment, schema tooling and the common app shell. Duet owns assigned business
   data, handlers and screens. The [UM-01 exception](UM-01.md#ownership-and-dependencies) lets Duet edit the
   Master Dashboard menu visibility check only. Server permission policy stays with Cursor.
   Use existing extension points. Record exact additive registrations and the
   sole editor before touching a central registry. If paths, schema numbers, interfaces or behaviour collide,
   freeze that part, identify the upstream PR and owner in both handoffs, and continue only unrelated work.
   No simultaneous edits to a shared file. Resolve unclear ownership with Rajan. Never change another PR.
4. **Order dependent work.** Reserve migration numbers across main and all drafts before writing. Keep
   existing migrations immutable. A later migration waits for its prerequisite to land and pass on main.
   No out-of-order merges, draft imports, cherry-picks from peers or shared databases. For a needed contract,
   agree on the producer, let its PR land first, then consume it from green main. A disposable combined
   preview is evidence only. Each draft must build against its own base before Rajan's merge decision.
5. **Integrate serially.** Send corrections to the same author at a safe checkpoint without interrupting
   current work. Rajan merged [#45](https://github.com/rajansoft1991/SPJ_GROUP_DUET/pull/45) at [4ec2e2c](https://github.com/rajansoft1991/SPJ_GROUP_DUET/commit/4ec2e2c6d26e91bb76cc76338ef82e34c9177483)
   and [#46](https://github.com/rajansoft1991/SPJ_GROUP_DUET/pull/46) at [02645a6](https://github.com/rajansoft1991/SPJ_GROUP_DUET/commit/02645a68f9b8e262b507ea4db0e2d809fa95989f).
   Follow this order for **#46 → #55 → #56**.
   - Verify CI and Infrastructure on the #46 merge commit. Refresh the #55 documentation branch from green main,
     then verify the complete diff and required checks before Rajan merges #55.
   - Verify CI and Infrastructure on the #55 merge commit. Only then may Duet bring verified main into
     `duet` for #56. Check the final diff, migration order, affected tests and required checks before Rajan decides on #56.
   - A live deployment is unnecessary for this sequence. Keep release decisions separate. The #45 exception
     applies only to #45. F33 remains pending on approved HTTPS staging.

   Follow [merge](#merge) for each PR.
   Missing review does not stop the next merge. Only Rajan merges. A transfer of the same
   task still requires the [previous writer to stop](#interruption-and-handover).

Use the [Foundation Guide](FOUNDATION_GUIDE.md#ordered-queue) for B01–B06. The next assigned batch may start on a separate branch before the previous batch PR is merged. Merge stays one PR at a time.
The [B07–B12 plan](NEXT_BATCHES.md) needs F35 acceptance and separate owner adoption before the first of those batches opens. After that adoption, the next assigned B07–B12 batch may start on a separate branch before the previous batch PR is merged. Merge stays one PR at a time. A rule update or a queue of drafts cannot open a batch.

### Pre-B07 queue

Rajan authorised a separate Draft PR for each group below. This is a list of assignments, not a live status
board. Check GitHub before resuming. Never reopen merged work or duplicate its PR.

| Group | Existing PR | Cursor branch | Integration constraint |
|---|---|---|---|
| G01 | [#48](https://github.com/rajansoft1991/SPJ_GROUP_DUET/pull/48) | `cursor` | Merged at [f2dafdc](https://github.com/rajansoft1991/SPJ_GROUP_DUET/commit/f2dafdc551f8d645a9bc3904adc99505e2e15cde). Retain 00054. |
| G02 | [#49](https://github.com/rajansoft1991/SPJ_GROUP_DUET/pull/49) | `cursor-g02` | Merged at [f37c273](https://github.com/rajansoft1991/SPJ_GROUP_DUET/commit/f37c273f44a92108554fa56c962c3fc15d318269). Retain 00055–00056. |
| G03 | [#50](https://github.com/rajansoft1991/SPJ_GROUP_DUET/pull/50) | `cursor-g03` | Merged at [b56a05b](https://github.com/rajansoft1991/SPJ_GROUP_DUET/commit/b56a05b58200bedaa3935f8ba6129adb4eef5211). Retain 00057–00059. |
| G04 | [#51](https://github.com/rajansoft1991/SPJ_GROUP_DUET/pull/51) | `cursor-g04` | Merged at [7229398](https://github.com/rajansoft1991/SPJ_GROUP_DUET/commit/7229398698e5f0728e51c67670db3d3529d2a2c6). Evidence only. |
| G05 | [#52](https://github.com/rajansoft1991/SPJ_GROUP_DUET/pull/52) | `cursor-g05` | Merged at [11e76a6](https://github.com/rajansoft1991/SPJ_GROUP_DUET/commit/11e76a66cd4f79894189e5a599b2f0f69441aa34). Evidence only. |
| G06 | [#53](https://github.com/rajansoft1991/SPJ_GROUP_DUET/pull/53) | `cursor-g06` | Merged at [d90b096](https://github.com/rajansoft1991/SPJ_GROUP_DUET/commit/d90b096cd6a618b9bd9cd28fad1dc67111f6a28c). |
| G07 | [#54](https://github.com/rajansoft1991/SPJ_GROUP_DUET/pull/54) | `cursor-g07` | Merged at [e79300f](https://github.com/rajansoft1991/SPJ_GROUP_DUET/commit/e79300f331463d5b9a5170c69dc01ece21a30b83). Proposals only. |

Main `11e76a66cd4f79894189e5a599b2f0f69441aa34` contains #48–#54 and migrations `00054` through `00059`. Do not reopen those PRs or add the same migrations again. See the [integration order](#parallel-work).

1. **Choose the next safe action.** Respect an owner pause first. At a safe checkpoint, address failed checks
   and corrections, prioritising data integrity, access and financial risk. Then take the next independent
   authorised item. G01–G07 are merged on main. Do not restart that correction order.
   This record does not decide a merge.
2. **Switch without losing work.** Push and verify a coherent checkpoint and handoff on the original PR.
   Record the next action, dependency, CI and review status. Freeze that head. If safe checkpointing fails,
   preserve the session and resolve the interruption before switching. Never carry uncommitted work between PRs.
3. **Wait only where needed.** A pending review does not block the next assigned task. A decision blocks only the step that needs it. Continue an
   independent authorised draft, including the next task while an earlier PR still has a gap or error. A partially dependent group may prepare and test its independent part, but
   stays on hold for integration. Record what must land first. Never import another draft into a tracked branch.
   Combined previews are allowed only in disposable synthetic tests. They do not replace checks on the final head.
4. **Return for corrections.** Use the same PR and branch. Check the finding against the latest SHA, avoid
   duplicate requests, reproduce, fix, retest and push. Update the PR. Ask for another review only if Rajan asked for review. Continue
   other eligible drafts, and the next assigned task, while the fix is open.
5. **Integrate serially.** Apply the [merge procedure](#merge). Resolve conflicts on the assigned branch,
   preserving both changes and migration history. Recheck shared files, data ownership, fresh installs,
   upgrades, readiness and affected regressions. Keep Product Master, negative stock, Stop Billing, Loose Sale,
   Pricing and all unassigned implementation out of this queue. None of those holds grants permission to build
   the feature. No automatic expansion beyond these groups.

### Business planning

For planning-only assignments, Duet can analyse a named GitHub main SHA and report privately to Rajan.
Separate shipped behaviour, draft changes, proposals, missing evidence and decisions. Start with common
Masters, Vouchers, Registers and Reports. Map industry-specific needs onto the same common functions
without duplicating postings. Identify dependencies, examples and acceptance tests. Bring questions to
Rajan before turning a proposal into implementation. Use synthetic examples only.

Planning and review grant no repository edits, PR creation, implementation, live database access,
deployment or settings changes. Review tests may use an isolated disposable synthetic database.
A separate business assignment follows [parallel work](#parallel-work).
A review is a separate read-only task. When Rajan asks the writer to review, the writer may sign off that writer's own PR and must label it as the writer's review.


## Continuity lives in GitHub

For each new task use an explicit assignment to one named session. Neither inactivity nor a rules-only
prompt creates an assignment. Before editing check other assignments, open PRs and the latest owner instruction.
If two sessions claim the same work, stop the disputed edits and resolve ownership with Rajan.
After the first push record the assignment in the PR. When pausing, mark the PR as on hold and leave the
last verified full SHA and next unfinished item visible. An old developer label alone cannot reactivate a PR.

Use the assigned branch and existing Draft PR with the [handoff template](HANDOFF.md). For an assigned
documentation-only PR, keep the handoff in the description. Include `Current developer: <session label> since <UTC time>`
in the description, along with active or waiting status. Record the assignment,
main base SHA, latest pushed full SHA, prerequisite evidence, checks, next action and blockers. Keep previous authorship.
The handoff records the previous pushed SHA because a commit cannot contain its own SHA. No extra issue required.
A draft retains its assigned developer. A developer may keep that open PR for fixes and also work on the next assigned task on a separate branch. An open PR, a gap, an error, a CI failure notification or a usage reset never assigns a new writer, and does not stop the next assigned task.

## Develop

1. **Start or resume.** Read current main instructions and the assignment. Verify the remote branch name and
   tip, all open PRs, exclusive ownership of the assigned scope and main CI. For a new task, if the usual branch still carries an unmerged PR, start the new task on a separate branch from current main. If the usual branch is idle, its previous work merged and verified
   (or unused), and its tip equal to or an ancestor of current main, fast-forward only that branch to green main.
   Verify equality before editing. If the chosen branch is missing, diverged, or already assigned to other work, stop and
   reconcile. Never reset it. An unmerged earlier PR does not block the new task. With a confirmed assignment, push the first scoped checkpoint and immediately open a
   separate draft PR from your branch to main. For an existing task resume its PR and verified tip without
   reinitialising. If interrupted before PR creation, verify the pushed checkpoint, assignment and handoff first.
2. **Work through the IDs in the approved guide's displayed order.** Do not sort by number. The current ID is the first ID of the batch that is not yet VERIFIED, DONE or
   PENDING with an accepted risk in the handoff (states are in the
   [guide](FOUNDATION_GUIDE.md#one-task-at-a-time)). When its proof passes, mark it VERIFIED, awaiting Rajan's merge decision, with
   its evidence, and go on to the next ID without asking again. Evidence-only IDs, such as reading a setting, need no
   code change; record the evidence in the handoff.
3. **Gates.** Where the guide names an owner decision for an ID, ask Rajan once, record his answer, and continue. Until
   he answers, stay on the current item and pause at the gate. A permanent restriction (live data, deployment, credentials,
   repository settings) is never done by an agent; Rajan does it and the agent records the result.
4. **Before each edit and push** verify assignment, remote branch, PR target, ownership and expected full SHA.
   Before the first PR use the named assignment and verified starting tip. Afterwards the *Current developer*
   line must name your session and the remote tip must match your last verified push. Recheck implementation
   ownership and scope. On disagreement stop and [reconcile](#reconciliation-read-only).

## Checkpoints

- Commit each coherent change with its handoff. For a documentation-only PR update the PR description instead.
- Push about every 15 to 20 minutes of active work, before long checks and before breaks. Push normally, never forced.
  Only a verified GitHub push is a checkpoint.
- After each push, check that the cloud checkout and remote full SHA match, and update the PR description with the new SHA,
  checks run and next step.

## Review

1. Identify the exact base and head, scope, proof and exclusions. For a batch, verify each pre-merge ID
   (F30–F34 for B06, F86–F94 for B12 if adopted), excluding approved PENDING items. A group can request
   review while still Draft. Report incomplete work honestly. Failed, missing or pending required checks block PASS.
2. Review one candidate at a time. Inspect its assignment, handoff, diff, CI, previous corrections and dependencies.
   Record PASS, FAIL or HOLD for the tested scope and full SHA in the authorised channel. List accepted PENDING
   items without a verdict. Recheck the live head before sending one consolidated correction request. Queue it
   for a safe checkpoint without interrupting another edit. Track delivery so the same correction is not sent twice.
3. **On FAIL** the failed IDs, and any later IDs whose work or proof depends on them, go back from VERIFIED to open.
   The developer fixes them on the same branch and PR and re-verifies each one in order; the other IDs stay VERIFIED.
   If Rajan asked for review, the developer then asks for that review again. No new approval from Rajan is needed.
4. A new head voids an earlier PASS. If main advances follow [Merge](#merge) before final sign-off. The reviewer reviews the new head, and the new verdict covers every ID in the
   PR.

## Merge

1. **Queue one PR.** Rajan selects the first eligible PR. If Rajan asked for a review, freeze its head during that review. Confirm the latest
   green main is an ancestor of that head, no unresolved findings or conflicts remain, and all required checks passed.
   A missing review does not block the merge. Mark ready before merging.
   Recheck base and head immediately before merging. If either moved, re-evaluate before proceeding. Only Rajan merges into main. For `cursor`
   and `duet` choose **Create a merge commit**, keep the branch, and avoid squash, rebase or auto-merge.
   This preserves ancestry for [long-running branches](https://docs.github.com/en/pull-requests/collaborating-with-pull-requests/incorporating-changes-from-a-pull-request/about-pull-request-merges).
2. **Verify main.** The developer checks the actual merge commit, merged contents, both parents for these
   persistent branches and green post-merge CI on that commit. Record evidence on the merged PR. Only then mark
   its VERIFIED work DONE. PENDING stays PENDING. Only the next assigned developer fast-forwards its own idle branch before reuse. Give Rajan the [owner pull](#owner-pull) details.
   Failed or pending main checks block further merges. They do not stop branch work or the next assigned task. Report failures to Rajan.
   A recovery fix stays on its own PR. Never bypass the checks or erase branch history.
3. **Refresh a resumed PR.** If main changed, the assigned PR writer brings verified main into the
   assigned branch, preserving all commits. Use a normal merge of main **into the writer's own branch** when it
   has unique commits. This is the allowed sync direction, never a merge into main or from the peer branch.
   Stop on an ownership conflict, resolve agreed conflicts on that branch and push normally. Check the entire
   remaining diff against main, run combined regression tests for both changes and all required CI, update
   the handoff and rerun required checks on the new head. Repeat steps 1–2. If sync leaves no diff,
   report it instead of merging an empty PR. A missing review does not block the refreshed head.

4. **B06.** Rajan merged #45 with F33 deferred to HTTPS staging under a one-PR exception.
   Preserve the verification records for F30–F32 and F34. Wait for Rajan's instruction for F35.
   For F35, review happens only if Rajan asks. If he asks, the reviewer checks the merged revision and publishes the verdict on the same B06 PR,
   naming the merged main full SHA and
   listing every PENDING ID with its risk. The writer may do that review when Rajan asks. Rajan's written decision to accept or hold the foundation closes F35. There
   is no separate F35 PR. No later programme starts automatically.
5. **B12 if adopted.** Prepare the F95 decision pack before review. Record the owner decision on the same PR
   after verifying merged main. Never count F95 as passed by a reviewer or by the merge alone. A HOLD keeps
   the release blocked. No deployment follows automatically.

## Owner pull

**GitHub first.** The active developer pushes only to the assigned branch. The PR targets `main` directly.
Rajan merges after successful required checks. A missing review does not block that merge. There is no preliminary transfer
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
   wait for the latest verified merge and its own green main checks. If HEAD is already that SHA, only verify.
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
  superseded before opening the replacement. Only one candidate may advance. Repeat CI. A missing review does not stop the replacement.
  The replacement may import only the explicitly authorised, frozen checkpoint, with original authorship,
  into its own clean branch based on verified main. Compare the complete transferred diff, link both PRs and
  preserve prior findings. Never merge the old PR too. If the checkpoint cannot be verified, stay paused.
- **Unpushed work** cannot be assumed recoverable. Report the last verified push, unfinished checks and any
  missing changes. Do not mark an interrupted task complete.
- **Review or planning handover.** If CODEX-1 reaches its limit, CODEX-2 continues, and vice versa. Follow
  Rajan's choice when specified. Use the existing PR and handoff, including the last reviewed full SHA, evidence,
  open findings and next unchecked item. The successor verifies the remote head, reuses evidence that still applies
  and finishes unchecked or affected work. Treat missing evidence as unverified. A new head needs a new verdict.
  Changing the reviewer does not change the developer or require a second review. Reviewers report progress through
  the authorised channel. The developer carries that reference into the next handoff without a commit just for rotation.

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
  was not developer, or competing writers on the same scope) stops the affected writes. Ask Rajan.

## Rules that always apply

- Never push or merge into main, force push, rewrite pushed history or delete branches. Rajan alone merges PRs.
- All required checks (including `Backend` and `Frontend`) must pass on the head that is merged, and post-merge main CI must be green
  before the next merge. A failed or pending main check does not stop the next assigned batch from starting on a separate branch. Report every failed or skipped check.
- Use synthetic data only. Never commit secrets, passwords, tokens, real business data, backups, local settings or
  build output. Never touch live data, deployment, credentials or repository settings.
- Preserve the locked architecture: the six levels in order, G1 to G7 including G6a and G6b, the optional Head Office
  with at most one active, views 04, 05 and 07, and the Business / Modules navigation.
- Change only assigned work. An open PR may be fixed while the next assigned task proceeds on a separate branch. Switch groups only under the [Pre-B07 queue](#pre-b07-queue).

## F28 staging deferral

On 18 December 2026 Rajan chose to proceed with F29 and later B06 without a staging URL. F28 stays PENDING for development only. The risk is unverified browser, ingress, cookie and cache behaviour on the deployed topology. Record that risk without a PASS or FAIL. Do not release to production until an owner-approved HTTPS staging run with synthetic data and independent review closes F28. Use [the F28 checklist](F28_BROWSER_INGRESS.md). F29 does not stand in for staging. Owner merge and green main CI still apply before B06. A missing review does not block that merge. Carry both open risks into F35 if still pending.

## F02 branch protection: verified, awaiting merge of this record

F02 is **VERIFIED, awaiting Rajan's merge decision**. It is not DONE until this record is on main and that main CI
is green. Rajan deferred protection on 16 December 2026 and accepted the risk. On 24 December 2026 he applied
repository ruleset `30409262` ("Main Branch Protection"). Cursor read the effective rules the same day at
14:07 IST, with main at `3a2dec768be34f7bd38ccb1088808d4b44a8c7a6`.

Effective rules on `main`, from `GET /repos/rajansoft1991/SPJ_GROUP_DUET/rules/branches/main`:

- Ruleset `30409262` is active and targets only `refs/heads/main`. It is the only repository ruleset.
- Deletion of `main` is blocked.
- Force push (`non_fast_forward`) is blocked.
- Updates to `main` require a pull request. Required approving reviews are 0. Code-owner review, last-push
  approval and review-thread resolution are off. Stale-review dismissal is off. Allowed merge methods are
  merge, squash and rebase.
- Required status checks are `Backend` and `Frontend`, both from GitHub Actions (integration `15368`). The
  branch does not have to be up to date with `main` before merge (`strict` is false).
- This session's bypass is `never`. The ruleset response did not include a bypass-actor list.

Owner merge path: Rajan opens or uses a pull request, waits for `Backend` and `Frontend` to pass on the head,
and merges. No second approval is required. GitHub documents that the extra approval for unattributed Copilot
pull requests has no effect when the required approval count is 0.

Real limit: Rajan and every agent still use one GitHub identity, `rajansoft1991`. GitHub cannot tell those
actors apart and cannot enforce an independent approval. This record does not claim independent enforced
approvals. Rajan remains the only person who merges.

## Example and agent prompts

For example, Cursor can maintain deployment scripts while Duet builds separate catalogue screens. If a shared registry
needs edits from both, the first writer finishes that change before the dependent writer integrates it.
Keep their PRs, databases and evidence separate.

### Cursor prompt

> Use the existing authorised cloud session for rajansoft1991/SPJ_GROUP_DUET. Read current main instructions,
> your assignment, PR, handoff and latest feedback. Confirm original branch, expected remote SHA and scope.
> Follow [parallel work](#parallel-work). Reserve your files, migrations and contracts. Leave UM-01 and
> `duet` to Claude. Preserve the merged #45 and #46 history. Use `cursor` for new platform work.
> Keep each assignment on its own branch and preserve checkpoints. Never restart merged Pre-B07 groups.
> Correct failures on the open PR, and continue the next assigned task on a separate branch. A missing review does not stop that work. Identify
> blocked dependencies and never import unmerged work. Keep a separate PR and handoff per group.
> Verify green main, sync it into your assigned branch before merge, run synthetic regressions and CI,
> and report the exact head, evidence, gaps and next action. Only Rajan merges. Verify post-merge checks.
> Do not start an unassigned batch, edit other branches, deploy or use local or live data.

### Claude Duet prompt

> Confirm the assigned role first. For business planning, read the named main commit and follow
> [business planning](#business-planning). Report common coverage first and separate industry-specific needs.
> Review only when Rajan asks. Read the named PR, compare the current main and exact head, check changes, evidence,
> dependencies and exceptions, and report findings with references and a verdict for that SHA. Do not edit the candidate during the review.
> You may review your own PR when Rajan asks, and label that as the writer's review. Do not publish a private review without permission.
> For separately assigned business development, follow [parallel work](#parallel-work). Implement
> [UM-01](UM-01.md) only if assigned. Use `duet`, keep a separate Draft PR to main, reserve migrations and
> check peer scopes. A transfer of the same task requires handover. Follow checkpoint and merge rules.
> A missing review does not stop the work or the merge. Only Rajan merges. No local work, live data or deployment.
