# SPJ_GROUP_DUET · Shared agent instructions

**F01 proposal for owner review.** The branch `docs/f01-claude-inputs` is a read-only reference for preparing a separate documentation PR. No assignment, activation or merge follows from reading this file.

## Every session

1. Read [CLAUDE.md](CLAUDE.md), [the locked architecture](docs/ARCHITECTURE.md), [operational views](docs/OPERATIONAL_VIEWS.md), the [Foundation Guide](docs/FOUNDATION_GUIDE.md), [continuity procedure](docs/CONTINUITY.md) and applicable directory instructions including [frontend/AGENTS.md](frontend/AGENTS.md) for frontend work.
2. Check Rajan's latest assignment, the current main revision, the assigned branch and its [handoff](docs/HANDOFF.md). Repeat on resume and before every push. An absent, conflicting or superseded assignment leaves the session read-only. The initial F01 documentation assignment follows the setup rule in the continuity procedure.
3. CLAUDE, CODEX-1 and CODEX-2 may each develop, test, take over or review. Only the single assigned writer may edit. Contributors cannot independently approve their own work. Rajan controls reassignment, acceptance and merging.
4. Follow the approved task alone and stop at its review boundary. Preserve the six locked levels and all owner decisions. Use isolated synthetic data. No changes to live data, deployment, credentials or repository settings without separate owner authorisation.

## Preparing F01

Read the supplied prompt at `docs/f01-inputs/01-SEND-TO-CLAUDE.txt` on the reference branch. The guide is already at `docs/FOUNDATION_GUIDE.md` there. The ZIP is an offline reference. Always use current remote main for the working branch. Keep the existing root CLAUDE.md from that main, including merged changes. Add only a short pointer to the shared process. Preserve frontend/AGENTS.md. In the proposed five-file F01 PR, replace this setup section and the reference-branch notice with the appropriate ongoing instructions. Keep prompt and archive out of that PR.
