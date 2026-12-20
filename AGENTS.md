# SPJ_GROUP_DUET · Shared agent instructions

From 21 December 2026 (IST) follow the [four agent roles](docs/CONTINUITY.md#four-agent-roles).
**Cloud only. One active developer across the repository. One batch, one PR, one merge at a time.**

## Every session

1. **Read first.** [CLAUDE.md](CLAUDE.md), [the locked architecture](docs/ARCHITECTURE.md),
   [operational views](docs/OPERATIONAL_VIEWS.md), the [Foundation Guide](docs/FOUNDATION_GUIDE.md), the
   [proposed next batches](docs/NEXT_BATCHES.md) when applicable, the [continuity procedure](docs/CONTINUITY.md), the batch's PR and handoff file, and directory
   instructions such as [frontend/AGENTS.md](frontend/AGENTS.md).
2. **Know your role.** Cursor is the primary developer and Claude Duet the alternate. Use [cloud branches](docs/CONTINUITY.md#cloud-branches).
   CODEX-1 and CODEX-2 alternate on review, documentation, planning and assigning the next approved task.
   Neither codes. Rajan can choose either eligible Codex or, for Cursor-only work, Claude alone. One independent
   PASS suffices. Extra opinions are optional at Rajan's request. Never approve your own work. Reviewers do not
   edit the candidate. Only Rajan merges. PENDING IDs (F02 and F28) receive no PASS or FAIL.
3. **Cloud only.** Work through GitHub in isolated cloud environments with synthetic data. Never use Rajan's
   PC, local files or local database. For new implementation Cursor pushes only to `cursor` and Claude Duet
   only to `duet`. Read current main before starting. Keep the inactive branch idle. Only the assigned developer can write.
   Use one draft PR to `main` for the current batch. Existing PRs follow the continuity procedure.
4. **Check scope.** Follow [priorities and prerequisites](docs/CONTINUITY.md#one-developer-at-a-time).
   Never start another batch during a pause, review, correction or pending main CI. F35 and owner adoption
   are required before B07.
5. **Verify before edits and pushes.** Follow [start and resume](docs/CONTINUITY.md#develop). Verify assignment,
   expected tip and current developer. For a new task fast-forward the clean idle branch to verified main.
   Push a handoff with each checkpoint, every 15–20 minutes and before long checks or breaks. Open a separate
   draft PR immediately after the first push. Update its head SHA, checks, next step and blockers.
6. **Follow the [merge sequence](docs/CONTINUITY.md#merge).** If main moves, bring verified main into your
   own branch, rerun affected regressions, rerun CI and obtain fresh independent PASS on the final head.
   Pending or failed main checks block the next merge. Keep both branches for reuse.
   Give Rajan the verified main SHA and [owner pull checklist](docs/CONTINUITY.md#owner-pull). Only Rajan updates his PC.
7. **Never** write to main or another developer's branch, force push, rewrite pushed history, merge a PR,
   delete branches, commit secrets or real data, or touch live data, deployment, credentials or repository settings.

Preserve the six locked levels in order, G1 to G7 including G6a and G6b, the optional Head Office with at most one
active, views 04, 05 and 07, and the Business / Modules navigation. Nothing becomes a seventh level.
