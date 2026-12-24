# SPJ_GROUP_DUET · Shared agent instructions

Follow the [working rules](docs/CONTINUITY.md#the-workflow) once merged and verified on main.
**Cursor and Duet both develop, each on a separate branch and PR. Review is not mandatory. One writer per branch. Rajan alone merges, one PR at a time.**

## Every session

1. **Read first.** [CLAUDE.md](CLAUDE.md), [the locked architecture](docs/ARCHITECTURE.md),
   [operational views](docs/OPERATIONAL_VIEWS.md), the [Foundation Guide](docs/FOUNDATION_GUIDE.md), the
   [proposed next batches](docs/NEXT_BATCHES.md) when applicable, the [continuity procedure](docs/CONTINUITY.md), the batch's PR and handoff file, and directory
   instructions such as [frontend/AGENTS.md](frontend/AGENTS.md).
2. **Know your role.** Cursor and Duet both write code. Cursor owns platform and foundation changes. Duet owns
   assigned business features. Check the [parallel work rules](docs/CONTINUITY.md#parallel-work) before changing code.
   CODEX-1 and CODEX-2 do not code. They may review, document, plan or assign the next approved task when asked.
   Review is not mandatory. Missing review does not stop coding, a push, the next task, or merge.
   After the writer has finished the code and fixed known gaps, Rajan may ask for a review or ask for none.
   The writer may review that writer's own PR: Cursor may review Cursor's work, and Duet may review Duet's work.
   Rajan may instead choose Duet or Codex to review Cursor, or Cursor or Codex to review Duet.
   A reviewer does not edit the candidate during the review. Only Rajan merges. Required checks must pass.
   The PENDING ID F28 receives no PASS or FAIL. F02 is recorded in the [continuity procedure](docs/CONTINUITY.md#f02-branch-protection-verified-awaiting-merge-of-this-record).
3. **Cloud only.** Use GitHub, isolated cloud checkouts and synthetic data. Keep project files, tests and databases off
   Rajan's PC. Verify the [branch map](docs/CONTINUITY.md#cloud-branches) before each edit. Each group keeps
   its original branch, Draft PR to `main` and handoff. No cross-PR copying or branch reuse with open work.
4. **Check scope.** The [Pre-B07 queue](docs/CONTINUITY.md#pre-b07-queue) records #48–#54 as merged, with
   migrations `00054`–`00059`. Do not duplicate that work. Checkpoint before switching. Correct failures on
   the open PR, and continue the next assigned work on a separate branch at the same time.
   A gap, error, failed check, missing review, or unmerged PR does not stop the next assigned task.
   Respect a real dependency: do not consume an unmerged migration or shared contract.
   [Planning](docs/CONTINUITY.md#business-planning) remains read-only. The separate
   [UM-01 assignment](docs/UM-01.md) covers only five catalogues on `duet`. Check both writers' file and migration
   reservations. Pause the overlapping part and continue independent work.
   F35 acceptance and separate owner adoption are still required before B07.
5. **Verify before edits and pushes.** Follow [start and resume](docs/CONTINUITY.md#develop). Verify assignment,
   expected tip and current developer. For a new task, reuse the usual branch only when it is idle; otherwise start a separate branch from verified main.
   Push a handoff with each checkpoint, every 15–20 minutes and before long checks or breaks. Open a separate
   draft PR immediately after the first push. Update its head SHA, checks, next step and blockers.
6. **Follow the [merge sequence](docs/CONTINUITY.md#merge).** If main moves, bring verified main into your
   own branch, rerun affected regressions and rerun CI. A missing review does not block that merge.
   Pending or failed main checks block the next merge. They do not stop branch work. Keep both branches for reuse.
   Give Rajan the verified main SHA and [owner pull checklist](docs/CONTINUITY.md#owner-pull). Only Rajan updates his PC.
7. **Never** write to main or another developer's branch, force push, rewrite pushed history, merge a PR,
   delete branches, commit secrets or real data, or touch live data, deployment, credentials or repository settings.

Preserve the six locked levels in order, G1 to G7 including G6a and G6b, the optional Head Office with at most one
active, views 04, 05 and 07, and the Business / Modules navigation. Nothing becomes a seventh level.
