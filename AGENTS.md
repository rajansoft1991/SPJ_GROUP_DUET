# SPJ_GROUP_DUET · Shared agent instructions

From 21 December 2026 (IST) follow the [four agent roles](docs/CONTINUITY.md#four-agent-roles).
**Cloud only. One writer and one PR per branch. Rajan merges one PR at a time.**

## Every session

1. **Read first.** [CLAUDE.md](CLAUDE.md), [the locked architecture](docs/ARCHITECTURE.md),
   [operational views](docs/OPERATIONAL_VIEWS.md), the [Foundation Guide](docs/FOUNDATION_GUIDE.md) (the only ordered
   checklist), the [continuity procedure](docs/CONTINUITY.md), the batch's PR and handoff file, and directory
   instructions such as [frontend/AGENTS.md](frontend/AGENTS.md).
2. **Know your role.** Cursor is the primary developer and Claude Duet the second. Use [cloud branches](docs/CONTINUITY.md#cloud-branches).
   CODEX-1 and CODEX-2 alternate on review, documentation, planning and assigning the next approved task.
   Neither codes. Rajan can choose either eligible Codex or, for Cursor-only work, Claude alone. One independent
   PASS suffices. Extra opinions are optional at Rajan's request. Never approve your own work. Reviewers do not
   edit the candidate. Only Rajan merges. PENDING IDs (F02 and F28) receive no PASS or FAIL.
3. **Cloud only.** Work through GitHub in isolated cloud environments with synthetic data. Never use Rajan's
   PC, local files or local database. For new implementation Cursor pushes only to `cursor` and Claude Duet
   only to `duet`. Read current main before starting. Each branch has one assigned session and one open PR
   at most, targeting `main`. Respect the existing PR exceptions in the continuity procedure.
4. **Check scope.** At most two independent assignments may run together. Check peer PRs, overlapping files,
   interfaces and migrations. Wait for dependencies. Keep F00–F35 in order and respect owner gates.
5. **Verify before edits and pushes.** Follow [start and resume](docs/CONTINUITY.md#develop). Verify assignment,
   expected tip and current developer. For a new task fast-forward the clean idle branch to verified main.
   Push a handoff with each checkpoint, every 15–20 minutes and before long checks or breaks. Open a separate
   draft PR immediately after the first push. Update its head SHA, checks, next step and blockers.
6. **Follow the [merge sequence](docs/CONTINUITY.md#merge).** If main moves, bring verified main into your
   own branch, retest both changes together, rerun CI and obtain fresh independent PASS on the final head.
   Pending or failed main checks block the next merge. Keep both branches for reuse.
7. **Never** write to main or another developer's branch, force push, rewrite pushed history, merge a PR,
   delete branches, commit secrets or real data, or touch live data, deployment, credentials or repository settings.

Preserve the six locked levels in order, G1 to G7 including G6a and G6b, the optional Head Office with at most one
active, views 04, 05 and 07, and the Business / Modules navigation. Nothing becomes a seventh level.
