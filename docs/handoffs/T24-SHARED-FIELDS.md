# T24 · Shared field definitions

| Field | Entry |
|---|---|
| Assignment, ID, original branch → main, PR and permitted paths | T24 shared fields. Branch `cursor-t24-shared-fields-9bfb` → `main`. The remote already has a branch named `cursor`, so the slash name cannot be pushed. One draft PR after the assignment is complete. Paths: frontend field registry and the Common master and voucher screens that read it, `docs/FIELD_CATALOGUE.md`, this handoff, ownership. |
| Reserved files, schema objects, migration numbers, API routes and named registrations | No migration. No API route change. |
| Peer branch and head checked, overlap decision, upstream owner and next safe integration point | Base `origin/main` `16c513ffaa51edc36c73c9b3de3ea23b0be95cd2`. |
| Queue state, prerequisites, waiting reason, next independent item | Assignment complete. Draft PR for Rajan to review and merge. |
| Current developer, session and start time (the PR line controls writes) | Cursor. |
| Previous contributors to this candidate, including earlier sessions | none |
| Review requested by Rajan, if any: none, the writer, or the named reviewer | none |
| Cloud session, assigned branch → main and starting main full SHA | `16c513ffaa51edc36c73c9b3de3ea23b0be95cd2` |
| Previous pushed full SHA (after a takeover, the starting SHA; `none` before the first push) | none |
| Per ID or group, status, proof, CI result and residual risks including any accepted deferral | T24 shared field definitions are in place for the covered Common masters and vouchers. Owner A39 workbook crosswalk stays unpublished. |
| Current ID and exact next action | Push this branch and open one draft PR. Rajan reviews and merges. |
| Owner decisions received (date and where) and decisions still needed | 29 December 2026, this chat: shared field definitions for Forms, Lists and Catalogues; preserve required fields, permissions and historical data. |
| Checks run and the SHA each ran on; checks pending, failed or skipped | On the uncommitted tree based on `16c513ffaa51edc36c73c9b3de3ea23b0be95cd2`: frontend `npm test` 66 files, 681 tests passed; `npm run typecheck` passed; `npm run lint` 0 errors, 3 existing warnings in `nav-tree.tsx`; `go test ./internal/archcheck/` passed. Browser: Customers add/edit and Sales invoice draft save passed on the disposable preview. |
| Blockers, unpushed work and anything unknown | Work stayed local until these checks passed. |
| Data effects, recovery and rollback | No schema or stored-row change. Revert the branch to undo. Browser check added synthetic customer `T24 Field Check` and one draft invoice on the disposable preview only. |
