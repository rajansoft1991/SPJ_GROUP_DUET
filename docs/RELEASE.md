# Release, start-up and rollback (F09)

From B02 on, the API never changes the database when it starts. Schema migrations and the
historical data updates (backfills) run only in one explicit command, the release command:

```
api -release
```

An ordinary start (`api` with no flags, as the Docker image runs it) only checks that the database
is ready for this build and then serves. If it is not ready, the API stops at once with a message
that says what to run, and the database is left exactly as it was.

With separate database logins (F10), `-release` and `-setup` use `MIGRATION_DATABASE_URL` (the
schema owner) and grant the runtime login in `DATABASE_URL`; see [DATABASE_ROLES.md](DATABASE_ROLES.md).

## Commands

| Command | What it does | When |
|---|---|---|
| `api -release` | Takes the release lock, checks compatibility, takes a safety backup if migrations are pending, applies the pending migrations, runs the historical backfills, loads the demo data when `SEED_DEMO=true`, then records the release in `release_state` and `release_log`. | After every update, before starting the new version. Safe to run again at any time. |
| `api -setup` | Runs the release first, then creates the first company and super admin (empty database only). | First install. |
| `api` | Ordinary start: preflight, compatibility check, serve. Changes no schema and no historical data. | Every start. |
| `api -release -no-backup` | As `-release` without the safety backup. Use only when another backup of this exact database exists. | When PG_BIN or BACKUP_DIR cannot be used. |
| `api -release -lock-wait 30m` | Waits up to 30 minutes for another release to finish (default 15 minutes). | Slow servers. |
| `api -release -while-serving` | Runs even though this build's API is connected. | Only when that API already answers 503 to business requests (not ready), as after a schema change outside the release. Never for an ordinary upgrade. |

`-migrate-only` is the older name for `-release` and does the same.

## What the compatibility check refuses

| Database | Ordinary start | `api -release` |
|---|---|---|
| Empty | Refuses: "no SPJ_GROUP_DUET schema yet. Run "api -release" (or "api -setup")" | Builds the schema |
| Older schema (migrations pending) | Refuses: "the schema is at version N and this build needs M … Run "api -release"; it takes a safety backup first" | Safety backup, then migrations and backfills |
| Schema current, backfills not finished (a release was interrupted) | Refuses: "the historical data updates … have not finished. Run "api -release"" | Finishes the backfills |
| Backfill record written for another schema version (migrations applied outside the release) | Refuses: "the historical data updates were recorded for schema N but the schema is now M … Run "api -release"" | Runs the backfills for the current schema and records it |
| Backfill record from a newer build | Refuses: "its historical data updates are at version N and this build knows M …" | Refuses, changes nothing |
| Newer than this build (a later version upgraded it) | Refuses: "it has migration N, which this build does not know …" | Refuses, changes nothing |
| Ready | Serves | Checks, applies nothing, logs one row |
| Any, while this build's API is still serving it | (already serving) | Refuses, changes nothing: "the API is still serving this database … Stop the API and the web app first" |

The backfill record (`release_state`) counts only when its backfill version is this build's and
its `schema_version` is the schema version now applied; start-up and `/health/ready` check both.

Messages never include connection details or secrets.

## Maintenance window

Each migration runs in its own transaction and commits on its own; there is no single transaction
around the whole upgrade, so nothing rolls the schema back automatically. A release that stops at
migration N keeps every migration before N: the database is then partly upgraded, and neither the
old nor the new version should write to it. So every release runs with the writers stopped:

1. Take a backup, then stop the API and the web app (`docker compose stop api web`, or stop
   `api.exe` on the local PC).
2. Run `api -release`. It refuses, and changes nothing, while this build's API still has a
   connection to the database (the serving API names its connections `spj_group_duet_api`).
   Builds before B02 do not name their connections, so stopping them is the operator's step.
3. If the release stops part-way, keep the API stopped and either fix the cause and run the
   release again (it carries on from the first migration not applied), or roll back (below).
   Do not start the old version on the partly upgraded database: release 41ac3c5 has no check of
   its own and would start and write to it (shown in TestReleaseFailedUpgradeAndRollback).
4. Start the new version only after the release reports success.

## Safe retry

