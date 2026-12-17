# Liveness and readiness (F11)

The API answers three health addresses. None of them needs a sign-in, and none of them reveals
connection details, user names, addresses, ports or driver errors: each answer is a fixed code and a
sentence an operator can act on.

| Address | Answers 200 when | Answers 503 when | Touches the database |
|---|---|---|---|
| `GET /api/v1/health/live` | the process serves HTTP | never (no answer means the process is gone or stuck) | No |
| `GET /api/v1/health/ready` | the database answers, the schema and historical updates match this build, and no restore is running: `{"status":"ready","checked_at":…}` | any of those fails: `{"status":"not_ready","reasons":[{"code","message"}],"checked_at":…}` with `Retry-After: 5` | Yes, on every call |
| `GET /api/v1/health` | as `ready`, with its original body `{"status":"ok"}` | as `ready`, with its original error body `{"error":{"code","message"}}`; the code is `db_down` when the database cannot be reached, as before F11, or the readiness code below | Yes, on every call |

## Readiness codes

| Code | Meaning | What to do |
|---|---|---|
| `database_unavailable` | PostgreSQL does not answer within 3 seconds | Start PostgreSQL or restore the network. The API keeps running and becomes ready by itself. |
| `schema_missing` | The database has no SPJ_GROUP_DUET schema | Run `api -release` (or `api -setup`). |
| `release_pending` | The schema is older than this build | Run `api -release`; it takes a safety backup first ([RELEASE.md](RELEASE.md)). |
| `backfill_pending` | The historical data updates have not finished, or were recorded for another schema version | Run `api -release` with the API stopped, or `-while-serving` while it answers 503 ([RELEASE.md](RELEASE.md)). |
| `schema_newer` | A newer build upgraded the database | Start that build, or restore the safety backup taken before the upgrade. |
| `schema_unreadable` | The schema version could not be read | See the API log. |
| `restoring` | An in-app restore is running | Wait; it becomes ready when the restore and its release finish. |
| `restore_incomplete` | A restore was committed but the release after it has not finished (its `restore_pending` row is still in the database) | Run `api -release -while-serving` on the server. Business requests stay refused (503) until a release has finished on the restored database; the API then drops every permission it cached before the restore and serves again by itself. The row lasts across a restart: until the release has finished, a restarted API stops at start-up and says what to run. |

## Business traffic while not ready

Every other `/api/v1` address, sign-in included, answers `503` with
`{"error":{"code":"not_ready","message":…,"reasons":[…]}}` and `Retry-After: 5` while the API is not
ready. The API checks readiness every `READY_CHECK_INTERVAL` (default `5s`) and on every readiness or
health request; while it is not ready, a business request checks again at most once a second, so it
serves again as soon as the database is back, without a restart. Each change between ready and not
ready is logged once (`readiness: ready` or `readiness: not ready` with the codes).

## Start-up failure and loss of connectivity are different

- **Start-up.** Before it serves, the API still runs the F05 preflight (it names the database, user
  and server in the log so the operator can fix `DATABASE_URL`, never the password), the F09
  compatibility check and the F10 login check. If any fails the process stops with a non-zero exit
  and the reason; it never serves.
- **After start-up.** A database that goes away later does not stop the process: liveness stays
  200, readiness and `/health` answer 503 `database_unavailable`/`db_down`, business requests get
  503 `not_ready`, and all of it recovers by itself when the database answers again.

## Callers

| Caller | Address | After F11 |
|---|---|---|
| API container `HEALTHCHECK` (`backend/Dockerfile`) | `/api/v1/health` | Unchanged. The container shows healthy only when the API is ready, as before; it now also shows unhealthy while the schema does not match the build or a restore runs. Docker does not restart a container for being unhealthy. The file is not changed. |
| Web container `HEALTHCHECK` (`frontend/Dockerfile`) | `/login` on the web app | Not affected. |
| Caddy (`deploy/Caddyfile`) | none; forwards `/api/*` to the API | Health addresses work through it unchanged (tested through a reverse proxy). |
| Web app `/api` rewrite (`frontend/next.config.ts`) | none; forwards `/api/*` | Same as Caddy. |
| `deploy/docker-compose.yml` | no API health check | Not changed. An orchestrator that wants separate probes can use `/health/live` for liveness and `/health/ready` for readiness. |
| F07 regression harness, F08 drill, F09 release, F10 roles and F11 tests | `/api/v1/health` (200 `{"status":"ok"}`) | Unchanged. |

## Tests

- `backend/internal/readiness/readiness_test.go` (Backend CI, `go test ./...`): every reason code,
  the original `/health` body and codes, liveness never touching the database, the gate on
  business requests, recovery without a restart, no flood of database checks, and that no answer
  carries a host, user, address, port, password or driver text.
- `backend/internal/readiness/readiness_db_test.go` (CI job "Readiness (F11)"): this build on
  throwaway `*_test` databases through a TCP relay the test cuts and restores:
  - a start with no database, and a start on an empty database, stop the process with the reason;
  - a database lost after start: the process stays up, live 200, ready 503, `/health` 503
    `db_down`, sign-in 503 `not_ready`, directly and through a reverse proxy; when the database is
    back the same process is ready and signs in again;
  - an older schema and unfinished historical updates make the running API unready until a
    successful `api -release`, then it is ready without a restart; a newer schema makes it unready
    until it is fixed;
  - an in-app restore: live stays 200, ready reports `restoring`, and the API is ready afterwards;
  - an in-app restore whose release fails (`TestRestoreWithFailedReleaseStaysBlocked`): business
    requests and sign-in get 503 at once, with no health call first, directly and through a
    proxy; live stays 200; ten concurrent readiness checks and the later background checks all
    say `restore_incomplete`; a release that fails during recovery leaves it closed; after
    `api -release -while-serving` it is ready, signs in again and a user whose role was changed
    after the backup gets the restored permissions at once, directly and through the proxy (the
    backup is of the same schema, so its own release records cannot reopen it);
  - `TestRestoreBlockSurvivesRestart`: the API is stopped outright between the restore's commit
    and its release; a restart stops at start-up and names the release, also after a release that
    fails during recovery; after a finished release it starts and serves the restored permissions,
    directly and through a proxy.
- `readiness_test.go`: an older, slower check never replaces a newer result, and a check whose
  caller went away keeps the last state; a restore makes readiness unready before it starts
  (`Invalidate`), dropping checks already running.
