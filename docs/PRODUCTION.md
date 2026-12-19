# Production server and automatic deploy (INFRA-01)

Server: Hostinger VPS, Ubuntu, 4 CPU, about 16 GB RAM, 4 GB swap, Docker 29.1.3.
Domain: `app.spjlive.com`. Deployment user: `spjdeploy`. Code: `/opt/spj-group-duet` (Git checkout of `main`).

Everything runs in Docker Compose: PostgreSQL 17, the Go API, the Next.js web app, Caddy (HTTPS) and
the backup service. Nothing is installed on the host apart from Docker, `age` and `rclone` (off-server
backups) and two root-owned files (the SSH gate and the systemd timers).

**Status today:** the files are ready and tested on a throwaway Docker server. Nothing has been run on
the real server, automatic deploy is OFF, and no company or admin exists. Each step that touches the
server waits for the owner's approval; see the [activation checklist](#activation-checklist).

## 1. The 10 known concerns, checked against main (20e7faa)

| # | Concern | Finding on main | What INFRA-01 does |
|---|---|---|---|
| 1 | Serving API uses the PostgreSQL superuser | **True.** `deploy/docker-compose.yml` gives the API `postgres://spj:…`, and `spj` is `POSTGRES_USER`, a superuser. | The production overlay gives the API only the runtime login and the maintenance login. Verified: the API logs `serves with a runtime login … login=spj_runtime`. |
| 2 | Role separation (F10) not used | **True.** The F10 code and `deploy/db-roles.sql` exist, but compose ignores them (DATABASE_ROLES.md "future owner actions"). | `deploy.sh` creates the three logins on the fresh database with `db-roles.sql`; the release runs as the owner. Runtime: not superuser, no BYPASSRLS, no CREATEROLE, owns nothing (all objects owned by `spj_owner`). |
| 3 | Secrets inside the Git checkout | **Partly.** `deploy/.env` is git-ignored but lives inside `/opt/spj-group-duet/deploy`. | Settings in `/var/lib/spj-group-duet/config`, secrets in `/var/lib/spj-group-duet/secrets` (folder 700, files 600). `spj-ops check` refuses a secrets folder inside the checkout. |
| 4 | No automatic deploy | **True.** `ci.yml` only builds and tests. | `.github/workflows/deploy.yml` (off until `SPJ_DEPLOY_ENABLED=true`) and the server-side `deploy.sh`. |
| 5 | Pre-release backup retention | **True.** `deploy/backup.sh` deletes only `spj-*.dump`; the `before-release-*.dump` files written by `api -release` are never removed. | `deploy/production/backup.sh`: daily 14 days, pre-deploy and before-release 30 days, plain SQL 14 days, newest 3 of each always kept, backups of an unresolved failure never deleted. |
| 6 | Partial migration failures | **Mostly handled in code** (F09: one transaction per migration, start-up refuses a partly upgraded database, release resumes). The gap was the operator flow. | `deploy.sh` keeps API and web stopped when the schema changed and the release failed (fail closed), records the failure, protects its backups and refuses new deploys until resolved. Never restores automatically. |
| 7 | Docker group is root-equivalent | **True by design** (`spjdeploy` is in the `docker` group). Cannot be removed while deploys run Docker. | The GitHub key is limited by a root-owned SSH forced command to `check`, `status` and `deploy <commit>`; no shell, no forwarding. See the remaining risks. |
| 8 | SSH deploy access unrestricted | Not visible from the repository; checked by the server check. | `deploy/production/ssh-gate.sh` (forced command + `restrict`). |
| 9 | No encrypted off-server backups | **True.** README only says to copy the folder. | `offsite-backup.sh` + systemd timer: `age` encryption (public key only on the server) and `rclone` upload, checked by size. Needs the owner's choice of storage. |
| 10 | First company and super admin via the official setup | **Available:** `api -setup`. It prints a one-time password to the terminal. | `spj-ops setup` runs it only in a terminal on the server, never through GitHub Actions (the password would land in the Actions log). |

Found during the check (not in the list):

- **Client address spoofing.** The API's `RealIP` middleware prefers `True-Client-IP` and `X-Real-IP`, and the
  Caddyfile passed both through from the browser. A failed sign-in sent with `X-Real-IP: 6.6.6.6` was
  recorded in the audit log as `6.6.6.6` (sign-in rate limits key on this too). Both Caddyfiles now drop
  `True-Client-IP` and set `X-Real-IP` to the real peer; the same request is recorded with the real address.
