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
| Previous pushed full SHA (after a takeover, the starting SHA; `none` before the first push) | `255008ce3f2c0941b7652bddcc7f6acad6115c63` |
| Per ID or group, status, proof, CI result and residual risks including any accepted deferral | Forms, lists and the Field Catalogue now read eligible-field visibility and order from the shared definitions on the eight covered screens. Required fields stay. Cost, branch and business scope stay on the screen and server. A declared field with no renderer is refused. Hidden fields keep stored draft values on save. Owner A39 workbook mapping stays pending. |
| Current ID and exact next action | Push the UI regression additions on the same branch and update PR #135. Rajan reviews and merges. |
| Owner decisions received (date and where) and decisions still needed | 29 December 2026, this chat: complete the T24 correction with actual UI reorder/hide, required fields, header-row alignment, catalogue sync, cost hiding and draft-value safety. |
| Checks run and the SHA each ran on; checks pending, failed or skipped | On the tree based on `255008ce3f2c0941b7652bddcc7f6acad6115c63`: T24 field and UI tests 17 passed; `npm run typecheck` passed; `npm run lint` 0 errors, 3 existing warnings in `nav-tree.tsx`. Browser on the disposable preview: customer State moved before Customer and GSTIN hidden, with Karnataka under STATE; invoice GST hidden and Total kept under TOTAL; required Name stayed; existing customer and draft invoice values stayed; Items hid Purchase price without cost right. Published layout and the temporary cost deny were restored afterwards. |
| Blockers, unpushed work and anything unknown | UI regression additions are uncommitted until this checkpoint. |
| Data effects, recovery and rollback | No schema or stored-row change. Revert the branch to undo. Browser check used existing synthetic demo rows and saved nothing. The temporary cost deny on the disposable preview was removed. |
