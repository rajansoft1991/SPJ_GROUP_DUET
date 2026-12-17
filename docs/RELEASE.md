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
- **Restore not finished.** A restore (in the app, or `deploy/restore.sh`) records itself in
  `restore_pending` in the same step that puts the restored data in place. Until a release has
  finished on that database, start-up refuses and a running API turns business requests away
  (`restore_incomplete`), even when the backup is of this schema and its own release records look
  complete, and even after a restart. Only a finished release deletes the row (the restores it saw
  when it took the lock), together with its `release_log` row; the API then drops every permission
  it cached before the restore before it serves again.

## Rollback

The safety backup is written to `BACKUP_DIR` as `before-release-YYYY-MM-DD_HHMMSS.dump` before any
migration runs, and shows on the *Database Backup* screen as "Before an upgrade". It holds the
database exactly as it was when the release began, so it goes with the release that ran before.

Going back to an earlier release uses **`deploy/rollback.sh` from this (the newer) version**. Do not
use `deploy/restore.sh` for it: it is for this version's images, ends with this version's release
(a forward migration) and refuses an earlier image before changing anything. Do not use the earlier
version's own `restore.sh` either: before B02 it drops the database before restoring.

Server (Docker), with `<commit>` the earlier release to go back to (for the release B02 started
from, `b0bbb3862084b7b5503113d5cbd46477f47ca247`):

```bash
ref=<commit>
commit=$(git rev-parse "$ref")
git worktree add ../spj-previous "$commit"            # the earlier code beside this checkout
sudo docker build --label org.spj-group-duet.commit=$commit -t spj-api ../spj-previous/backend
sudo docker build --label org.spj-group-duet.commit=$commit --build-arg API_URL=http://api:8080 \
  -t spj-web ../spj-previous/frontend
cd deploy
sudo ./rollback.sh backups/before-release-YYYY-MM-DD_HHMMSS.dump "$commit"   # asks you to type ROLLBACK
```

The image names are the ones `docker-compose.yml` uses, so no compose change is needed; the label
ties each image to the commit. `rollback.sh` then:

1. refuses unless both images carry the commit's label, and reads the schema that commit's
   migrations end at (40 for `b0bbb38`) from git;
2. stops `api`, `web` and `caddy` (no writer and no outside request from here on), restores the file
   into a staging database and refuses unless the backup is at exactly that schema;
3. runs the earlier build's own start-up steps (`-migrate-only`: its migrations, which must find
   nothing to do, and its historical updates) on the staging copy, and refuses unless that works and
   the schema is unchanged;
4. only then renames the current database to `spj_before_restore_<time>` (kept whole) and puts the
   staging copy in its place;
5. starts the earlier API alone, waits for its health check and checks the schema again; only then
   starts `web` and `caddy`.

It never runs `-release`. A failure in steps 1 to 3 changes nothing.

From step 4 on the restored copy has the live name, and every command is checked (an unchecked
failure would end the script with the copy live and nothing put back). Any failure in step 5 goes
the same way, whether the earlier API starts and stays unhealthy, `docker compose up -d api` itself
exits with an error (even when it started the container), or the schema check fails:

1. `docker compose stop api`, then `docker compose ps --status running -q api` must list nothing.
   Only when Docker answers and the API is confirmed stopped does anything else happen, so nothing
   writes to either database while it goes back.
2. With an earlier database, `restore-db.sh rollback` puts it back by name. It waits up to 10
   seconds for the stopped API's sessions to end and refuses while anything is still connected
   (PostgreSQL itself refuses the rename then too), checks by its database oid (recorded at the
   swap; a rename keeps it) that the database going back is the one set aside, renames the restored
   copy to `spj_failed_restore_<time>` (kept) and checks the oid again under the live name. With no
   earlier database there is nothing to put back, and the script says so.
3. `web` and `caddy` are never started, and the script ends with an error.

The script stops changing anything and fails closed when it cannot be sure: the API not confirmed
stopped, Docker or the database not answering, the earlier database missing, or putting it back
failing. It then keeps every copy, lists the databases it can see (or says it cannot), names the
kept database and its oid, and prints `ROLLBACK NOT FINISHED` with the steps to finish by hand:

```bash
sudo docker compose stop api                       # then: sudo docker compose ps --status running api lists nothing
sudo docker compose cp restore-db.sh db:/tmp/spj-restore-db.sh
sudo docker compose exec -T -e SPJ_DB=spj -e PGUSER=spj db sh /tmp/spj-restore-db.sh rollback spj_before_restore_<time> <oid>
```

Then rebuild this (newer) version's images and start them, as below. Nothing is dropped on any path;
if no database is named `spj` after a failed rename, the message says which name holds which copy.
To serve the newer version again after a refused or failed rollback, rebuild its images
(`sudo docker compose build`) and `sudo docker compose up -d`.

After a successful rollback the earlier version serves. To stay on it, check out that version
(`git checkout "$commit"`), so a later `docker compose build` builds it and not the newer one; the
newer database stays as `spj_before_restore_<time>` until you drop it (the command is printed).
Anything entered after the release is lost by a rollback, so take a fresh backup first if the newer
version has been used.

Tested: `TestRollbackScript` runs `deploy/rollback.sh` as written, with the real build of `b0bbb38`
behind a stand-in for `docker` (not Docker: commands for the database container go to a disposable
PostgreSQL, `run api` and `up api` run that build). After the rollback the schema is 40, every table
matches the database before the release, the earlier API reports healthy and the upgraded database
is kept unchanged. It also covers an image from another commit, a backup of another schema, the
earlier build failing on the staging copy, the earlier API not serving (database put back) and no
earlier database (nothing put back, services stopped). Correction Round 3 added the command
failures after the swap: `up -d api` exiting 17 with and without the API started, and the schema
check exiting 22 (each puts the database back, with the API stopped and checked stopped first and
the restored copy kept; with no earlier database, nothing is put back and the services stay
stopped), and the fail-closed cases: an API that cannot be stopped, the database not answering and
the earlier database missing (nothing more changed, the kept database whole and named, and the
printed steps, run as written, put it back). These are stand-in failures of `docker`, not of real
Docker. `TestReleaseFailedUpgradeAndRollback` checks
that the safety backup matches the pre-release database table by table and that release 41ac3c5
starts on it.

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
| TestRestoreScript | `deploy/restore.sh` as written: a bad file or a busy database changes nothing, a failed release puts the old database back (or, with no earlier database, keeps the services stopped and leaves the restored copy marked unfinished in `restore_pending`, so this version's API will not start on it), a good backup is restored and released with the old database kept and no unfinished mark left |

The F07 regression harness now runs `-migrate-only` before starting each build, and the F08 drill
does the same.
