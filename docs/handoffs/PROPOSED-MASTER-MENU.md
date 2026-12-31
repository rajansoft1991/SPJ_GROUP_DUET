# Proposed Master Menu handoff

| Field | Entry |
|---|---|
| Assignment, ID, original branch → main, PR and permitted paths | Proposed Master Menu for owner review. Branch `cursor-proposed-master-menu-9bfb` → `main`. Paths: proposed menu files, sidebar and horizontal insertion, `menu.ts` / `navigation.ts` for moving the six Organisation pages, tests, `docs/NAVIGATION_COVERAGE.md`, this handoff. |
| Reserved files, schema objects, migration numbers, API routes and named registrations | No migration, API, new page or permission change. Existing group pages and rights stay. `lib/proposed-master-menu.ts` is owned by `client-shell`. |
| Peer branch and head checked, overlap decision, upstream owner and next safe integration point | Base `origin/main` `5fe469e6415738bf91749c5a257a8b93fb1915ee`. Separate from `cursor-channel-setup-9bfb`. |
| Queue state, prerequisites, waiting reason, next independent item | Draft for owner review. Other Proposed items stay unlinked until Rajan approves each item. |
| Current developer, session and start time (the PR line controls writes) | Cursor, session `CURSOR-20261231-9bfb`. |
| Previous contributors to this candidate, including earlier sessions | Cursor. |
| Review requested by Rajan, if any: none, the writer, or the named reviewer | Owner review of the menu structure. |
| Cloud session, assigned branch → main and starting main full SHA | `5fe469e6415738bf91749c5a257a8b93fb1915ee` |
| Previous pushed full SHA (after a takeover, the starting SHA; `none` before the first push) | `b28a445654a2ef8577f237f2618402fe1fcbf6cd` |
| Per ID or group, status, proof, CI result and residual risks including any accepted deferral | Six Organisation pages moved to Proposed › Organization Structure as links. Own Franchisee and Headquarters removed. Company renamed Own Company. Group Company sits under Type of Business. Business Structure holds Company Settings, Branch Setting and Business Module as links, in that order. Access Control, Database Backup, Roles and Audit log moved to Proposed › User & Access Management as links, with Database Backup under Access Control. The display-only Access Control leaf was removed. Recycle Bin moved to Proposed › Master Audit as a link. Other Proposed leaves stay display-only. |
| Current ID and exact next action | Wait for owner review. Push only when Rajan asks. |
| Owner decisions received (date and where) and decisions still needed | 31 December 2026, this chat: move the six existing Organisation items into Proposed Organization Structure and make them links; keep existing names except Company, which is Own Company; remove Own Franchisee and Headquarters; put Group Company under Type of Business; add Business Structure beside Organization Structure with Company Settings, Branch Setting and Business Module; rename Company Branches to Branch Setting and put Business Module under Branch Setting; move Roles and Users and access into Proposed User & Access Management; move Audit log into User & Access Management and Recycle Bin into Master Audit; remove the display-only Access Control leaf and rename Users and access to Access Control; put Database Backup under Access Control. |
| Checks run and the SHA each ran on; checks pending, failed or skipped | Frontend proposed-menu, navigation, nav-active and menu-switch tests, typecheck, eslint. Browser: Access Control rename; Database Backup under Access Control; Administration no longer lists moved pages. |
| Blockers, unpushed work and anything unknown | Proposed menu moves after the Organisation push stay local until Rajan asks to push. |
| Data effects, recovery and rollback | No data change. Revert the branch to undo. |