- **The maintenance login can act as the owner** (`SET ROLE spj_owner`). F10 gives it to the serving API for the
  Database Backup screen's restore. The owner's own password is never given to a serving container, but a
  compromised API process could still reach owner rights through it. Kept as designed in F10; listed under risks.
- `restore.sh`/`rollback.sh` assumed one login. They now pass `SPJ_DB_OWNER` and `MIGRATION_DATABASE_URL` by
  name when set (unchanged when not set), and `restore-db.sh` restores as the owner, so a shell restore keeps
  every object owned by `spj_owner`.

## 2. Layout on the server

| Path | Owner, mode | Holds |
|---|---|---|
| `/opt/spj-group-duet` | spjdeploy | Git checkout; `deploy.sh` checks out each deployed commit (detached). |
| `/var/lib/spj-group-duet/config` | spjdeploy 750 | `compose.env` (domain, APP_ENV, folders, backup times), `api.env` (non-secret API settings), `offsite.env`. |
| `/var/lib/spj-group-duet/secrets` | spjdeploy 700, files 600 | `compose.env` (superuser, runtime and maintenance passwords), `owner.env` (schema owner password), `api.env` (JWT_SECRET, MFA_ENCRYPTION_KEY, SMTP_PASSWORD). |
| `/var/lib/spj-group-duet/state` | spjdeploy 750 | `current_commit`, `previous_commit`, `FAILED`, `IN_PROGRESS`, `protected-backups`, `deploy.lock`. |
| `/var/lib/spj-group-duet/backups` | 10001 (the API user) | Database dumps (`plain/`, `meta/` inside). |
| `/var/log/spj-group-duet` | spjdeploy 750 | `deploy.log` (one JSON line per deploy attempt), `deploy-*.log` (full output, last 50), `ssh-gate.log`, `disk.log`. |
| Docker volume `spj_db-data` | Docker | PostgreSQL data. `caddy-data` holds the certificates. |

Who gets which login:

| Login | Who | Password given to |
|---|---|---|
| `spj` (superuser) | the db container only (first start, `db-roles.sql`, restore scripts through the local socket) | db container |
| `spj_owner` | `api -release`, `api -setup` | only the one-off release/setup container, as `MIGRATION_DATABASE_URL` passed by name |
| `spj_runtime` | serving API (`DATABASE_URL`) | api container |
| `spj_maintenance` (acts as owner via `SET ROLE`) | Database Backup screen, backup service | api and backup containers |

## 3. One-time setup on the server (owner, after approval)

Run as `spjdeploy` unless `sudo` is shown. The PR must be merged first so the checkout has these files.

```bash
cd /opt/spj-group-duet && git fetch origin && git checkout --detach origin/main
P=/opt/spj-group-duet/deploy/production
sudo sh $P/spj-ops init-dirs                       # folders and modes
sh $P/spj-ops init-config app.spjlive.com staging  # staging first (F28); production later
sh $P/spj-ops gen-secrets                          # never replaces an existing key
#   then copy /var/lib/spj-group-duet/secrets/* to a safe offline place
sh $P/spj-ops check                                # files, modes, compose file, API logins
```

SSH gate for the GitHub key (as root; replace the key line, keep the same public key):

```bash
sudo install -m 0755 -o root -g root $P/ssh-gate.sh /usr/local/sbin/spj-ssh-gate
# in ~spjdeploy/.ssh/authorized_keys, put in front of the GitHub Actions key:
#   command="/usr/local/sbin/spj-ssh-gate",restrict ssh-ed25519 AAAA... github-actions
```

After that, the GitHub key can only run `check`, `status` and `deploy <commit> [run]`. Keep a separate
personal key (or the provider console) for administration.

Off-server backups (after choosing storage, for example Backblaze B2, S3 or Google Drive):

