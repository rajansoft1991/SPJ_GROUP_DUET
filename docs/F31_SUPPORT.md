# F31 · Support and incident response

## Collect on the host

The API issues a random X-Request-ID on every request. It ignores a caller's suggested ID for correlation. Ask for the response ID, approximate UTC time and symptom only. The handler error and access log share the ID. Raw logs, including error text and any panic traces, must remain restricted to the operator.

Private HTTP access logs include the standard method and the registered route template, for example `GET /files/{name}`. Unknown methods appear as OTHER. Requests without a route template use unmatched. Never substitute a request URL, query string or parameter value. The collector accepts both the previous and current access formats and omits the method and template from the bundle and alerts.

On a trusted host, use a short window of the API and backup services' logs with no container prefixes. Use a fresh private directory outside the checkout. Do not mix in unrelated application logs, user submissions or a shell with tracing enabled.

```sh
umask 077
dir=$(mktemp -d) || exit 1
docker compose logs --no-color --no-log-prefix --since 30m api backup > "$dir/window" 2>&1 || exit 1
api -support < "$dir/window" > "$dir/bundle.ndjson" 2> "$dir/alerts.ndjson"
```

Run from the Compose directory with the matching binary on PATH. The window is raw private input. Never attach or send it. Check exit status immediately. Discard both files on failure and investigate the collector or receiver. The mode runs alone, before configuration, network or database access. It recognizes the current Go text logger's exact access, pool and backup failure formats and reconstructs only typed fields. No raw path, body, credential, company, email, filename or error text belongs in either file. Unrecognized lines are skipped. An unrecognized window, line over the scanner limit of 1 MiB, or write failure fails collection. Verify the time window and expected pool samples independently. Missing records can indicate incomplete collection. A quiet window does not prove health.

The report contains UTC event times and categories. Request events carry the generated ID, HTTP status and elapsed milliseconds. Sign-in covers login and MFA verification failures. 401 and 403 count as denials. A request may have several categories. A one-second request is flagged for inspection, a diagnostic threshold only. Each 30-second pool snapshot reports acquired connections, configured maximum, cumulative successful acquisitions that found the pool empty and readiness. Compare counter deltas within one process lifetime. Check live readiness directly for short outages.

The designated drill receiver is the separate local stderr stream captured by the test or operator. It receives every 5xx, backup-route 500, scheduled or manual job failure, failed readiness sample or probe, and full-pool sample. A failed backup route may reflect an unavailable dependency. Confirm the underlying operation in private logs. Group by ID and incident window before escalating. This on-demand tool does not page an external service. A deployment owner must assign and test a monitored destination before relying on delivery in production.

## Incident ownership

1. The duty operator owns intake and the timeline until a named responder acknowledges handoff. Record UTC start, revision, affected service, request ID, impact and actions. Inspect recent failed sign-ins and denials for a spike. Review the redacted bundle locally and share only required records through an authorized channel. Keep the private original on the host under the incident retention policy.
2. Escalate suspected unauthorized access, wrong-company data, unavailable recovery or a sustained outage immediately to Rajan and the responsible security or database operator. Pause affected traffic and release work. Preserve evidence. Use the approved session revocation or account controls for confirmed misuse. Never grant broader access as a workaround.
3. The API maintainer traces errors and slow requests by ID. The database operator checks saturation, blocked queries, readiness and the last verified off-host backup. Stop new expensive jobs if needed. Keep writes fenced during uncertain recovery. Do not blindly replay a write or repeat a restore. Follow [readiness](HEALTH.md) and the approved recovery procedure, testing restore on an isolated copy first.
4. Before reopening, verify the intended revision and schema, readiness, available pool capacity, a scoped synthetic read, access denials, backup integrity and audit reconciliation. Escalate any mismatch. Record recovery time, evidence, remaining risk and Rajan's release decision. Close only after the operator confirms stable service and records follow-up ownership.

## Repeat the drill

Run `go test -count=1 -v -run '^TestSupport' ./cmd/api` from backend. TestSupportIncident injects a private synthetic failure on a backup path through the real logger and error handler, then verifies the response, two log lines, bundle and isolated receiver share an ID. TestSupportSignals exercises the threshold, pool exhaustion, recovery, invalid input and all categories. TestSupportFailsClosed checks unusable input and a broken receiver.

