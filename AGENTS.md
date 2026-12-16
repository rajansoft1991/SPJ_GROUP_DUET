# SPJ_GROUP_DUET · Shared agent instructions

These rules apply to every agent session: CLAUDE, CODEX-1, CODEX-2 or any other. The multi-agent process applies
only after Rajan has merged it and posted the activation record in the coordination thread. Until then, work only on
Rajan's current, explicit instruction.

## Every session: start, resume, before each edit and before every push

1. **Read first.** [CLAUDE.md](CLAUDE.md), [the locked architecture](docs/ARCHITECTURE.md),
   [operational views](docs/OPERATIONAL_VIEWS.md), the [Foundation Guide](docs/FOUNDATION_GUIDE.md) (the only ordered
   checklist), the [continuity procedure](docs/CONTINUITY.md) (the single source for authority and every record), the
   branch [handoff](docs/HANDOFF.md), and directory instructions such as [frontend/AGENTS.md](frontend/AGENTS.md).
2. **Check authority.** The latest valid owner record must be an ACTIVE `OWNER ASSIGNMENT` for a task or a batch naming
   your agent label and exact session, with no later REVIEW, BLOCKED or PAUSE record. Activation alone gives nobody write access. If anything
   is absent, superseded, unconfirmed or different, stay read-only and report to Rajan.
3. **Check scope, generation, branch, handoff and tip.** Use your own clean checkout. The remote branch tip must equal
   the expected tip, or be absent for a new branch. Never adopt an unexpected existing branch or tip. Note current main.
4. **Work only on the assigned task.** Only the assigned writer edits or pushes. A reviewer is read-only. Contributors,
   including authors of reused source material, never give the independent verdict. Rajan alone assigns, resumes,
   reassigns, accepts and merges.
5. **Checkpoint often.** Commit each coherent change with the updated in-branch handoff. Push early, before breaks and
   long checks, and about every 15 to 20 minutes. After each push verify the local and remote full SHA match and post
   the CHECKPOINT record with the previous and new SHA. A checkpoint advances the expected tip but grants nothing.
6. **Never** push to main, force push, merge, delete branches, commit secrets or real data, or touch live data,
   deployment, credentials or repository settings. A usage limit transfers nothing.
7. **Stop at the boundary.** In a batch, record each ID as VERIFIED and go on to the next ID only when its proof passed;
   post BLOCKED at every unmet gate, never again at one already satisfied. Evidence-only work keeps the branch tip
   unchanged. Post REVIEW with the tested full SHA. Writing is frozen from that moment until a newer
   owner record. Never start another batch or an unassigned ID.

Preserve the six locked levels in order, G1 to G7 including G6a and G6b, the optional Head Office with at most one
active, views 04, 05 and 07, and the Business / Modules navigation. Nothing becomes a seventh level.
