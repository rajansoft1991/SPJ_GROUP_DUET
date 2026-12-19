# SPJ_GROUP_DUET · INFRA-01 handoff (production deploy and CI/CD)

Never put secrets, passwords, tokens or real business data here.

| Field | Entry |
|---|---|
| Task, branch and PR | INFRA-01, `infra/production-ci-cd`, PR "INFRA-01: Secure Production Deployment and Automated CI/CD" |
| Current developer and reviewer | CLAUDE (Claude Duet session, 2026-12-19). Reviewer: CODEX-2 when its usage returns (independent review requested by the owner). |
| Started from main full SHA | `20e7faafa35d9c5c7198d0f63e4061a7f825512f` (merge of PR 44) |
| Scope | Infrastructure only: `deploy/production/**`, three new workflows, `docs/PRODUCTION.md`, small changes to `deploy/Caddyfile`, `deploy/restore.sh`, `deploy/rollback.sh`, `deploy/restore-db.sh`. No ERP business logic, no migration, no change to `ci.yml`, `README.md`, `backend/cmd/api/main.go` or `deploy/backup.sh` (all touched by the open B06 PR 45). |
| Owner decisions received | 2026-12-19, owner's INFRA-01 spec (Phases 08-20) and "aapko jaha se lagta waha se suru kijiye". Every server step, automatic deploy, and real company/admin data waits for the owner's explicit yes. |
| Owner decisions, Correction Round 1 | 2026-12-19 11:17 UTC, in the task thread: no server check, merge or deploy yet; corrections and synthetic tests on this branch only, baseline `36755a6c878430c4f7e2cdbaac2ddbc44d6427d5` (CI and 66/66 scenarios in run 50477989933); no VPS access, settings or secrets changes; `SPJ_DEPLOY_ENABLED` stays off; then one independent review. |
| Owner decisions, Correction Round 2 | 2026-12-19 12:45 UTC, in the task thread: "Fix karo" on the author's self-review of `984e5bfa30fbdf383cbbfe926b268945c00d4e46` (verdict REQUEST CHANGES, not an independent review). Same limits as Round 1. |
| Owner decisions, Correction Round 3 | 2026-12-19 13:19 UTC, in the task thread: CODEX-2's independent review of `fd4056577894ecfb114463f3bf90377f1245922d` with seven findings; fix or disprove each with evidence; no merge, no auto deploy, no VPS, no self-approval. |
| Owner decisions, Correction Round 4 | 2026-12-19 14:21 UTC, in the task thread: CODEX-2's targeted review of `c3a3c40bcea77bdbb071df8d460edf3bafd03e5e`, three concerns to validate first and fix only where they hold; same limits. |
| Owner decisions, Correction Round 5 | 2026-12-19 16:34 UTC, in the task thread: CODEX-2 verdict REQUEST CHANGES on `d5a0078bae0e858369897ae70986bfc877fd25d8`, five findings; establish each before fixing, keep all earlier rounds, regression and fault-injection tests, full CI, ShellCheck, static and real-Docker scenarios; no merge, no self-approval, no VPS, no production settings or secrets, automatic deploy off. |
| Owner decisions, Correction Round 6 | 2026-12-19 18:14 UTC, in the task thread: CODEX-2 verdict REQUEST CHANGES on `f4433ae4e2dfb9bc3416bb87be5cf1baac9ec29c` (R4-01, R4-02, R4-04 pass; R4-03 and R4-05 partly resolved); two high blockers to fix with real Docker regression tests; keep Rounds 1-5; no merge, no VPS, no production changes, automatic deploy off, no self-approval. |
| Decisions still needed | (1) independent review and merge; (2) the owner's first server check; (3) staging first or production directly; (4) off-server storage provider; (5) turning on automatic deploy. RPO 15 min, RTO 2 h, off-server recovery evidence, F02 and F28 stay separate pending items. |

## What to review first

