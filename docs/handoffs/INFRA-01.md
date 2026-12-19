# SPJ_GROUP_DUET · INFRA-01 handoff (production deploy and CI/CD)

Never put secrets, passwords, tokens or real business data here.

| Field | Entry |
|---|---|
| Task, branch and PR | INFRA-01, `infra/production-ci-cd`, PR "INFRA-01: Secure Production Deployment and Automated CI/CD" |
| Current developer and reviewer | CLAUDE (Claude Duet session, 2026-12-19). Reviewer: CODEX-2 when its usage returns (independent review requested by the owner). |
| Started from main full SHA | `20e7faafa35d9c5c7198d0f63e4061a7f825512f` (merge of PR 44) |
| Scope | Infrastructure only: `deploy/production/**`, three new workflows, `docs/PRODUCTION.md`, small changes to `deploy/Caddyfile`, `deploy/restore.sh`, `deploy/rollback.sh`, `deploy/restore-db.sh`. No ERP business logic, no migration, no change to `ci.yml`, `README.md`, `backend/cmd/api/main.go` or `deploy/backup.sh` (all touched by the open B06 PR 45). |
| Owner decisions received | 2026-12-19, owner's INFRA-01 spec (Phases 08-20) and "aapko jaha se lagta waha se suru kijiye". Every server step, automatic deploy, and real company/admin data waits for the owner's explicit yes. |
| Decisions still needed | (1) merge; (2) run the read-only server check; (3) staging first or production directly; (4) off-server storage provider; (5) turning on automatic deploy. |

## What to review first

1. `deploy/production/deploy.sh`: the order of steps and every failure branch (fail closed when the schema changed; no automatic restore).
2. `deploy/production/ssh-gate.sh`: the only commands the GitHub key can run; the character filter and argument checks.
3. `deploy/production/compose.prod.yml`: the API gets the runtime and maintenance logins only; only Caddy publishes ports; `!override`/`!reset` merges (needs Docker Compose 2.24 or newer).
4. `.github/workflows/deploy.yml`: trigger conditions (push to main only, same repository, tip of main, CI success on that SHA, `SPJ_DEPLOY_ENABLED`), permissions, strict host keys.
5. `deploy/restore-db.sh`, `restore.sh`, `rollback.sh`: unchanged behaviour when `SPJ_DB_OWNER`/`MIGRATION_DATABASE_URL` are unset (the existing `TestRestoreScript` and `TestRollbackScript` in CI cover that); owner-owned restore when set.
6. `deploy/production/backup.sh`: verification, retention and protection rules.

## Evidence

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

Owner: review the PR description, merge when satisfied, then approve the read-only server check.
