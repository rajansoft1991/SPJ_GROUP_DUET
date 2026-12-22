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

Three restores stay separate. The application restore is the in-app path. `deploy/restore.sh` is the deployment script restore. The F08 drill restores a throwaway cluster and is not either of those. On current main `d90b096cd6a618b9bd9cd28fad1dc67111f6a28c`, `deploy/restore.sh`, `deploy/restore-db.sh`, `deploy/backup.sh` and `backend/internal/backup/handler.go` are the same blobs as on this branch `9431042`. This comparison is a code read. It is not a new restore run.

| Topic | Application restore | Deployment restore | F08 rehearsal |
|---|---|---|---|
| Source and provenance | Upload is kept only if `pg_restore` can read it (`backend/internal/backup/backup.go` `Save`). Restore uses a stored file name. | `restore-db.sh` refuses an empty or unreadable dump (`pg_restore --list`), requires schema history, and `restore.sh` refuses an API image with no release command. | Logical file checksum is checked before restore. Bad logical and physical material is refused. Recorded on main `20e7faa` in the table below. |
| Responsible role | Only a super admin. `handler.go` `superAdminOnly`. | The person who can run `./restore.sh` and type `RESTORE`. No application role check. | The CI job. No owner operator. |
| Pre-restore safety copy and retention | Makes `before-restore-` first. If that copy fails, nothing is restored. Daily cleanup deletes only `spj-*.dump` older than `BACKUP_KEEP_DAYS` (default 14). No automatic deletion of `before-restore-` files was found. How long those files stay is unverified beyond that. | Renames the live database to `spj_before_restore_<time>` and keeps it until dropped by hand. The script prints the drop command. | Throwaway clusters. No retained production copy. |
| Audit continuity | Restore writes `backup.restore_requested` and `backup.restored`. An audit outage stops the restore before the safety copy. | The script does not write an application audit row. The restored dump carries the audit rows that were in the backup. A later audit row after deployment restore was not observed in this review. | After logical restore, sign-in writes a later audit id. Recorded in `drill_test.go`. |
| Offsite evidence | Files stay in the backup folder. No off-server copy on main. | Same folder. No off-server copy. | CI moves the backup artifact to a second runner and keeps it 3 days. That simulates off-server storage. It is not the owner's storage. |
| Freshness failure, alert, next valid copy | A failed daily dump prints `backup FAILED` and returns 1. The daily loop uses `dump \|\| true`, so it continues. No alert was found. The next successful dump writes a new `spj-*.dump`. The 2026-12-21 synthetic check wrote one dump after a refused unreachable dump. That check was not repeated in this round. | A refused restore leaves the live database unchanged. There is no freshness alert in the script. | Bad material is refused. There is no production freshness alert. |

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
| 05.2 CUR-008 DUET-012 DUET-013 DUET-024 | STILL-OPEN | The three restore paths are compared above. Daily backup failure is logged and the loop continues, with no alert found. F08 synthetic drill passed earlier. Production RPO/RTO, offsite copy and alerts are unproven. |
| 05.3 DUET-025 DUET-053 G02 G03 DUET-026 | OVERLAP-PR | #45 and #46 both change recovery or CI. Combined CI after integration is still required. |
| 05.4 PR46-SEPARATE | HOLD-RAJAN | #46 remains paused. Its four HOLD findings stay separate from this evidence. F02, F28, production RPO and production RTO stay separate and unproven. No correction on this branch. |
