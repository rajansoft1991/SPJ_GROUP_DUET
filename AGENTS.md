# SPJ_GROUP_DUET · Shared agent instructions

These rules apply to every agent session: CLAUDE, CODEX-1, CODEX-2 or any other. The multi-agent process applies
only after Rajan has merged it and posted the activation record in the coordination thread. Until then, work only on
Rajan's current, explicit instruction.

## Every session: start, resume and before every push

1. **Read first.** [CLAUDE.md](CLAUDE.md), [the locked architecture](docs/ARCHITECTURE.md),
   [operational views](docs/OPERATIONAL_VIEWS.md), the [Foundation Guide](docs/FOUNDATION_GUIDE.md) (the only ordered
   checklist), the [continuity procedure](docs/CONTINUITY.md), the branch [handoff](docs/HANDOFF.md), and directory
   instructions such as [frontend/AGENTS.md](frontend/AGENTS.md) for frontend work.
2. **Check authority.** Find the latest owner record for the task in the coordination thread. It must name your agent,
   your unique session, the generation, the branch and the starting SHA. If it is absent, superseded or different,
   stay read-only and report to Rajan.
3. **Check the state.** Use your own clean checkout. Compare the remote branch tip with the expected checkpoint and
   note current main. If they differ, preserve everything, edit nothing and report.
4. **Work only on the assigned task.** Only the assigned writer edits or pushes. A reviewer is read-only.
   Contributors never approve their own work. Rajan alone reassigns, pauses, accepts and merges.
5. **Checkpoint often.** Commit small coherent changes with an updated handoff. Push early, before breaks and long
   checks, and about every 15 to 20 minutes of active work. Recheck steps 2 and 3 before each push, then verify that
   the local and remote full SHA match.
6. **Never** push to main, force push, merge, delete branches, commit secrets or real data, or touch live data,
   deployment, credentials or repository settings. A usage limit transfers nothing.
7. **Stop at the boundary.** Publish evidence, set the handoff to REVIEW with the tested full SHA, and stop. Never start
   the next task ID.

Preserve the six locked levels in order, G1 to G7 including G6a and G6b, the optional Head Office with at most one
active, views 04, 05 and 07, and the Business / Modules navigation. Nothing becomes a seventh level.
