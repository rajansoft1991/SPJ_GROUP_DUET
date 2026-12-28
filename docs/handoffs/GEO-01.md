# GEO-01 handoff

| Field | Entry |
|---|---|
| Assignment, ID, original branch → main, PR and permitted paths | GEO-01 India geography fields and bulk import; `cursor-geo-01-india-geography-9bfb` (the remote branch `cursor` blocks the `cursor/` prefix, as for #124) → `main`; draft PR; masters, migration, screens, CI and docs |
| Reserved files, schema objects, migration numbers, API routes and named registrations | `00109_india_geography.sql`; columns on `reference_entries`; tables `geography_imports`, `geography_import_rows`; routes `/masters/geography/imports` (GET, POST), `/{importID}` (GET), `/{importID}/apply` (POST); commands `-geography-preview`, `-geography-apply`, `-geography-operator` |
| Peer branch and head checked, overlap decision, upstream owner and next safe integration point | #124 head holds 00105–00107; #126 (`duet-d3` at `3d22ac8`) holds `00108_plugin_registry.sql`. Neither was touched. 00109 is the next free number |
| Queue state, prerequisites, waiting reason, next independent item | Draft; merge order must be #124, then #126, then this PR, because the migration runner refuses a database whose version is past an unapplied migration |
| Current developer, session and start time (the PR line controls writes) | Cursor, 28 December 2026 |
| Previous pushed full SHA | `f5e56bad02acf32cc06b85e6fb07ae0207fa5c1d` |
| Checks run | `TestGeo01IndiaGeography`, `TestGeo01UpgradeKeepsMasters`, `TestReferenceCatalogues`, route inventory, archcheck, frontend typecheck, lint and refcat tests |
| Data effects, recovery and rollback | Preview writes only the import record and staged rows. Apply adds rows and fills empty fields. Down migration removes only the new columns and tables. Live import is an operator step after a safety backup (`docs/GEO_01.md`) |
| Blockers, unpushed work and anything unknown | The validated ZIP `SPJ-GEOGRAPHY-INDIA-2026.zip` is on Rajan's PC and was not available here; only synthetic packages were tested. Its column names must match `docs/GEO_01.md` |
