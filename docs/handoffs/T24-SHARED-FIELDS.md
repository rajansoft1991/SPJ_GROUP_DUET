# T24 · Shared field definitions

| Field | Entry |
|---|---|
| Assignment, ID, original branch → main, PR and permitted paths | T24 shared fields. Branch `cursor-t24-shared-fields-9bfb` → `main`. PR #135. Paths: frontend field registry and the Common master and voucher screens that read it, `docs/FIELD_CATALOGUE.md`, this handoff, ownership. |
| Reserved files, schema objects, migration numbers, API routes and named registrations | No migration. No API route change. Export schema and permissions unchanged. |
| Peer branch and head checked, overlap decision, upstream owner and next safe integration point | Base `origin/main` `16c513ffaa51edc36c73c9b3de3ea23b0be95cd2`. |
| Queue state, prerequisites, waiting reason, next independent item | Correction complete. Draft PR #135 for Rajan to review and merge. |
| Current developer, session and start time (the PR line controls writes) | Cursor. |
| Previous contributors to this candidate, including earlier sessions | Cursor, first T24 draft on this branch. |
| Review requested by Rajan, if any: none, the writer, or the named reviewer | none |
| Cloud session, assigned branch → main and starting main full SHA | `16c513ffaa51edc36c73c9b3de3ea23b0be95cd2` |
| Previous pushed full SHA (after a takeover, the starting SHA; `none` before the first push) | `351c45643c5f439345c29e4384e4fd0b632c4d8f` |
| Per ID or group, status, proof, CI result and residual risks including any accepted deferral | Forms, lists and the Field Catalogue now read eligible-field visibility and order from the shared definitions on the eight covered screens. Required fields stay. Cost, branch and business scope stay on the screen and server. A declared field with no renderer is refused. Owner A39 workbook mapping stays pending. |
| Current ID and exact next action | Push this correction on the same branch and update PR #135. Rajan reviews and merges. |
| Owner decisions received (date and where) and decisions still needed | 29 December 2026, this chat: sync forms and lists from shared definitions; align the Field Catalogue; show focused UI regression. |
| Checks run and the SHA each ran on; checks pending, failed or skipped | On the uncommitted correction based on `351c45643c5f439345c29e4384e4fd0b632c4d8f`: frontend `npm test` 67 files, 690 tests passed; `npm run typecheck` passed; `npm run lint` 0 errors, 3 existing warnings in `nav-tree.tsx`; `go test ./internal/archcheck/` passed. Browser on the disposable preview: customers hid GSTIN and moved State before Customer; the new invoice hid Reference and moved Place of supply before Customer; required Name and Customer stayed; published layout restored afterwards. Items without cost right were checked on the rendered Items screen. |
| Blockers, unpushed work and anything unknown | Correction stayed local until these checks passed. |
| Data effects, recovery and rollback | No schema or stored-row change. Revert the branch to undo. Browser check used existing synthetic demo rows and saved nothing. |
