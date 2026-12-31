# Proposed Master Menu handoff

| Field | Entry |
|---|---|
| Assignment, ID, original branch → main, PR and permitted paths | Proposed Master Menu for owner review. Branch `cursor-proposed-master-menu-9bfb` → `main`. Paths: `frontend/src/lib/proposed-master-menu.ts`, `frontend/src/components/shell/proposed-master-menu.tsx`, its test, sidebar and horizontal menu insertion only, this handoff. |
| Reserved files, schema objects, migration numbers, API routes and named registrations | No migration, API, route, page or permission change. `lib/proposed-master-menu.ts` is owned by `client-shell` in `ownership.json`. |
| Peer branch and head checked, overlap decision, upstream owner and next safe integration point | Base `origin/main` `5fe469e6415738bf91749c5a257a8b93fb1915ee`. Separate from `cursor-channel-setup-9bfb`. |
| Queue state, prerequisites, waiting reason, next independent item | Draft for owner review. No page linking until Rajan approves each item. |
| Current developer, session and start time (the PR line controls writes) | Cursor, session `CURSOR-20261231-9bfb`. |
| Previous contributors to this candidate, including earlier sessions | Cursor. |
| Review requested by Rajan, if any: none, the writer, or the named reviewer | Owner review of the menu structure. |
| Cloud session, assigned branch → main and starting main full SHA | `5fe469e6415738bf91749c5a257a8b93fb1915ee` |
| Previous pushed full SHA (after a takeover, the starting SHA; `none` before the first push) | none |
| Per ID or group, status, proof, CI result and residual risks including any accepted deferral | Display-only hierarchy. Existing Master, Administration, routes and rights unchanged. |
| Current ID and exact next action | Open the draft PR and stop for owner review. |
| Owner decisions received (date and where) and decisions still needed | 31 December 2026, this chat: build only the proposed menu structure. Each item still needs owner approval before any page or right is built. |
| Checks run and the SHA each ran on; checks pending, failed or skipped | Frontend proposed-menu test, navigation tests, typecheck. Browser review of the expandable tree. |
| Blockers, unpushed work and anything unknown | None after the draft PR. |
| Data effects, recovery and rollback | No data change. Revert the branch to undo. |