1. `deploy/production/deploy.sh`: the order of steps and every failure branch (fail closed when the schema changed; no automatic restore).
2. `deploy/production/ssh-gate.sh`: the only commands the GitHub key can run; the character filter and argument checks.
3. `deploy/production/compose.prod.yml`: the API gets the runtime and maintenance logins only; only Caddy publishes ports; `!override`/`!reset` merges (needs Docker Compose 2.24 or newer).
4. `.github/workflows/deploy.yml`: trigger conditions (push to main only, same repository, tip of main, CI success on that SHA, `SPJ_DEPLOY_ENABLED`), permissions, strict host keys.
5. `deploy/restore-db.sh`, `restore.sh`, `rollback.sh`: unchanged behaviour when `SPJ_DB_OWNER`/`MIGRATION_DATABASE_URL` are unset (the existing `TestRestoreScript` and `TestRollbackScript` in CI cover that); owner-owned restore when set.
6. `deploy/production/backup.sh`: verification, publishing, retention and protection rules.
7. `deploy/production/dbproof.sh`: the "unchanged" proof and the writer stop (Correction Round 5).
8. `deploy/production/lib.sh` guard functions and their use in `deploy.sh` (deploy, resolve) and `spj-ops rollback` (Correction Round 6).

## Correction Round 1 (CODEX-2 findings on 36755a6)

| # | Finding (rechecked on 36755a6) | Change | Tests |
|---|---|---|---|
| 1 | `start_previous` ignored checkout and restart errors and IN_PROGRESS was cleared before any recovery was confirmed. Confirmed. | `recover_previous` checks out exactly the previous commit, confirms both `latest` image labels, confirms the schema equals the previous build's, starts the services, waits for db, web, caddy healthy and API ready. Only a verified recovery closes the deploy (`back_out`). Any failure goes to `unresolved`: writers stopped, `FAILED` written with the actual state before `IN_PROGRESS` is removed, backups protected, deploys refused. No previous release: closed only while the database is still proven empty, otherwise unresolved. Preflight refuses when the previous images are not tagged `latest`. | scenarios `recover`: backup failure + failed checkout; release failure + failed compose up; health failure + unhealthy previous web (fault injection in `tests/fault-bin`); each unresolved, deploys refused, operator recovery and resolve, deploy again. Positive back-outs now assert "verified serving". |
| 2 | `schema_now` turned a failed history read plus a working connection into schema 0. Confirmed. | `schema_now` fails on any read error. `db_state` proves empty (no relation, no history), versioned, unversioned, partial or unknown logins; anything but empty+none/all or versioned+all is refused before writers stop. After the release the schema must equal the build's. | scenarios `first`, `dbstate`: partial logins (empty and versioned), role query error, unreadable history, tables without history (writers never stopped), fresh install, upgrade with a migration (schema verified), schema read disagreeing after a successful release (unresolved). |
| 3 | `server-check.sh` printed `daemon.json`, key fingerprints and comments, an external IP lookup, raw git output, and used a fixed `/tmp` file. Confirmed. | Rewritten as an allowlisted PASS / FAIL / UNKNOWN summary with facts the script makes itself; no file contents, keys, comments, addresses or temp files; approved keys checked against an owner list of fingerprints (counts only); READY only with no FAIL and no UNKNOWN, exit 1 otherwise. | `static-tests.sh`: synthetic secrets, key comments, daemon values and key material never in output; counts shown; no temp file; NOT READY with exit 1; readable secret file is a FAIL. |
| 4 | Server check could be dispatched from any branch with a piped script; one key could check and deploy. Confirmed. | `server-check.yml`: main only, environment `production-check`, no checkout, dedicated `VPS_CHECK_SSH_KEY`, runs only `check`. Gate key modes: `check-key` (check only), `deploy-key` (status, deploy). `deploy.yml` manual runs from main only. Owner-run bootstrap check documented. | `static-tests.sh`: gate allowed and refused calls for both modes and for a key without a mode; workflow policy (main only, environments, no piped script, check key only, gate job holds no secret, no `pull_request_target`). scenarios `gate`. |
| 5 | Deploy required only CI; the scenarios ran only on pull requests, so post-merge evidence could not exist. Confirmed. | `infra.yml` runs on every push to main (no secrets, not cancelled on main). `deploy.yml` gate job runs `ci-gate.sh`: tip of main, newest `ci.yml` and `infra.yml` runs for a push of exactly that commit both succeeded; missing or pending waits (auto) or refuses (manual); failed, cancelled, timed out, stale, unreadable refuse. | `static-tests.sh`: 15 synthetic cases including re-run attempts and runs of other commits or pull requests. |

Docs reconciled: `docs/PRODUCTION.md` owner steps (bootstrap check, two keys, environments, approved-keys list), failure table, workflows and activation checklist match what the scripts do; non-root restore through `spj-ops restore <file name>`.

