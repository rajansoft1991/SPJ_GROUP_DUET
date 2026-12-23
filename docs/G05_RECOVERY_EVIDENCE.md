# Group 05 · Recovery and production dependencies

Evidence only. Baseline main `20e7faafa35d9c5c7198d0f63e4061a7f825512f`. No change to PR #45, #46 or #47. No live server, real data or deployment was used. Synthetic PostgreSQL 17.12 only.

This record does not prove a production RPO of 15 minutes or RTO of 2 hours. Those targets still need measured proof on the owner's server. F28 HTTPS staging stays pending. F02 stays owner-deferred. B06 and F35 stay under their existing gates.

## 05.1 Database roles and client identity

On main, `deploy/docker-compose.yml` runs the database, API and daily backup as one login, `spj`. `DATABASE_URL` is `postgres://spj@db:5432/spj`. Separate owner, runtime and maintenance logins exist in `deploy/db-roles.sql` and `docs/DATABASE_ROLES.md`, and they are optional. The current Compose file does not set `MIGRATION_DATABASE_URL` or `MAINTENANCE_DATABASE_URL`.

PR #46 at `0802fbcc79882e5743e08e0e129a4d9a497dcda4` keeps `POSTGRES_USER: spj` in the base `deploy/docker-compose.yml`. Its `deploy/production/lib.sh` then sets `COMPOSE_FILE` to that base file plus `deploy/production/compose.prod.yml`. The overlay gives the serving API `DATABASE_URL` for `spj_runtime` and `MAINTENANCE_DATABASE_URL` for `spj_maintenance`, and the backup service uses the maintenance login with `role=spj_owner`. `owner_url` exports `MIGRATION_DATABASE_URL` for the owner only on a one-off release or setup run. The base file alone is not the production serving login. This review did not read a live VPS login, password or secret file. No live credential is inferred.

Main `deploy/Caddyfile` proxies `/api/*` to the API and does not replace client-supplied proxy headers. The API uses chi `RealIP`, and `httpx.ClientIP` reads the address after that middleware. A caller who can reach the API can send `X-Real-IP`, `True-Client-IP` or `X-Forwarded-For`. PR #46's Caddyfile strips `True-Client-IP` and sets `X-Real-IP` from the address Caddy sees. That change stays on #46. This branch does not copy it.

## 05.2 Backup, restore and recovery

Main `deploy/backup.sh` writes a dump, and on failure prints `backup FAILED` and returns 1. The daily loop calls `dump || true`, so the scheduler continues after a failure. A continued loop is not an alert.

Synthetic check on 2026-12-21, with the script's `/backups` path and `chown` redirected to a temporary folder because this user cannot change that ownership:

- `pg_dump` to `127.0.0.1:1` exited 1, printed `backup FAILED`, and left no dump.
- The same script against the disposable PostgreSQL 17 server wrote `spj-2026-12-21_1431.dump`.

Three restores stay separate. The application restore is the in-app path. `deploy/restore.sh` is the deployment script restore. The F08 drill restores a throwaway cluster and is not either of those. On current main `d90b096cd6a618b9bd9cd28fad1dc67111f6a28c`, `deploy/restore.sh`, `deploy/restore-db.sh`, `deploy/backup.sh` and `backend/internal/backup/handler.go` are the same blobs as on this branch. This comparison is a code read. It is not a new restore run.