- **Concurrent releases.** A PostgreSQL advisory lock lets one release run at a time; the others
  wait, then find nothing to apply. Tested with three at once: one applies the migrations and
  takes the only safety backup, the others are no-ops, and no migration row or posting is
  duplicated.
- **Interrupted inside a migration.** Each migration runs in its own transaction. A release killed
  in the middle keeps every finished migration and nothing of the one it was in; the next release
  carries on from there.
- **Interrupted inside the backfills.** The schema is current but `release_state` has no record,
  so start-up refuses; the next release finishes the backfills. Backfills only fill what is missing
  and postings are unique per document, so nothing is posted twice.
- **Failed migration.** The release stops with the failed migration rolled back and names the
  safety backup. The migrations before it stay committed, so the database is partly upgraded and
  this build refuses to start on it. Fix the cause and run the release again, or roll back
  (below); no applied migration is ever edited.

## Rollback

The safety backup is written to `BACKUP_DIR` as `before-release-YYYY-MM-DD_HHMMSS.dump` before any
migration runs, and shows on the *Database Backup* screen as "Before an upgrade". To roll back:

1. Keep the API and web app stopped and go back to the earlier version's code or image.
2. Restore that file with `deploy/restore.sh` (server), as for any backup. It restores into a
   staging database first and keeps the partly upgraded one as `spj_before_restore_<time>`, so the
   rollback itself can be undone. The file contains the database exactly as it was when the
   release began.
3. Start the earlier version.

Anything entered after the release is lost by a rollback, so take a fresh backup first if the new
version has been used. Tested: the restored safety backup matches the pre-release database table
by table and the earlier release (41ac3c5) starts on it.

## Upgrade procedure

**Server (Docker).** The compose file is unchanged; the release is one extra command:

```bash
sudo docker compose exec backup /bin/sh /backup.sh now   # a daily-style backup as well
git pull
sudo docker compose build
sudo docker compose stop api web                          # the maintenance window starts
sudo docker compose run --rm api -release                 # safety backup, migrations, backfills
sudo docker compose up -d
```

The API and the web app stay stopped from `stop` until `up -d`. If `api -release` stops, leave them
stopped, read the message, then run it again or roll back (above).

**Local Windows PC.**

```powershell
cd backend
git pull
go build -o bin\api.exe .\cmd\api
# stop the running api.exe first
.\bin\api.exe -release
.\bin\api.exe
```

## Tests

`backend/internal/release/release_db_test.go`, run in CI by the *Release command (F09)* job on
PostgreSQL 17 against throwaway `spj_rel_*_test` databases, with this build and release 41ac3c5
(schema 36):

| Test | Proves |
|---|---|
| TestReleaseCleanInstall | Start refuses an empty database and creates nothing; release builds the schema; two starts change nothing; a second release applies nothing |
| TestReleaseUpgradeFromPreviousRelease | Start refuses the older database unchanged; release takes one safety backup, keeps every count and total; two starts change nothing; a repeated release adds nothing; a missing standard account is restored by the release, never by start-up |
| TestReleaseConcurrentStarters | Three releases at once: one upgrade, one safety backup, no duplicate migration or posting; three starts at once change nothing |
| TestReleaseInterruptedMigrationResumes | Killed inside migration 39: 37 and 38 kept, nothing of 39; start refuses; release resumes |
| TestReleaseInterruptedBackfillResumes | Killed inside the ledger backfill: start refuses; release finishes with no duplicate posting |
| TestReleaseRefusesNewerDatabase | A database with an unknown migration: start and release both refuse and change nothing |
| TestReleaseFailedUpgradeAndRollback | Migration 39 fails after 37 and 38 committed: 39 is rolled back, 37 and 38 stay, this build refuses the partly upgraded database; the safety backup restores to the pre-release database and the earlier release starts on it; after the fix the release completes |
| TestReleaseChecksBackfillRecordAgainstSchema | A backfill record from an earlier schema makes start-up refuse until the release runs; one from a newer build is refused by start-up and the release, unchanged |
| TestReleaseNeedsServingAPIStopped | While this build's API serves, the release refuses and changes nothing; after the API stops it runs |
| TestRestoreScript | `deploy/restore.sh` as written: a bad file or a busy database changes nothing, a failed release puts the old database back, a good backup is restored and released with the old database kept |

The F07 regression harness now runs `-migrate-only` before starting each build, and the F08 drill
does the same.
