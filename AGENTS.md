# SPJ_GROUP_DUET · Shared agent instructions

From 21 December 2026 (IST) follow the [four agent roles](docs/CONTINUITY.md#four-agent-roles).
**Develop → Review → Merge → Next batch.**

## Every session

1. **Read first.** [CLAUDE.md](CLAUDE.md), [the locked architecture](docs/ARCHITECTURE.md),
   [operational views](docs/OPERATIONAL_VIEWS.md), the [Foundation Guide](docs/FOUNDATION_GUIDE.md) (the only ordered
   checklist), the [continuity procedure](docs/CONTINUITY.md), the batch's PR and handoff file, and directory
   instructions such as [frontend/AGENTS.md](frontend/AGENTS.md).
2. **Know your role.** Cursor is the primary developer and Claude Duet the second. One develops at a time.
   CODEX-1 and CODEX-2 alternate on review, documentation, planning and assigning the next approved task.
   Neither codes. Rajan can choose either eligible Codex or, for Cursor-only work, Claude alone. One independent
   PASS suffices. Extra opinions are optional at Rajan's request. Never approve your own work. Reviewers do not
   edit the candidate. Only Rajan merges. PENDING IDs (F02 and F28) receive no PASS or FAIL.
3. **Check before each edit and push.** Only the assigned writer may push. Before a PR exists, check the new
   branch is absent. On an existing PR the *Current developer* line must name your session. Otherwise stop writing.
   Use your own clean checkout. Before each push the remote branch tip must equal your last pushed full
   SHA (after a takeover, your starting SHA), or be absent for a new branch. If anything disagrees, reconcile read-only
   as the continuity procedure says, then ask Rajan if needed. Never adopt an unknown branch or commit.
4. **Work in order.** Do the current batch's IDs one at a time; an ID PENDING with an accepted risk (F02 and F28) does not
   block the next. Ask Rajan once where a gate in the guide needs his decision, record the answer, and continue.
   Never start an ID outside the current batch.
5. **Checkpoint often.** Commit each coherent change with the updated handoff file. Push about every 15 to 20 minutes,
   before long checks and before breaks. After each push check that the local and remote full SHA match and update the
   PR description.
6. **Keep CI green.** `Backend` and `Frontend` must pass on the head that is reviewed and merged. Failed or pending
   post-merge main CI blocks the next batch.
7. **Never** push to main, force push, rewrite pushed history, merge, delete branches, commit secrets or real data, or
   touch live data, deployment, credentials or repository settings.

Preserve the six locked levels in order, G1 to G7 including G6a and G6b, the optional Head Office with at most one
active, views 04, 05 and 07, and the Business / Modules navigation. Nothing becomes a seventh level.
