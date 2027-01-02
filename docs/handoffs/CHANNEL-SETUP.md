# Channel setup and sales invoice UI handoff

| Field | Entry |
|---|---|
| Assignment, ID, original branch → main, PR and permitted paths | Rajan local UI and setup work. Branch `cursor-channel-setup-9bfb` → `main`. Local work started on `cursor/channel-setup-9bfb`; that nested name cannot be pushed while remote branch `cursor` exists. Paths: channel setup screens and API, sales invoice form, shared Select/search, stock picker, item alt unit, related tests, migrations `00113`–`00115`, this handoff. |
| Reserved files, schema objects, migration numbers, API routes and named registrations | `00113_channel_settings.sql` (`company_channel_settings`), `00114_item_alt_unit.sql`, `00115_search_match.sql`. Channel routes under company admin. Search uses `search_match`. |
| Peer branch and head checked, overlap decision, upstream owner and next safe integration point | Base `origin/main` `5fe469e6415738bf91749c5a257a8b93fb1915ee`. No open PR to `main` at first push. Demo/Duet drafts stay on `demo` / `duet-d3`. |
| Queue state, prerequisites, waiting reason, next independent item | Ready for Rajan to review and merge. |
| Current developer, session and start time (the PR line controls writes) | Cursor, session `bc-4c5848fe-8816-49ae-90e9-00c1ee919bfb` since 2027-01-02T12:30:00Z. Previous session `CURSOR-20261231-9bfb` had stopped. Starting SHA `a63c12c51e4b2887240c7bcd3d69c01068981443`. |
| Previous contributors to this candidate, including earlier sessions | Cursor, local work on this branch. |
| Review requested by Rajan, if any: none, the writer, or the named reviewer | none |
| Cloud session, assigned branch → main and starting main full SHA | `cursor-channel-setup-9bfb` → `main`, starting main `5fe469e6415738bf91749c5a257a8b93fb1915ee`. |
| Previous pushed full SHA (after a takeover, the starting SHA; `none` before the first push) | none |
| Per ID or group, status, proof, CI result and residual risks including any accepted deferral | Email/SMS/WhatsApp setup screens. Sales invoice line card, Info/Dispatch popups, stock rules, digit/letter search, shared dropdown search. SMS and WhatsApp send stay later. |
| Current ID and exact next action | Push this branch and open the PR. Rajan reviews and merges. |
| Owner decisions received (date and where) and decisions still needed | 31 December 2026, this chat: push the work so far to a PR. |
| Checks run and the SHA each ran on; checks pending, failed or skipped | Reviewed head `a63c12c51e4b2887240c7bcd3d69c01068981443` sent `lineDraft: null` and kept a stale base quantity when alternate entry no longer converted. After the fix: frontend invoice-line, invoice-regression and invoice-challan tests passed; full frontend unit tests 72 files, 706 tests, passed; typecheck passed. `TestInvoiceInputRejectsLineDraft`, channel identity and sealed-secret tests passed on disposable `spj_channel_test`. `TestInvoiceAndChannelReviewFix` posted a body without `lineDraft`, rejected `lineDraft: null` on POST and PUT, kept item GST 18 when the request sent 0, saved and approved total `1770.00`, refused a changed SMTP host with a blank password, and kept Email and SMS after simultaneous saves. Browser on disposable `spj_channel_ui_test`: 2 BAG became 100; 0, blank and 0.00001 cleared the base quantity and Add was refused; Info and page total `1,770.00`; dispatch has no Save; unfinished line blocked Save draft; reopened draft and approved invoice `HOCHSI2627000001` stayed `1770.00`; stock moved `-150.000`. Print PDF, row-mode browser save, inter-state browser journey and a changed item GST were not run in the browser. Charges, manual tax and Add Tax off stay unsupported: those controls are read-only and the invoice uses item GST. Dispatch stays on the form only. Migrations 00113 to 00115 were not edited. |
| Blockers, unpushed work and anything unknown | None after this push. |
| Data effects, recovery and rollback | New company channel settings table, item alt-unit columns, and `search_match`. Revert the branch to undo. Synthetic demo only. |
| Rights | `admin.company` VIEW to open channel setup, EDIT to save. Company-wide only. |
| Secrets | Channel secrets sealed with the MFA key and AAD `spj-channel-v1`. GET returns set flags only. A blank secret keeps the saved one. |
| Email | Invoice email uses the company SMTP account when Email setup is on; otherwise the server SMTP account. |
| SMS and WhatsApp | Setup only. No customer message is sent in this batch. |