## Correction Round 6 (CODEX-2 review of f4433ae)

| # | Blocker | Established on f4433ae (before any change) | Change | Tests |
|---|---|---|---|---|
| 1 high | A failed deploy's commit could be retried automatically after a manual rollback | **Confirmed** with the new real-Docker scenario `cr6` run on the f4433ae scripts: B migrated and failed its checks (FAILED names B, current A), `spj-ops rollback` to A wrote no guard (the record already named A), and after `resolve` the automatic retry of B ran its release and migration again. 12 of the scenario's checks failed. | The guard (lib.sh: `guard_add`, `guard_check`, `open_failed_commit`) uses the failed deployment's own commit (`commit=` in FAILED, or the commit in IN_PROGRESS). `spj-ops rollback` guards the rolled-back-from commit and the open failed commit **before** it changes anything and refuses if it cannot (or if the marker names no readable commit); `deploy.sh resolve` guards the failed or interrupted commit and refuses, keeping the marker, if it cannot. Automatic deploys are refused for a guarded commit and whenever the guard is not a regular file, unreadable or has a malformed line. Manual deploy and newer commits still work and clear it. | Scenario `cr6`: failed B, rollback, resolve, two automatic retries refused (no release, no migration, schema unchanged), malformed guard refused, manual redeploy of B, unwritable guard refuses the rollback and automatic deploys, newer commit, interrupted deploy D guarded at resolve and its retry refused, newer commit clears. `cr2`: resolve of a marker without a readable commit refused. Static: 17 guard cases (missing, empty, listed, malformed, short id, no reason, folder, link, dangling link, unreadable, add into a folder, marker parsing). |
| 2 high | Scenario cleanup could delete a caller-owned `SPJ_TEST_DIR`, also after a refusal | **Confirmed** with the new `scenario-safety-tests.sh` against the f4433ae script: the folder given as `SPJ_TEST_DIR`, with its sentinel files, was deleted after normal completion and after the production-container refusal; a missing `SPJ_TEST_DIR` was created and a full run started in it. | The test folder is always a new `spj-infra-XXXXXX` made inside `SPJ_TEST_DIR` (which must already exist) or the temporary folder, marked with a random token; cleanup removes only that marked folder; the trap is set as soon as it exists and INT/TERM end through it. Every inherited `SPJ_*` and `COMPOSE_*` setting is dropped (only test knobs kept) and every state, backup, config, secret and log path is set from the test folder. | `scenario-safety-tests.sh` (real Docker): caller folder with sentinel files and every inherited setting pointing at caller folders; normal completion, refusal (running `spj` container), failure part-way, SIGTERM and SIGINT: all caller files unchanged, the run used its own subfolder, no test folder or Docker resource left; a missing `SPJ_TEST_DIR` refused, not created. |

**Correction Round 6 evidence.** Code head `1c58956a2642cee9dd83393be6a625f5801de6a4` (the commit after it
changes only this runbook and the handoff): CI run 50533513425, 8 of 8 jobs passed; infrastructure run
50533513178: ShellCheck passed, static tests 79 of 79, backup publishing 13 of 13, off-server 10 of 10,
database proof race tests 9 of 9, scenario safety tests 26 of 26, scenarios 172 of 172 with the real
Dockerfiles (including `cr6`). Local sandbox (non-root docker-group user, stand-in API image): scenarios
172 of 172, safety 26 of 26. On the f4433ae scripts: scenario `cr6` failed 12 checks (the automatic retry of
the failed commit ran its release and migration again); the safety tests failed 13 of 26 (the caller's
`SPJ_TEST_DIR` deleted in every case). The local full runs also found two defects in the first Round 6
code, fixed before push: under `set -e` a guarded refusal ended the script without its record, and a guard
function overwrote a variable of `deploy.sh` (both now covered by tests).

## Correction Round 5 (CODEX-2 review of d5a0078)

