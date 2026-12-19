# F34 · Combined release rehearsal

Status on 19 December 2026: rehearsal implemented and passing on synthetic data. VERIFIED only for what a
throwaway cluster can show. There is no deployed server, so the items under [Limits](#limits-and-exceptions)
stay with Rajan.

## What runs

`TestF34Rehearsal` in `backend/internal/recovery/f34_rehearsal_test.go` runs one flow with two builds of the
API: the previous release (`5202ca4`, main before B05, schema 46) and the candidate (this PR). The CI job
**Release rehearsal (F34)** builds both and must not skip.

1. **Fresh install.** The candidate's release command on an empty database, readiness 200, admin sign-in.
2. **Previous release in use.** The previous release installs on a cluster with WAL archiving, posts a journal
   and makes a sales invoice. A physical base backup is taken.
3. **Upgrade.** The candidate's `-release` takes one `before-release-` safety backup, applies migrations 47 to
   53, and the earlier entry is still posted. Readiness 200.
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

## Earlier evidence

Local run on 19 December 2026, PostgreSQL 16.15, `archive_timeout` 20 s, candidate built from this branch,
previous release `5202ca4`: **PASS** in 29 s.

| Measure | Result |
|---|---|
| Fresh install to readiness | 1.8 s, schema 53 |
| Upgrade 46 → 53 with safety backup | 0.4 s |
| Access matrix | granted 200 (1 invoice), own records 200 (0), revoked 403, granted again 200 (0) |
| Recovery to a ready API (restore, verify, replay, start) | 0.9 s |
| Archive lag after the last commit (loss window) | 17.3 s with `archive_timeout` 20 s |
| Committed entries lost | 0 |
| Audit trail end, foreign keys | 21 / 21, 295 / 0 not validated |
| Rollback restore to the previous release ready | 1.5 s |

The CI job on the final SHA records the same report with PostgreSQL 17 and `archive_timeout` 60 s. The run
link goes in the handoff.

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
