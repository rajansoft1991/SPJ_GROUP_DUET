# F34 · Combined release rehearsal

Status on 22 December 2026: the rehearsal on the integrated candidate reached schema 59. VERIFIED only for what a
throwaway cluster can show. There is no deployed server, so the items under [Limits](#limits-and-exceptions)
stay with Rajan.

## What runs

`TestF34Rehearsal` in `backend/internal/recovery/f34_rehearsal_test.go` runs one flow with two builds of the
API: the previous release (`5202ca4`, main before B05, schema 46) and the candidate (this PR). The CI job
**Release rehearsal (F34)** builds both and must not skip.

1. **Fresh install.** The candidate's release command on an empty database, readiness 200, admin sign-in.
2. **Previous release in use.** The previous release installs on a cluster with WAL archiving, posts a journal
   and makes a sales invoice. A physical base backup is taken.
3. **Upgrade.** The candidate's `-release` takes one `before-release-` safety backup, applies every migration
   after the previous release through the candidate build's current schema, and the earlier entry is still
   posted. The test fails if the fresh install, the upgrade or the recovered database is not at that current
   schema. Readiness 200.
4. **Access matrix.** Through the API: a role with invoice View and a company grant (privilege change), then
   own records only (ownership change), then revocation and a new grant. Each step is checked from the
   reader's own session and has its audit row (`role.created`, `role.permissions_saved`,
   `access.grant_created`, `role.own_records_saved`, `access.grant_revoked`).
5. **Failure and recovery.** After WAL is archived, the server stops without a clean shutdown. A new cluster
   restores the base backup taken **before** the upgrade, verifies it against its manifest and the archive,
   and replays all WAL, so the schema change and the access changes are recovered together. Every table,
   key totals, foreign keys (all validated), database roles and the end of the audit trail match the lost
   server. The candidate serves it, the reader still sees own records only and another company stays
   refused, a further revocation takes effect, and both append-only audit triggers are present.
6. **Rollback.** The release's safety backup is restored on another cluster (role `erp_app` created first, as
   `deploy/restore.sh` does). It is at schema 46, holds the pre-upgrade entry and none of the later changes,
   and the previous release serves it with readiness 200.

## Candidate checks added after the first rehearsal

The report counts the two posted journal probes by their distinct IDs on the recovered database.
A missing or unposted probe fails the test. The rollback must exclude the later journal entirely.
The rehearsal also fails for negative durations, a recovery above two hours or local archive lag over
15 minutes. These are synthetic test limits. They do not measure an off-server transfer or prove production
capacity. Use the PR's final Release rehearsal job for the current measurements.

## Evidence on the integrated candidate

CI [Release rehearsal (F34)](https://github.com/rajansoft1991/SPJ_GROUP_DUET/actions/runs/51162936821/job/158012658118)
on `ae46f1f0e37a3230d8d3c43b80e7f3a660e7bb9a` passed. A local PostgreSQL 17 run of the same head upgraded 46 to 59, recovered 2 journal probes with 0 lost, and rolled back to schema 46 in 72 s. Fresh install schema 59. Recovery to a ready API 640 ms. Archive lag 57.901 s. The earlier CI record on `9fa2e6f` remains below.

CI [Release rehearsal (F34)](https://github.com/rajansoft1991/SPJ_GROUP_DUET/actions/runs/51056712892/job/157642312926)
on `9fa2e6f426d571e18f91136ea7edd011c6044d52`, PostgreSQL 17.12, `archive_timeout` 60 s, previous release
`5202ca4`: **PASS** in 68 s.

| Measure | Result |
|---|---|
| Fresh install to readiness | 1.371 s, schema 59 |
| Upgrade 46 → 59 with safety backup | 0.438 s |
| Access matrix | granted 200 (1 invoice), own records 200 (0), revoked 403, granted again 200 (0) |
| Recovery to a ready API (restore, verify, replay, start) | 0.666 s |
| Archive lag after the last commit (loss window) | 57.671 s with `archive_timeout` 60 s |
| Committed entries checked / lost | 2 / 0 |
| Audit trail end, foreign keys | 21 / 21, 310 / 0 not validated |
| Rollback restore to the previous release ready | 1.428 s, schema 46 |

The earlier local PostgreSQL 16 run on 19 December 2026 upgraded 46 to 53. That schema is no longer the
candidate schema. Use the PR's final Release rehearsal job after any later revision.

## Earlier evidence

Local run on 19 December 2026, PostgreSQL 16.15, `archive_timeout` 20 s, candidate built from this branch,
previous release `5202ca4`: **PASS** in 29 s. Fresh install schema 53. Upgrade 46 to 53.

## Limits and exceptions

These need Rajan's written acceptance before F35, or work on a real server:

- **Production size.** Synthetic data is a few megabytes. Restore times here do not prove the 2-hour RTO;
  repeat on the first real server with real volume.
- **Deployed revision.** Nothing is deployed. F28 (HTTPS staging) stays PENDING, so ingress, cookies and
  browser behaviour on a server are not rehearsed.
- **Off-server copy.** WAL and backups stay on the same machine. The 15-minute RPO depends on the off-server
  copy described in [RECOVERY.md](RECOVERY.md), which does not exist yet.
- **Rollback loses later work.** The safety backup holds only data from before the upgrade. Before rolling
  back a server that took new entries, recover them from WAL or record them for re-entry.
- **Database login split.** The rehearsal uses one database login. The owner, runtime and maintenance split is
  covered separately by F10 (`internal/dbroles`).
- **F02** branch protection stays PENDING with its accepted risk.

## Recovery

The rehearsal adds a test and a CI job only. No migration, application change or data change. Revert the
commit to remove it.