| Topic | Application restore | Deployment restore | F08 rehearsal |
|---|---|---|---|
| Source and provenance | Upload checks the `PGDMP` signature and `pg_restore --list` (`backup.go` `Save` and `Verify`). `--list` reads the catalogue only. A readable catalogue does not prove the dump is complete or authentic. Restore runs `pg_restore` again and commits only if that finishes. F08 stored a readable but unappliable dump, then the restore failed and the database stayed unchanged. | `restore-db.sh` refuses an empty dump or one `pg_restore --list` cannot read, then restores into staging and requires schema history. A readable catalogue is not a complete or authentic backup. `restore.sh` refuses an API image with no release command. | Logical file checksum is checked before restore. Bad logical and physical material is refused. Recorded on main `20e7faa` in the table below. |
| Responsible role | Only a super admin. `handler.go` `superAdminOnly`. | The person who can run `./restore.sh` and type `RESTORE`. No application role check. | The CI job. No owner operator. |
| Pre-restore safety copy and retention | Makes `before-restore-` first. If that copy fails, nothing is restored. Daily cleanup deletes only `spj-*.dump` older than `BACKUP_KEEP_DAYS` (default 14). No automatic deletion of `before-restore-` files was found. How long those files stay is unverified beyond that. | Renames the live database to `spj_before_restore_<time>` and keeps it until dropped by hand. The script prints the drop command. | Throwaway clusters. No retained production copy. |
| Audit continuity | `backup.restore_requested` is written to the live database before the safety copy. A failed write stops the restore (`handler.go`, `audit.Record`). The terminal row is written after the database has been replaced: `backup.restored`, or `backup.restore_incomplete` if the release fails. A failed restore writes `backup.restore_refused` or `backup.restore_failed` into the unchanged live database. Detail is in the audit section below. | The script does not write an application audit row. The restored dump carries the audit rows that were in the backup. A later audit row after deployment restore was not observed in this review. | After logical restore, sign-in writes a later audit id. A failed application restore in the drill leaves the request and the outcome in the unchanged database. |
| Offsite evidence | Files stay in the backup folder. No off-server copy on main. | Same folder. No off-server copy. | CI moves the backup artifact to a second runner and keeps it 3 days. That simulates off-server storage. It is not the owner's storage. |
| Freshness failure, alert, next valid copy | On main, a failed daily dump prints `backup FAILED` and returns 1. The daily loop uses `dump \|\| true`, so it continues. That loop has no alert. The next successful dump writes a new `spj-*.dump`. The 2026-12-21 synthetic check wrote one dump after a refused unreachable dump. That check was not repeated in this round. #45 and #46 are separate proposals, compared below. | A refused restore leaves the live database unchanged. There is no freshness alert in the main script. | Bad material is refused. The F08 drill is not a production freshness alert. |

Main keeps the previous database as `spj_before_restore_<time>` and refuses a restore that cannot read the file.

F08 drill on main `20e7faa`, throwaway clusters, synthetic demo data:

| Measurement | Result |
|---|---|
| Source phase | `TestF08Source` PASS |
| Logical restore | PASS; schema 53; restore without role `erp_app` refused |
| Logical restore to a ready API | 1.752s |
| Point-in-time recovery | PASS; batch A 5 of 5; batch B after the target 0 of 5 |
| Point-in-time recovery to a ready API | 925ms |
| Recovery to latest | PASS; batch D not yet archived, 0 of 1 recovered |
| Loss window | 55.403s |
| Archive lag after the last commit | 54.517s |
| Recovery to latest, ready API | 981ms |
| Bad logical and physical material | refused; database unchanged or not opened |

These times are for this synthetic drill only. They are not a production RTO measurement. Off-server storage, WAL archiving on a real server, and freshness alerts are not set up on main. `docs/RECOVERY.md` already says that.

### Main, #45 and #46 backup alerts

Read only. Main `d90b096cd6a618b9bd9cd28fad1dc67111f6a28c` `deploy/backup.sh` blob `7567ef59387f107e06b607233542d632988d344b`. PR #45 head `34f085872c379bcddc697824d119c1b019e1a5d3`: `deploy/backup.sh` blob `1c999ce27995cf15793e68b7165aa82a8451af0c`, `scripts/ci/backup-alert-test.sh` blob `8b898fc89011d2669bb876992960808948060e5b`, `backend/cmd/api/support.go` blob `243a23c2f1b564bba08b31c3a46ed85942abdca1`. PR #46 head `0802fbcc79882e5743e08e0e129a4d9a497dcda4`: `deploy/production/backup.sh` blob `7b6f0a9320846efbb180d40a5a8e1b50631df95b`, `deploy/production/offsite-backup.sh` blob `99d3a1fe065c7ed8ef78099f0512ac12e6158e99`. Neither PR was modified, resumed, executed or imported.

