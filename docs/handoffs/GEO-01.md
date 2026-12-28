# GEO-01 handoff

| Field | Entry |
|---|---|
| Assignment, ID, original branch → main, PR and permitted paths | GEO-01 India geography fields and bulk import; `cursor-geo-01-india-geography-9bfb` (the remote branch `cursor` blocks the `cursor/` prefix, as for #124) → `main`; draft PR #129; masters, migration, screens, CI and docs |
| Reserved files, schema objects, migration numbers, API routes and named registrations | `00109_india_geography.sql`; columns on `reference_entries`; tables `geography_imports`, `geography_import_rows`; routes `/masters/geography/imports` (GET, POST), `/{importID}` (GET), `/{importID}/apply` (POST); commands `-geography-preview`, `-geography-apply`, `-geography-operator` |
| Peer branch and head checked, overlap decision, upstream owner and next safe integration point | #124 merged. main `10c29a6` ends at 00107. #126 holds `00108` on the demo branch and was not edited. 00109 stays. This build upgrades main 107→109 and does not need 00108. A database at 104 applies 00105–00107 and then 00109. |
| Queue state, prerequisites, waiting reason, next independent item | Draft. Main now contains #124. This branch merges that main without rewriting history. #126 stays separate. |
| Current developer, session and start time (the PR line controls writes) | Cursor, 28 December 2026 |
| Previous pushed full SHA | `8a46c33564c6f37a89019fe08c3f0d1d66988af6` |
| Checks run | After merging main `10c29a6`: `TestF36Baseline`, `TestF37MigrationGuard`, `TestGeo01IndiaGeography`, `TestGeo01UpgradeKeepsMasters`, `TestGeo01MigrationOrder`, `TestRouteInventory`, repository boundaries, readiness upgrade from the preceding schema, and frontend `tsc`. Clean install 0→109. Upgrade 104→109 and 107→109. 00108 is not applied. A later lower migration is applied, not skipped. Earlier full-size rehearsal: `TestGeo01FullSizeImport` with `GEO_FULL=1` (1,114,600 data rows, replay included). |
| Data effects, recovery and rollback | Preview writes only the import record and staged data rows. Reports and review files are counted and not staged. Apply adds rows and fills empty fields. Down migration removes only the new columns and tables. Live import is an operator step after a safety backup (`docs/GEO_01.md`) |
| Blockers, unpushed work and anything unknown | `SPJ-GEOGRAPHY-INDIA-2026.zip` (SHA-256 `347247e58c80493326c693e64bfecd2f57198b49850baf049d039062e2701074`) was not available here. The real ZIP was not previewed. The fixture uses the numbered layout, the report names, a review file with no code column, and V-/GP- rows that share an LGD code. |