| # | Finding | Established on d5a0078 (before any change) | Change | Tests |
|---|---|---|---|---|
| 1 high | New-version writers not proven stopped before `unchanged_since` and the automatic back-out decision | **Confirmed, and a second gap found.** Race test on real PostgreSQL 17: an API session in a transaction without an id passes the check as "unchanged", then commits. Also, the d5a0078 check said "unchanged" while a writer holding the newest transaction id was still open (`xmin = xmax` does not mean nothing is open). `dbproof-tests.sh` with the d5a0078 functions: 7 passed, 2 failed. | New `dbproof.sh`: `quiesce_db` ends every API session (application name, runtime or owner login) and waits until no transaction with an id is open; `settled` counts open transactions exactly (snapshot list, sessions holding an id, prepared) between two equal readings of the next id; `mark_db` and `unchanged_since` both require it. Both back-out paths run `quiesce_db` first; the health path also requires api and web proven stopped. Not provable = unresolved. | `dbproof-tests.sh` (real PostgreSQL 17, sessions driven step by step through pipes): 9 of 9 (writer open while marking; writer open at the check; writer committing after the check; the race with and without `quiesce_db`; another writer that stays open; aborted writes only; sequence change). Scenarios `cr3`, `cr4`, `health` back-outs still pass. |
| 2 high | `backup.sh` reported success when the final `mv` failed | **Confirmed** with `backup-tests.sh` against the d5a0078 script (real PostgreSQL 17, failure wrappers): failed `mv` → exit 0, a `BACKUP=` line, no file published; same for a no-op `mv`, failed `chown`, failed or empty checksum. 2 passed, 11 failed. | `publish` checks the move, the final file present and the partial file gone, the owner, the checksum written and read back, and a verify of the final file; any failure removes it all. Daily success marker written and checked. Predeploy verifies the published file again; `deploy.sh` requires a `spj-predeploy-*.dump` name and reads it back in the backups folder, else a verified back-out (no deployment without a published verified backup). | `backup-tests.sh`: 13 of 13 (each failure injected separately: mv, mv no-op, chown, sha256sum, empty sum, daily marker; plus clean runs). |
| 3 high | Scenarios shared the production Compose project `spj`, image tags and volume names; cleanup used `down -v` | **Confirmed** by the code: `COMPOSE_PROJECT_NAME=spj` fixed in `lib.sh`, images `spj-api`/`spj-web` fixed, cleanup `docker compose down -v` on that project. | `SPJ_COMPOSE_PROJECT` and `SPJ_IMAGE_PREFIX` (defaults `spj`, so production is unchanged); scenarios use `spjtest<random>` for project, containers, volumes and images; they refuse the prefix `spj`, an invalid prefix, a machine with the production folders, and existing resources of their prefix; cleanup removes only the test prefix. Production-like `spj` sentinels (volume with a file, network, container, image tags) are created and compared before and after. | Scenarios: "production-like 'spj' resources untouched" and "nothing of the test project is left"; static: refusals (exit 2) and production defaults. |
| 4 medium | `offsite-backup.sh` permanently skipped older unsent predeploy backups (`head -n 5`) | **Confirmed** with `offsite-tests.sh` (stand-in `age` and `rclone`) against the d5a0078 script: the oldest of seven predeploy backups was never sent; a failed encryption stopped the run. 6 passed, 4 failed. | Every predeploy backup, oldest first; a failed encryption or upload is logged and retried next run; the sent list keeps every name still on disk. | `offsite-tests.sh`: 10 of 10 (all sent, nothing sent twice, failures retried until sent). |
| 5 medium | A manual rollback could be undone by an automatic deploy when the GitHub status is missing or unreadable | **Confirmed** by the code: only GitHub's `spj/production-deploy` status stopped it; the server had no record. | `spj-ops rollback` writes `state/rolled-back-commits` (fails loudly if it cannot); `deploy.sh` refuses an automatic deploy of a listed commit (exit 1, not the retried 75) and refuses when the file exists but cannot be read; the workflow sends `manual` only for a manual dispatch, the gate allows it as a fourth word; any successful deploy clears the guard. | Scenario `cr4`: after a rollback, two automatic deploys through the gate refused (status missing, queued retry), unreadable guard refused, manual redeploy deploys and clears it, second rollback then a newer commit deploys automatically. Static: gate accepts `manual` only as the fourth word; workflow sends it only for `workflow_dispatch`. |