| Step | Main daily loop | #45 proposal | #46 proposal |
|---|---|---|---|
| Emission | Failure prints `backup FAILED` and returns 1. The scheduled loop then continues. | Scheduled and manual failures print `msg=backup_failed` with `source` and `stage` (`directory`, `dump`, `ownership`, `publish`, `retention`). The scheduled loop still continues. | A failed daily run prints `backup FAILED` and writes `meta/last-daily-failed`. |
| Delivery | No collector and no receiver on main. | `api -support` turns a marker into one redacted `backup_failed` event on a test receiver. `docs/F31_SUPPORT.md` says this tool does not page an external service. Production delivery is not claimed. | `backup.sh health` is a local check. It is not an external delivery. No production receiver was read. |
| Freshness | The next successful dump is a new file. Nothing on main checks that a dump is recent. | The F31 note says a stopped scheduler needs a separate freshness check. The alert drill does not measure dump age. | Health is healthy when the last daily pair is present, non-empty, checksummed, and within 26 hours, and `meta/last-daily-failed` is not newer than that success. A new install with no daily result is healthy only within 26 hours of `meta/installed-at`. |
| Clearing | A later successful dump does not clear an earlier log line. There is no alert state to clear. | The drill checks that a failure marker reaches the test receiver. It does not show a later success clearing an earlier alert. | A later successful daily pair writes a newer `meta/last-daily-ok`. `meta/last-daily-failed` stays. Health reports healthy again when that success time is newer than the failure time. |

#45 CI run 50484840044 on `34f0858`, Backend job 155774509915, logged `F31 scheduled and manual backup alerts passed`, `F31 concurrent and repeated backup publication passed`, and `F31 signal cleanup, child exit and archive isolation passed`. That is the fixture drill and the test receiver. It is not a production page.

#46 CI run 50710868016 on `0802fbc`, job 156480812439 `Shell and compose checks`: backup publishing tests 67 passed, 0 failed, including `health: a failed daily backup after a good one: unhealthy` and `recovery: the next successful daily backup is healthy again`. Offsite tests with stand-in tools: 72 passed, 0 failed. Real rclone on a local-folder remote: 55 passed, 0 failed. Fault injection was skipped in that real-rclone run. This review did not rerun those tests.

#46 `offsite-backup.sh` sends a copy only after it matches its checksum record. The encrypted copy stays in `state/offsite-pending` until the remote object is read back and confirmed. A failed upload or move is retried on the next run with the same encrypted bytes. The CI log shows a failed upload, then `the next run sends it`. Not demonstrated here: a production page, an owner remote, or the skipped real-rclone fault injection. Owner infrastructure is still required: `age`, `rclone`, `OFFSITE_AGE_RECIPIENT`, `OFFSITE_REMOTE`, the private key kept off the server, and the systemd timer. Without that config the script exits 3 and changes nothing. No owner remote was read. #46 stays on HOLD.

### Restore source and audit

`pg_restore --list` checks that the catalogue can be read. It does not prove the archive is complete or authentic. Main upload and deployment staging both use that catalogue check. The application restore then applies the dump in one transaction. Deployment restore applies it into staging before any rename. F08 also checks the logical file SHA-256 before restore.

Application audit, from `backend/internal/backup/handler.go` and `backend/internal/audit/audit.go`:

1. After requests drain, `backup.restore_requested` is inserted into the live database. `audit.Record` returns an error if that insert fails, and the restore stops. `TestF29DataHandling` blocked that insert, got HTTP 503, and found no new safety copy. `record` also attempts the spool when an insert fails. Whether that refused request is later reconciled from the spool was not checked in the test lines read here.
2. The safety copy `before-restore-` is taken after that request row. `TestF29DataHandling` reads the safety copy and finds that attempt's `restoreId`.
3. If restore fails before commit, the live database is unchanged. The request row and the terminal `backup.restore_refused` or `backup.restore_failed` row stay in that live audit log. `TestF29DataHandling` and the F08 drill check that pair. A terminal write uses `audit.Write`. If that write fails, the row is spooled. `TestF29DataHandling` blocked `backup.restore_refused`, reconciled one spool row, and then found the request and the outcome.
4. After a committed replacement, the restored database holds the backup's audit rows. `checkCommittedRestore` expects one `backup.restor%` row for that file, the terminal `backup.restored` or `backup.restore_incomplete` row, with `committed=true`. The earlier `backup.restore_requested` row is not that surviving row. It remains in the `before-restore-` safety copy. A terminal write that fails after replacement is spooled by `audit.Write`. A test that reconciles that post-replacement spool was not found in this review.

Deployment restore writes no application audit row. Refusal before the swap leaves the live database unchanged: unreadable dump, failed staging restore, missing schema history, or connections still open. `restore.sh` then starts the API and web again and says the database was not changed. `TestRestoreScript` covers a restore refused while something still holds the database. After the swap, a failed release puts the kept database back when a fallback exists, and keeps the restored copy as `spj_failed_restore_<time>`. If there was no live database, nothing is put back and the API and web stay stopped. If the rollback itself fails, the script says to keep the API stopped. Those after-swap paths write no application audit row. This review did not rerun `TestRestoreScript`.

## 05.3 Workflow order

Main CI and PR #45 CI both use `concurrency.group: ci-${{ github.ref }}` and `cancel-in-progress: true`. A newer run on the same ref cancels the older one.

PR #45 at `34f085872c379bcddc697824d119c1b019e1a5d3` adds F30, F31, F32, F34 rehearsal and Compose image checks to `.github/workflows/ci.yml`. Its `scripts/ci/policy.mjs` requires exactly one workflow, `.github/workflows/ci.yml`. PR #46 adds `deploy.yml`, `infra.yml` and `server-check.yml`, and changes `deploy/restore.sh` and `deploy/rollback.sh`. Those three workflows would fail #45's inventory check until the combined tree is reviewed. Combined CI is an integration prerequisite. #46's deploy workflow stays off until the owner sets `SPJ_DEPLOY_ENABLED`.

Recommended order, without merging either PR:

1. Keep #46 paused until Rajan resumes it.
2. Finish and merge B06 / #45 only after its own review, owner merge and green post-merge main CI.
3. After #46 is resumed and reviewed, rebase or merge it onto the then-current main and run the combined CI, including #45's added jobs and #46's infrastructure checks.
4. Do not treat a cancelled older main run as proof that the later tip was checked.

## 05.4 PR #46 HOLD

The independent HOLD on #46 stays separate. The consolidated brief names four findings: conflicting restore or rollback identity on success, incomplete backup obligations at resolve, lost old protection records during a failed append, and permanent retention after clean deployments. The #46 handoff also records a later independent HOLD on `2427dbbd2c213139e237135a964de6be061b0127`. This Group 05 branch does not correct #46.

## Register

| ID | Status | Evidence |
|---|---|---|
| 05.1 DUET-002 DUET-011 | STILL-OPEN | Main Compose uses one `spj` login. #46 base Compose still names `spj`, and the production overlay uses separate runtime, maintenance and one-off owner logins. Main Caddy does not pin the client address. Live VPS login not read. |
| 05.2 CUR-008 DUET-012 DUET-013 DUET-024 | STILL-OPEN | The three restore paths stay compared above. Main's daily loop logs failure and continues, with no alert. #45 emits `backup_failed` to a test receiver. #46 records local health and retries an offsite copy. Production delivery, owner offsite storage, RPO and RTO stay unproven. #46 stays on HOLD. |
| 05.3 DUET-025 DUET-053 G02 G03 DUET-026 | OVERLAP-PR | #45 and #46 both change recovery or CI. Combined CI after integration is still required. |
| 05.4 PR46-SEPARATE | HOLD-RAJAN | #46 remains paused. Its four HOLD findings stay separate from this evidence. F02, F28, production RPO and production RTO stay separate and unproven. No correction on this branch. |
