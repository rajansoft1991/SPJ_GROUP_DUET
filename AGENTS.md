# SPJ_GROUP_DUET · Shared agent instructions

Follow the [working rules](docs/CONTINUITY.md#the-workflow) once merged and verified on main.
**Cursor and Duet may build separate, assigned features in parallel. One writer per scope, one merge at a time. Missing review does not stop work or merge.**

## Every session

1. **Read first.** [CLAUDE.md](CLAUDE.md), [the locked architecture](docs/ARCHITECTURE.md),
   [operational views](docs/OPERATIONAL_VIEWS.md), the [Foundation Guide](docs/FOUNDATION_GUIDE.md), the
   [proposed next batches](docs/NEXT_BATCHES.md) when applicable, the [continuity procedure](docs/CONTINUITY.md), the batch's PR and handoff file, and directory
   instructions such as [frontend/AGENTS.md](frontend/AGENTS.md).
2. **Know your role.** Cursor owns platform and foundation changes. Duet owns assigned business features.
   Check the [parallel work rules](docs/CONTINUITY.md#parallel-work) before changing code.
   CODEX-1 and CODEX-2 alternate on review, documentation, planning and assigning the next approved task.
   Neither codes. Review is optional. Missing review does not stop coding, the next independent task, or merge.
   If Rajan asks for review, he can choose either eligible Codex or, for Cursor-only work, Claude alone.
   Never approve your own work. Reviewers do not edit the candidate. Only Rajan merges. Required checks must
   pass. PENDING IDs (F02 and F28) receive no PASS or FAIL.
3. **Cloud only.** Use GitHub, isolated cloud checkouts and synthetic data. Keep project files, tests and databases off
   Rajan's PC. Verify the [branch map](docs/CONTINUITY.md#cloud-branches) before each edit. Each group keeps
   its original branch, Draft PR to `main` and handoff. No cross-PR copying or branch reuse with open work.
4. **Check scope.** The [Pre-B07 queue](docs/CONTINUITY.md#pre-b07-queue) records #48–#54 as merged, with
   migrations `00054`–`00059`. Do not duplicate that work. Checkpoint before switching. Correct failures first.
   While a draft awaits optional review or CI, continue the next authorised independent item. Respect
   dependencies. [Planning](docs/CONTINUITY.md#business-planning) remains read-only. The separate
   [UM-01 assignment](docs/UM-01.md) covers only five catalogues on `duet`. Check both writers' file and migration
   reservations. Pause the overlapping part and continue independent work.
   Foundation batches stay sequential. F35 acceptance and separate owner adoption are required before B07.
5. **Verify before edits and pushes.** Follow [start and resume](docs/CONTINUITY.md#develop). Verify assignment,
   expected tip and current developer. For a new task fast-forward the clean idle branch to verified main.
   Push a handoff with each checkpoint, every 15–20 minutes and before long checks or breaks. Open a separate
   draft PR immediately after the first push. Update its head SHA, checks, next step and blockers.
6. **Follow the [merge sequence](docs/CONTINUITY.md#merge).** If main moves, bring verified main into your
   own branch, rerun affected regressions and rerun CI. A missing review does not block that merge.
   Pending or failed main checks block the next merge. Keep both branches for reuse.
   Give Rajan the verified main SHA and [owner pull checklist](docs/CONTINUITY.md#owner-pull). Only Rajan updates his PC.
7. **Never** write to main or another developer's branch, force push, rewrite pushed history, merge a PR,
   delete branches, commit secrets or real data, or touch live data, deployment, credentials or repository settings.

Preserve the six locked levels in order, G1 to G7 including G6a and G6b, the optional Head Office with at most one
active, views 04, 05 and 07, and the Business / Modules navigation. Nothing becomes a seventh level.