**Correction Round 5 evidence.** Code head `86ba66134245c53fc47f72d20a3b6b551be822a7` (the commit after it
changes only this runbook and the handoff): CI run 50517800381, 8 of 8 jobs passed; infrastructure run
50517800340: ShellCheck passed, static tests 60 of 60, backup publishing tests 13 of 13, off-server tests
10 of 10, database proof race tests 9 of 9 (real PostgreSQL 17), scenarios 154 of 154 with the real
Dockerfiles, including "production-like 'spj' resources untouched". Local sandbox (non-root docker-group user,
stand-in API image): the same, scenarios 154 of 154. The same tests against the d5a0078 scripts: backup 2 of
13, off-server 6 of 10, database proof 7 of 9.

## Correction Round 4 (CODEX-2 targeted review of c3a3c40)

| # | Concern | Validation (before any change) | Change | Tests |
|---|---|---|---|---|
| 1 high | Statistics-based fingerprint could authorize an unsafe back-out | **Confirmed** on PostgreSQL 17: the c3a3c40 fingerprint stayed the same after `nextval` alone, and after a committed insert read while the writing session was still open (counts not yet reported); a counter reset followed by the same number of writes restores the same count. | No statistics at all. `mark_db` (`vacuumdb --all --analyze-only`, no writing transaction open, next transaction id; the first local full run showed autovacuum ANALYZE in `template1` committing inside the window, reproduced and settled this way) and `unchanged_since` (every id since then aborted, every sequence value and the definitions hash the same). Not provable = unresolved. | Sandbox matrix: nothing, aborted insert, counter reset, VACUUM → unchanged; committed insert, reset+insert, nextval, aborted nextval, GRANT, ANALYZE → changed. Scenarios `cr4`: failed release with a counter reset → verified back-out; with a sequence advanced → unresolved. `cr3` cases still pass. |
| 2 medium | A manual dispatch or another workflow in `production-server` could replace a pending automatic run | **Confirmed** by the code (`server-check.yml` and `deploy.yml` shared `production-server` with the default queue) and GitHub's documentation (default: one pending run, a newer pending run cancels the older). Not executable from a PR (dispatch needs main). | `deploy.yml`: own group `production-deploy`, `queue: max`; server check: own group `production-check`; server lock busy → exit 75, the deploy job retries every 60 s for 30 min. | Workflow policy (queue, groups unique, retry); scenarios `concurrent` (exit 75) and `cr4` (busy through the gate → 75, nothing changed; retry deploys). |
| 3 medium | Stale success status could suppress a needed redeploy | **Partly confirmed.** The status only suppresses automatic runs for that commit, and only after a manual rollback is it stale; an automatic redeploy there would undo the operator's rollback, so it stays suppressed by design, and a manual dispatch never reads the status. The real defect was on the server: after `spj-ops rollback`, `current_commit` still named the rolled-back-from commit, so every later deploy was refused (images not that commit), including the manual redeploy. | `spj-ops rollback` sets `current_commit` to the rolled-back-to commit (`previous_commit` to the old one); restore and rollback write `manual-*` lines in `deploy.log`. | Scenario `cr4`: deploy X (with a migration), `spj-ops rollback` to the earlier commit, record follows, deploying X again runs a full verified deploy. Static: manual run ignores the status. |

**Correction Round 4 evidence.** Code head `6242837f3cec40e0ed020044014afad059244797` (the commit after it
changes only this runbook and the handoff): CI run 50505450008, 8 of 8 jobs passed; infrastructure run
50505450005: ShellCheck passed, static tests 53 of 53, scenarios 144 of 144 with the real Dockerfiles.
Local sandbox (non-root docker-group user, stand-in API image): scenarios 144 of 144.

## Correction Round 3 (CODEX-2 review of fd40565)

