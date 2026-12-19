# F26: permission changes and revocation (B05)

Owner decision: B05 decision 5 (2026-12-17 19:45Z), verbatim in `docs/B05_OWNER_DECISIONS.md`:
a revocation applies on the next protected request and within 60 seconds at most, across
instances and sessions; sensitive work rechecks before it commits; caches, sessions and download
rights are invalidated; tabs, shared devices, stale sessions, background jobs and restarts are
checked; token expiry alone is not relied on.

## What the code does now

| Change | How it reaches every server | Time |
|---|---|---|
| Grant added, removed or changed for a user | `users.perm_version` bumped in the same transaction (existing); read from the database on every request, and part of the cache key | next request |
| Role permissions, approval limits or own-records scope changed | new: `perm_version` of every holder of the role bumped in the same transaction (`internal/admin/roles.go` `bumpHolders`) | next request |
| Account turned off, session ended, password changed or reset, sign-out | user status and session read on every request (`Authenticate`) | next request |
| Grant or override expires | Each protected request includes active entitlement identity in its authorization cache key. Database clock deadline checked before transaction commit. | next request |
| A company, location, module or group change made on another server | permission cache lives at most 30 seconds (`internal/authz/engine.go` `cacheTTL`, was 5 minutes); the server that made the change clears its own cache at once (`BumpEpoch`) | at most 30 seconds |
| Any write in a signed-in request | new: the first statement of every transaction (`db.SetTxGuard(pool, auth.RecheckInTx)` on the serving pool only) reads the user's rights version, status and session again with a share lock on user and session rows. Changed since the request started: nothing is saved, 409 `access_changed` (or 401 `session_ended`). A rights change made while the write runs waits for it to commit | before commit |

Downloads (invoice PDF, payslip, exports, backups) are ordinary signed-in requests checked by the
same permission rule; there are no download links or tokens that outlive a revocation. The response writer checks again before the first download byte. An already streaming file cannot be recalled. No
background job acts with a user's rights (the scheduled backup and the mail sender run as the
system), so there is nothing to revoke there. Access tokens are short and every request also
checks the session in the database, so token expiry is not relied on.

## Evidence

`TestF26Revocation` (`backend/cmd/api/f26_revocation_db_test.go`): two API servers with separate
caches on one disposable database, synthetic users; one browser's cookies reach both servers, as
behind one address. In the CI step "B05 evidence".

| # | Check | Result |
|---|---|---|
| 1 | Grant removed on server A: list and invoice download refused on server B and A on the next request (8 ms after the change); a restarted server also refuses | pass |
| 2 | Role permission removed on A: holders' version bumped; refused on B and A on the next request; restoring the role restores access | pass |
| 3 | Account turned off on A: both of the user's sessions (two browsers) refused on B | pass |
| 4 | Session ended from the phone: the laptop's two tabs refused on both servers, the phone goes on; after sign-out on a shared device, that browser is refused on both servers | pass |
| 5 | Grant end date passed with no change event (as at midnight): refused on both servers on the first request without polling | pass |
| 6 | Write recheck: a write with current rights saves; after a rights change it saves nothing (409 `access_changed`); a rights change made during a write waited 0.4 s for it; after the session ended, the next write is refused (401) | pass |

## Limits and open points

- Changes with no version bump (org and module changes on another server) take up to
  30 seconds, inside the 60-second rule; making them instant would need a shared change signal,
  which the owner's simple-build rule does not call for.
- The write recheck covers every write made through `db.WithTx` (all business, admin and approval
  writes). Single statements run outside a transaction are not rechecked; they are still checked
  at the start of the request.
- A grant change for a user waits while one of that user's writes is running (milliseconds; a long
  import holds it for the length of the import).