An example redacted bundle row from the synthetic CLI check follows.

```json
{"time":"2026-12-18T09:20:00Z","kind":"backup_failed","request_id":"ABCDEFGHIJKLMNOPQRSTUVWXYZ","status":500,"ms":1100}
```

Rollback the diagnostics change through normal review if necessary. No schema, role, backup state or audit record is changed by this tool.

## Backup alert drill

The daily job emits a UTC failure marker on stderr for directory access, dump, ownership, publication or retention failures. The support collector sends one redacted backup_failed event per marker to the test receiver with source and stage. Legacy date lines in the original Compose UTC or India time formats are labeled legacy. A retention failure means the new dump may already exist. Check integrity and retention independently. The scheduled loop continues after a failed dump and the manual command exits nonzero. To monitor ongoing failures, use the same collector on an unprefixed follow stream from both services and monitor the collector's exit status. A stopped scheduler requires an independent freshness check.

For API backups, the private error log includes the server-issued HTTP request ID. Match it to the access log, response header and report. A 503 from the readiness or restore gate remains an app_error without an inferred failed dump. Standalone scheduled jobs have no HTTP request ID. Correlate those by UTC time, source and stage.

From the root, run `bash scripts/ci/backup-alert-test.sh /absolute/path/to/api` on Linux. The test substitutes temporary storage and fixture tools, checks both execution modes and verifies that the bundle and receiver exclude tool stderr. From backend, run `go test -count=1 ./internal/backup ./cmd/api -run 'TestBackupFailureRequestID|TestScheduledBackupAlert|TestLegacyBackupWindow|TestSupport'` for real handler failures, mixed windows and parsing.

## Concurrent backups and incomplete diagnostic lines

The scheduled and manual shell jobs write to separate hidden temporary files. Publication uses a same-directory hard link that cannot replace an existing file. The first successful writer keeps the minute-based filename. Additional runs use a unique suffix before .dump. The backup folder must support hard links. If publication fails, the job reports a publish failure and leaves earlier backups in place. Inspect the published name in the job output when selecting a restore. The normal list and retention rules cover both forms.

The job starts each failure marker on a new line even when the preceding tool diagnostic lacks a line ending. The collector recognizes one complete terminal marker per line, including legacy UTC and IST date records joined directly to a diagnostic. It discards the prefix, validates the full date and weekday, converts to UTC and rejects trailing data. LF, CRLF and a complete final record at EOF are supported. The shell drill forces a manual and a scheduled writer to overlap, checks both contents and verifies their checksums again after a third same-minute backup.

When a scheduled or manual shell job receives TERM, INT or HUP during a dump, it stops and waits for its own pg_dump, emits a dump failure marker and removes its own temporary name on exit. A published hard link survives cleanup. SIGKILL, power loss and filesystem errors can leave a hidden .spj-*.part.* file. Before removing an abandoned part, confirm no writer owns it. Never sweep the directory while other backups may be running.

API creation, safety copies, release backups and uploads each use a private temporary file in the destination folder. Manual, safety and upload names include an India-time timestamp and a random suffix. Release backups try the traditional name first. Publication is atomic and cannot replace an existing file. On a collision the writer retries with a random suffix, up to eight attempts in total. Use the exact returned name for audits and restore. Existing dumps remain readable. On Linux the volume must support hard links. Windows uses a non-replacing move in the same directory and relies on directory ACLs. Verify the actual volume and access controls before rollout. If publication fails, keep existing archives and check permissions and filesystem support before retrying. Avoid removing a temporary file while its writer may be active.

For the synthetic drill, set SPJ_BACKUP_TEST_DATABASE_URL to a fresh, empty, disposable loopback PostgreSQL 17 database and SPJ_PG_BIN to its tools directory. From backend run `go test -count=1 -v -run '^TestF31' ./internal/backup` with `-race` where supported. The drill replaces the test schema during each restore. It compares private and final checksums across 12 overlapping API operations. Linux also runs one scheduled shell cycle on that temporary volume.
