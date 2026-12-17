# SPJ_GROUP_DUET backup and recovery

This page says how SPJ_GROUP_DUET data is backed up and recovered today, what the F08 drill proves,
and what an owner still has to set up on a real server. Targets come from
[TECHNICAL_BASELINE.md](TECHNICAL_BASELINE.md): recovery time (RTO) at most 2 hours, data loss (RPO)
at most 15 minutes, a daily full backup, PostgreSQL WAL archiving with point-in-time recovery,
independent off-server storage, integrity checks and restore drills.

Nothing here is a production guarantee. The drill runs on synthetic data in throwaway clusters. It
proves the method and measures it at that size; F34 repeats it in the release rehearsal.

## What exists today

| Piece | Where | What it does |
|---|---|---|
| Daily logical backup | `deploy/backup.sh` (backup service in `deploy/docker-compose.yml`) | `pg_dump -Fc` at `BACKUP_TIME` (02:30 India time), written under a temporary name and renamed when complete, kept for `BACKUP_KEEP_DAYS` (14) days in `deploy/backups` |
| Backup on demand, upload, download, restore | Database Backup screen, `internal/backup` | `pg_dump --format=custom --no-owner`; an upload is accepted only if `pg_restore --list` reads it; a restore first turns new requests away and waits (up to a minute, else it stops unchanged) until running requests have finished, so every write the app accepted is in the safety copy; it then makes the safety copy, empties the schema and loads the file in one transaction that commits only when `pg_restore` finished cleanly, so a failed restore changes nothing; the same transaction writes a `restore_pending` row, so if the release after it fails or the API stops before it, the API stays live but refuses business requests (`restore_incomplete`), and a restarted API refuses to start, until `api -release -while-serving` has finished (only a finished release deletes the row, then cached permissions are dropped before traffic resumes); every action is in the audit log |
| Manual restore | `deploy/restore.sh` with `deploy/restore-db.sh` | Stops the API and web, checks the file (`pg_restore --list`), creates role `erp_app` (a cluster object a `pg_dump` file does not carry) and restores into a separate staging database. Only when that worked, and nothing else is connected, is the live database renamed to `spj_before_restore_<time>` (kept whole) and the staging database given its name. `api -release` then runs; if it fails, the old database is put back and the restored copy kept as `spj_failed_restore_<time>`. The old database is dropped only by hand, after checking (the command is printed). If the release fails and there was no live database, nothing is put back and the API and web stay stopped. The script refuses an earlier version's image before changing anything. Tested as written in `TestRestoreScript` |
| Rollback to an earlier release | `deploy/rollback.sh` with `deploy/restore-db.sh` | With the safety backup taken before an upgrade and the earlier release's images (labelled with its commit): staging restore, schema must equal that commit's, the earlier build's start-up checked on the staging copy, then the swap (current database kept as `spj_before_restore_<time>`), the earlier API checked healthy before web and caddy start; any failure after the swap stops the API, checks it stopped and puts the database back by name (checked by oid), or fails closed with every copy kept and the steps to finish by hand; never a forward migration. Procedure in [RELEASE.md](RELEASE.md#rollback). Tested in `TestRollbackScript` with the real build of `b0bbb38` |

What is not set up on any server yet: WAL archiving, base backups, an off-server copy, automatic
integrity checks and scheduled restore drills. Production Docker configuration is unchanged by B02.

## What the F08 drill proves

The drill is `backend/internal/recovery` (a Go test package). It needs a built API binary
(`SPJ_RECOVERY_API`) and PostgreSQL binaries (`SPJ_PG_BIN`). Every cluster is made with `initdb`
(data checksums on) in a temporary folder, listens only on 127.0.0.1 on a free port with its own
socket folder, and is removed at the end. It never connects to any other server and never stops or
drops a cluster it did not make. Without both variables the tests skip, unless
`SPJ_REQUIRE_DB_TESTS=1`, which turns that into a failure.

CI runs it in two jobs on two separate GitHub-hosted runners (`recovery-source`, then
`recovery-restore`). Only the backup material moves between them, as a workflow artifact kept for
3 days. The restore runner is a genuinely different machine; GitHub's artifact storage stands in for
off-server storage. That is a simulation of an off-server copy, not the owner's own storage.

**Source phase** (`SPJ_RECOVERY_PHASE=source`):

1. A source cluster with `wal_level = replica`, `archive_mode = on`, an archive command that copies
   each finished WAL file under a temporary name and renames it (never overwriting), `archive_timeout`
   60 seconds and `track_commit_timestamp = on`. The API migrates it and loads the demo seed.
2. A physical base backup: `pg_basebackup -Ft -X none -c fast` with a SHA-256 backup manifest. The
   WAL it needs comes only from the archive.
3. The application's own backup, made through the Database Backup endpoint, with its SHA-256.
4. Five synthetic journals (batch A) made and approved through the API, each commit time read from
   PostgreSQL; a fingerprint of the database; the target time; five more journals (batch B).
5. The drill waits, without forcing a WAL switch, until `archive_timeout` has archived batch B and
   records how long that took. Then one more journal (batch D) and an immediate stop: the source is
   lost with batch D not yet archived.

**Restore phase** (`SPJ_RECOVERY_PHASE=restore`), on the other runner:

- **Logical restore to a separate cluster.** The backup file's checksum is checked first. A restore
  without role `erp_app` is refused and leaves nothing behind; after creating the role as
  `deploy/restore.sh` does, the restore matches the source on schema version, every table (row count
  and a hash of every row), key totals (journals and their debit and credit totals, invoices, stock
  quantities, users, roles and permission grants), foreign keys (all validated), database roles and
  the audit trail. The API then starts on it, signs in and lists journals, and its next audit row
  follows the restored ones.
- **Bad material.** Missing, truncated, damaged, unreadable and non-backup files are each refused,
  and the restored database stays exactly as it was. Through the API, a non-backup upload gets 422,
  a truncated one is refused at upload, and a readable backup that cannot be applied fails with
  `restore_failed` and rolls back; the only new audit rows are the upload and the safety copy. The
  good backup file is unchanged at the end.
- **Point-in-time recovery.** The base backup is unpacked and checked with
  `pg_verifybackup --wal-directory` against the archive, then replayed to the target time. All of
  batch A is back, none of batch B, and the database matches the source's fingerprint at the target,
  roles included. The report gives the target time, the recovered cutoff (last commit replayed), the
  commit recovery stopped before, and the time to validated readiness (unpack, verify, replay, API
  up, sign-in and a read).
- **Recovery to the latest archived WAL**, as after losing the server: batches A and B are back and
  the loss window (moment of loss minus last recovered commit) is measured and must be at most
  15 minutes.
- **Bad physical material.** A base backup with one damaged data file is refused by
  `pg_verifybackup`. With the base backup's start segment missing, recovery stops with "could not
  locate required checkpoint record"; with a later segment missing, it stops with "recovery ended
  before configured recovery target was reached". Neither opens the database.

Measured figures for each CI run are in `docs/evidence/b02/` (see the B02 handoff for the run used).

### Run it locally

```sh
cd backend
go build -o /tmp/spj-api ./cmd/api
go test -c -o /tmp/recovery.test ./internal/recovery
# as an ordinary user (PostgreSQL refuses to run as root)
SPJ_RECOVERY_API=/tmp/spj-api SPJ_PG_BIN=/usr/lib/postgresql/17/bin SPJ_REQUIRE_DB_TESTS=1 \
  /tmp/recovery.test -test.v -test.timeout 25m
```

`SPJ_RECOVERY_ARCHIVE_TIMEOUT` (seconds) shortens the archive wait for a quick local run;
`SPJ_RECOVERY_DIR` and `SPJ_RECOVERY_PHASE` split the phases; `SPJ_RECOVERY_REPORT` names the
folder for `report-<phase>.json` and `.md`.

## Proposed policy for a real server (for the owner to approve)

These are the owner's decisions to carry out when a server exists. B02 changes no server, credential
or production configuration.

| Topic | Policy |
|---|---|
| Daily full backup | Keep the daily `pg_dump` (application restore and portability) and add a weekly physical base backup (`pg_basebackup` with a manifest) for point-in-time recovery |
| WAL archiving | `wal_level = replica`, `archive_mode = on`, `archive_timeout` at most 300 seconds (the drill uses 60), and an archive command that writes atomically and never overwrites. RPO is then about `archive_timeout` plus the time to copy off the server, within 15 minutes |
| Retention | At least 14 daily logical backups, and every base backup with all WAL from it onward for the same 14 days, so any moment in that window can be recovered |
| Off-server storage | Base backups, WAL and daily dumps copied to storage the database server cannot delete (another machine or an object store with versioning or object lock), in a different place from the server. Until that exists, a server loss can lose everything since the last copy taken off it |
| Encryption | Encrypted in transit (TLS or SSH) and at rest on the off-server store, with the key kept apart from the backups and its holder named. A lost key makes the backups useless |
| Integrity | SHA-256 recorded for each dump, `pg_restore --list` on each dump, `pg_verifybackup` on each base backup, and a daily check that the archiver has no failures (`pg_stat_archiver`) |
| Restore drills | Monthly: restore the latest dump to a separate server and run point-in-time recovery to a chosen time, comparing as the F08 drill does and recording elapsed time and loss. Also after any PostgreSQL major upgrade |
| Roles | Database roles are cluster objects: a dump does not carry them, a base backup does. Restoring a dump onto a new server creates role `erp_app` first (`deploy/restore.sh`). With separate logins (F10, [DATABASE_ROLES.md](DATABASE_ROLES.md)), run `deploy/db-roles.sql` on the new database before the restore, restore with the maintenance login, then run `api -release`, which grants the runtime login again |
| Ownership | Rajan (owner) decides storage, keys and who may restore; the person running the server carries out backups, checks and drills and reports failures the same day. Named people to be recorded when the server is set up |

## Limits of this evidence

- Synthetic seed data only, a few megabytes; restore times are seconds. They do not show a 2-hour
  RTO at production size. F32 measures size and F34 repeats recovery in the release rehearsal.
- The off-server copy is simulated by a CI artifact moved between two GitHub runners. It is not
  storage the owner controls, and is deleted after 3 days.
- The loss window is measured with `archive_timeout` 60 seconds and no network copy; a real copy off
  the server adds its own delay.