| # | Finding | Established | Root-cause change | Tests |
|---|---|---|---|---|
| 1 high | Writers not proven stopped in unresolved handling | Confirmed: `dc stop web api ... \|\| true`, result never checked. | `stop_writers`: stop, then kill, then prove with `compose ps --status running`. `FAILED` records `writers=stopped\|running\|unknown`; not stopped gives `unresolved-writers-running` and "NOT FAIL CLOSED". The window start uses it too (not provable: verified back-out, nothing changed yet). | scenarios `cr3`: stop and kill refused at the window start (back-out verified); unresolved with stop refused (killed, `writers=stopped`); stop and kill refused (`writers=running`, result and message, deploys still refused). |
| 2 high | Backup protection failure silent; recovery backups prunable | Confirmed: `protect_backups \|\| true`, and pruning only honoured the list. | `protect_backups` proves each line written and the folder listing; `FAILED` records `backups_protected=yes\|NO: why`. `backup.sh` prune and `offsite-backup.sh` remote prune pause entirely while `FAILED` or `IN_PROGRESS` exists or the state folder is unreadable. | `cr3`: protection list unwritable → `NO` recorded, prune paused with an old unprotected backup kept; after resolve the same prune removes it. |
| 3 high | `resolve` without the lock | Confirmed. | `resolve` takes `flock -n` on the deploy lock; `spj-ops restore/rollback` too. | `cr3`: lock held → resolve refused, marker kept; restore refused; free → resolved. |
| 4 medium | "Already deployed" unverified | Confirmed (R2 returned success on the record alone). | Same `verify_release` as every other success; otherwise refused, nothing changed. | `cr3`: web stopped; another image tagged latest; running web not the latest image → each refused; verified → success. |
| 5 medium | Unchanged schema ≠ safe | Confirmed by reading `release.Run`: grants, `stock.Backfill`, `ledger.Backfill` (one transaction per company) and `release_state` commit independently of the schema version. | Database fingerprint (table row counters outside the catalogs + hash of definitions, rights, roles) before the release and before the new version starts; back-out only when unchanged, else unresolved. A first version counted committed transaction ids; the local run showed autovacuum's commits (11 after a fresh install) making it misfire, so it was replaced. Successful same-schema releases rest on F09's BackfillVersion guard, checked by the previous build's start-up within `verify_release`. | `cr3`: failed release with a change and unchanged version → unresolved; unverified new version that wrote → unresolved; raised `BackfillVersion` → never backed out. Existing `migfail`/`health` back-outs still verified (nothing committed). |
| 6 medium | Automatic deploys could be lost | Confirmed: a newer pending run (for example a stale re-run) cancels the pending run of a newer tip, which the R2 gate then skipped as stale. | Automatic runs decide on the current tip; dedupe by the commit status `spj/production-deploy` written by the deploy job (replaces R2's finish-order logic). Analysis table in `docs/PRODUCTION.md` section 6. | `static-tests.sh`: status cases (deployed skip, later failure redeploys, other/unreadable/missing never skip, manual ignores, failure never hidden); workflow policy. |
| 7 medium | Different health checks | Confirmed: new deploy checked api/web/caddy health only. | One `verify_release` for new deploy, back-out and already-deployed: checkout, labels, running container image ids, schema, db/api/web/caddy health, API ready. | all scenarios; `cr3` identity cases. |

## Correction Round 2 (author self-review of 984e5bf; not independent)

| # | Finding on 984e5bf | Change | Tests |
|---|---|---|---|
| F1 high | `unresolved()` removed `IN_PROGRESS` even when writing `FAILED` failed; the next deploy then re-ran the release on a partly upgraded database. Reproduced. | `IN_PROGRESS` is removed only after `FAILED` is proven written (file present with the reason line); otherwise `IN_PROGRESS` stays with `unresolved: <reason>` added, the audit line names the marker kept. Preflight writes both marker paths for real and refuses an unwritable state folder before anything stops. `status` prints the `IN_PROGRESS` reason. | scenarios `cr2`: `FAILED.tmp` blocked before the deploy (refused, writers never stopped); blocked during an unresolved deploy (fault `record-blocked`): `IN_PROGRESS` kept with the reason, writers stopped, the next deploy refused without starting a release, status shows the reason, operator recovery, resolve, deploy again. |
| F2 medium | The upgrade preflight did not require the database to be at the deployed release's schema, so a back-out could be impossible from the start. Reproduced. | For an upgrade, the deployed release (`spj-api:latest`) reports its schema version and the database must be exactly at it, else refused before writers stop. | scenarios `cr2`: database one migration ahead of the deployed release refused, api and web running, no `IN_PROGRESS`. |
| F3 low | Stale automatic runs ended red, and CI and scenarios finishing together could start two deploys (the second refused on the server). | `ci-gate.sh` gets the triggering workflow; automatic stale runs are a green skip; with both passed, only the check of the workflow that finished last deploys (tie: scenarios). The deployed commit again ends with success, nothing changed. | `static-tests.sh`: stale auto skip and manual refuse, finish order both ways, same finish time, auto without trigger refused, a failure never skipped; workflow policy checks the trigger and exit-code mapping. scenarios `cr2`: deployed commit again. |
| F4 low | `static-tests.sh` "nothing refused reached a script" could not fail; the partial-migration scenario only checked that Caddy ran. | The stand-in scripts count their runs; exactly the 3 allowed runs, with a self-check that a smuggled run is caught. `maint_page` runs the production Caddyfile in a one-off Caddy container on the compose network and needs 503 with `Retry-After: 120` on `/` and `/api/`; with api and web serving it must not answer 503. | `static-tests.sh`; scenarios `partial` and `cr2`. |
| F5 low | Docs lacked the owner steps to delete old repository-level `VPS_*` secrets and to limit both environments to `main`. | `docs/PRODUCTION.md` section 3 and section 8. | doc only |
| F6 info | Earlier reports said CI 9/9; `ci.yml` has 8 jobs. | Reports now say 8/8 for CI and 2/2 for `infra.yml`. | — |

## Evidence (baseline 36755a6)

Run in a cloud sandbox with a real Docker 29.10 engine (Compose v5.8) on 2026-12-19. Alpine's package mirror is
blocked there, so the API image was a stand-in: the real Go code of each commit, built on the host and packed on
`postgres:17-alpine` (same PostgreSQL 17 client tools as the real image). The web image used the real Dockerfile.
The `infra.yml` workflow runs the same script on GitHub with both real Dockerfiles; its result on the PR head is the
evidence to check.

- `deploy/production/tests/scenarios.sh` full run: 63 of 64 checks passed; the one failure was the test's own
  helper (it gave `deploy.sh resolve` no terminal). After the fix, the affected scenarios (first, gate deploy,
  interrupt, restart) passed 19 of 19.
- Checks covered: secrets files and modes; keys never replaced; only Caddy publishes ports; the API gets neither
  the superuser nor the owner login; 15 refused gate commands and the allowed ones; first deploy on a fresh
  database (logins created, release 0 -> 53, all services healthy, API serves as `spj_runtime`, runtime not
  superuser / no BYPASSRLS / no CREATEROLE, every object owned by `spj_owner`, no secret in logs); daily custom +
  plain backups verified; damaged dump refused; retention with newest-3 and protected files; second deploy through
  the gate with a verified pre-deploy backup; stale commit refused; concurrent deploy refused; low disk refused;
  build failure (unchanged); backup failure (previous version serving); failing migration with nothing applied
  (previous version serving); partial migration (fail closed, maintenance page, backup protected, later deploys
  refused, restore with separate logins, objects still owner-owned, resolve, deploy again); unhealthy new web
  (previous images serving); interrupted deploy (writers stay stopped, refused until resolved); container restart.
- Second pass after the first GitHub run of `infra.yml`: it found three real gaps, all fixed. (1) An unchecked
  `docker compose up` failure after the release ended `deploy.sh` with `IN_PROGRESS` left and no record; every
  unexpected error in the maintenance window now fails closed through one exit handler. (2) Runners already use
  port 443; Caddy's published ports can now be moved (tests only). (3) As a non-root deployment user,
  `spj-ops restore` could not read backup files owned by the API user; it now has the backup service copy the
  file into the private state folder (and keeps stdin for the RESTORE prompt). Local full run as root 66/66;
  first + partial-migration scenarios as a non-root user in the docker group 19/19.
- Docker daemon restart (reboot stand-in): all five services came back healthy; api and web stopped before the
  restart stayed stopped.
- Client address spoofing: with main's Caddyfile a failed sign-in sent with `X-Real-IP: 6.6.6.6` was audited as
  `6.6.6.6`; with the fixed Caddyfile the same request was audited with the real peer address.
- `shellcheck -S warning` clean on all deploy scripts; both Caddyfiles pass `caddy validate`.

- Off-server copy: `offsite-backup.sh` with real `age` and `rclone` to a local-folder remote: three files
  encrypted and uploaded, size checked, the daily dump decrypted with the private key matched the original
  byte for byte, a second run sent nothing again; without settings it exits 3 and changes nothing.

Not tested here: the real server (no SSH from this environment), real HTTPS certificates, a cloud storage remote
(needs the owner's choice), the real API Dockerfile build (blocked mirror; covered by `infra.yml`).

## Next action

Independent review of the Correction Round 6 head (CODEX-1 or CODEX-2; the author cannot approve), then the owner decides on merge and, separately, the read-only server check. Automatic deploy stays off.