```bash
sudo apt install age rclone
age-keygen -o spj-backup.key       # ON YOUR OWN PC, not the server; keep the file safe and offline
sudo rclone config                 # make a remote, for example "spjremote"
printf 'OFFSITE_AGE_RECIPIENT=age1...\nOFFSITE_REMOTE=spjremote:spj-backups\nOFFSITE_KEEP_DAYS=30\n' \
  | sudo tee /var/lib/spj-group-duet/config/offsite.env
sudo cp $P/systemd/spj-*.service $P/systemd/spj-*.timer /etc/systemd/system/
sudo systemctl daemon-reload && sudo systemctl enable --now spj-offsite-backup.timer spj-disk-check.timer
```

## 4. Deploys

**First deploy** (fresh, empty database): `deploy.sh` creates the three logins, runs the release as the
owner and starts everything. There is nothing to back up yet. Then, in a terminal on the server:

```bash
sh $P/spj-ops setup      # asks the questions; prints the one-time password once
```

**Every later deploy** (`deploy.sh deploy <commit>`, normally through GitHub Actions):

1. One at a time (`flock`); refused while an earlier failure or an interrupted deploy is unresolved.
2. The commit must be the tip of `origin/main` and must follow the deployed commit (no stale or older commit).
3. Settings, secret file modes and disk space (default 8 GB free on Docker's disk and the backup disk).
4. Both images built from `git archive` of the commit, labelled `org.spj-group-duet.commit=<sha>`, tagged `spj-api:<sha>`, `spj-web:<sha>`. A failed build changes nothing.
5. Schema check: a database newer than the build is refused.
6. Maintenance window: `web` and `api` stop; Caddy answers with a maintenance page (503).
7. Verified backup (`spj-predeploy-…-<sha12>.dump`, read back with `pg_restore --list`).
8. `api -release` in a one-off container with the owner login (it also takes its own `before-release-…` backup).
9. The new images become `latest`, everything starts, and Docker health checks must pass for api, web and caddy.
10. `current_commit`, `previous_commit` and one JSON line in `deploy.log`; images of the last three deploys are kept, older `spj-api:<sha>`/`spj-web:<sha>` tags removed (never `docker system prune`).

On the server: `sh $P/deploy.sh status` shows the deployed commit, an unresolved failure and the last deploys.

### What happens when something fails (all tested, section 7)

| Failure | Result |
|---|---|
| Image build fails | Nothing changed, production keeps serving. |
| Low disk, stale commit, older commit, second deploy at once, unresolved failure | Refused before any change. |
| Verified backup fails | The same version starts again; nothing changed. |
| Release fails before any migration | The same version starts again. |
| Release fails after some migrations | **Fail closed:** api and web stay stopped, Caddy shows the maintenance page, `state/FAILED` written, backups protected, new deploys refused. |
| New version unhealthy, no migration applied | Previous images start again. |
| New version unhealthy after migrations | Fail closed, as above. |
| Deploy interrupted (killed, server crash) | `IN_PROGRESS` stays; api and web stay stopped; new deploys refused. |
| SSH connection drops during a deploy | The deploy carries on (own session); its output stays in `deploy-*.log`. |
| Server reboot | Docker starts every service again by its restart policy; services stopped by a failed deploy stay stopped. |

Nothing restores a database automatically: a restore could throw away business entries.

**After a fail-closed stop** (owner, on the server): read `deploy.sh status` and the deploy log, then either
fix the cause in a new commit, or restore the protected backup:

```bash
sh $P/spj-ops restore spj-predeploy-….dump   # a file name in backups/; asks you to type RESTORE
sh $P/deploy.sh resolve                                                       # asks you to type RESOLVED
```

Going back to an earlier release uses `spj-ops rollback <before-release file name> <commit>` (docs/RELEASE.md, Rollback). Backup files belong to the API user, so `spj-ops` has the backup service copy the chosen file into the private state folder for the script and deletes the copy afterwards.

## 5. Backups

| Kind | File | When | Kept |
|---|---|---|---|
| Daily, custom format | `spj-YYYY-MM-DD_HHMMSS.dump` | 02:30 IST | 14 days |
| Daily, plain SQL (portable, gzip) | `plain/spj-…sql.gz` | 02:30 IST | 14 days |
| Before each deploy | `spj-predeploy-…-<sha12>.dump` | each deploy | 30 days |
| Before each release (`api -release`) | `before-release-….dump` | each release with migrations | 30 days |
| Database Backup screen (manual, uploaded, before-restore) | as the app names them | by people | not deleted by scripts |

Every file is checked after writing (custom: `pg_restore --list` and the schema history table; plain:
`gzip -t` and pg_dump's closing line) and gets a SHA-256 in `meta/`. A dump is not started when the disk
has less than 4 GB (or twice the database size) free. The newest 3 of each kind and every file listed in
`state/protected-backups` are always kept. `spj-ops backup-now` takes one straight away.

The backup service reports unhealthy when no daily backup passed in the last 26 hours.

## 6. GitHub Actions

| Workflow | When | Secrets | Reaches the server |
|---|---|---|---|
| `CI` (unchanged) | push, pull request | none | no |
| `Production deploy scripts (INFRA-01)` (`infra.yml`) | pull requests touching `deploy/`, Dockerfiles, migrations | none | no (throwaway Docker server on the runner) |
| `Server check (read-only)` (`server-check.yml`) | by hand only | VPS_* | read-only `check` |
| `Deploy to production` (`deploy.yml`) | CI success on a push to main, or by hand | VPS_* | `deploy <sha> <run>` through the gate |

`deploy.yml` runs only when the repository variable `SPJ_DEPLOY_ENABLED` is `true`, CI succeeded for a
push to `main` of this repository (never a pull request or a fork), the commit is still the tip of main
and CI passed on exactly that commit. It uses the `production` environment: add the owner as a required
reviewer there to approve each deploy. Permissions: `contents: read`, `actions: read`. SSH uses
`StrictHostKeyChecking=yes` with `VPS_KNOWN_HOSTS`. Deploys and server checks share one concurrency group.

## 7. Test evidence

`deploy/production/tests/scenarios.sh` runs every row of the failure table against a real Docker engine
with synthetic data. In this task it ran in a cloud sandbox where Alpine's package mirror is blocked, so
the API image there was a stand-in (the real Go code of each commit on `postgres:17-alpine`, which has the
same PostgreSQL 17 client tools); the web image was the real Dockerfile. The `infra.yml` workflow runs the
same script on GitHub with both real Dockerfiles. Results: see the PR description and the handoff
(docs/handoffs/INFRA-01.md).

## 8. Remaining risks and gaps

- **Docker group = root.** Anyone with a shell as `spjdeploy` is root. The gate limits the GitHub key; keep
  any other key for `spjdeploy` personal and protected.
- **Deploying main = trusting main.** The gate runs the `deploy.sh` of the commit already on the server, and the
  deployed code runs as containers. Only reviewed, merged commits reach main (owner merges).
- **Maintenance login reaches owner rights** (F10 design for the in-app restore), see section 1.
- **RPO is 24 hours.** F04 asks for WAL archiving and point-in-time recovery (RPO 15 minutes). Not built here.
- **No Content-Security-Policy** header yet (Next.js inline scripts need a nonce setup); other headers are set.
- **Off-server copies need the owner's storage choice**; until then backups exist only on the server.
- Monitoring is local (health checks, `deploy.log`, `disk.log`); no alert reaches a phone yet.
- Branch protection on main is still deferred (F02, owner-accepted risk); the deploy workflow's checks do not replace it.
- F28 (staging) is satisfied only after the first staging deploy on the real server.

## Activation checklist

Each line waits for the owner's explicit approval.

1. Review and merge the INFRA-01 PR (independent review by CODEX-2 when available).
2. Run **Server check (read-only)** in `piped` mode; read the result (SSH settings, old key gone, firewall, DNS).
3. On the server: `git checkout` main, `init-dirs`, `init-config … staging`, `gen-secrets`, offline copy of secrets, `spj-ops check`.
4. Install the SSH gate for the GitHub key; run the server check again in `gate` mode (and `piped` must now be refused).
5. First deploy as staging (by hand: `deploy.sh deploy <tip of main>`, or the workflow by hand with the variable set for that run).
6. `spj-ops setup` with synthetic company data; test sign-in, MFA, HTTPS, a backup and a restore (F28).
7. Off-server backups: storage, `age` key kept offline, timers.
8. Production: a fresh database (removing the staging volume is destructive and needs its own approval), `APP_ENV=production`, then `spj-ops setup` with the real company and super admin.
9. Turn on automatic deploy: repository variable `SPJ_DEPLOY_ENABLED=true` and a required reviewer on the `production` environment.
