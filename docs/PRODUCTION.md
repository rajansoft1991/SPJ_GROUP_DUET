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
| 6 | Partial migration failures | **Mostly handled in code** (F09: one transaction per migration, start-up refuses a partly upgraded database, release resumes). The gap was the operator flow. | `deploy.sh` proves the database state before stopping anything, verifies the schema after the release, and leaves the deploy UNRESOLVED (writers stopped, actual state recorded, backups protected, deploys refused) whenever the schema changed, cannot be read, or a back-out cannot be verified. Never restores automatically. |
| 7 | Docker group is root-equivalent | **True by design** (`spjdeploy` is in the `docker` group). Cannot be removed while deploys run Docker. | Two GitHub keys, each limited by a root-owned SSH forced command: the check key runs only `check`, the deploy key only `status` and `deploy <commit>`; no shell, no forwarding. See the remaining risks. |
| 8 | SSH deploy access unrestricted | Not visible from the repository; checked by the server check. | `deploy/production/ssh-gate.sh` (forced command with a key mode + `restrict`); manual workflows only from main and in protected environments. |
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
| `/var/lib/spj-group-duet/config` | spjdeploy 750 | `compose.env` (domain, APP_ENV, folders, backup times), `api.env` (non-secret API settings), `offsite.env`, `allowed-ssh-keys` (approved keys with their roles). |
| `/var/lib/spj-group-duet/secrets` | spjdeploy 700, files 600 | `compose.env` (superuser, runtime and maintenance passwords), `owner.env` (schema owner password), `api.env` (JWT_SECRET, MFA_ENCRYPTION_KEY, SMTP_PASSWORD). |
| `/var/lib/spj-group-duet/state` | spjdeploy 750 | `current_commit`, `previous_commit`, `FAILED`, `IN_PROGRESS`, `protected-backups`, `required-backups`, `PROTECT_FAILED`, `protect-obligation`, `protect-hold`, `rolled-back-commits`, `offsite-sent`, `deploy.lock`, `offsite.lock`. None of them may be a link (Correction Round 8: deploys, restores and rollbacks refuse). |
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

Nothing here runs from GitHub until the owner has done these steps by hand. Run as `spjdeploy` unless
`sudo` is shown. The PR must be merged first so the checkout has these files.

**First check by the owner (bootstrap).** Before any key or workflow is trusted, the owner logs in with
his own administration key and runs the read-only check on the reviewed commit of main:

```bash
cd /opt/spj-group-duet && git fetch origin && git checkout --detach origin/main
git log -1 --format='%H %s'                        # compare with the merged commit on GitHub
sh deploy/production/server-check.sh               # PASS / FAIL / UNKNOWN summary, changes nothing
```

The summary never shows file contents, keys or addresses. It ends with READY only when every check
passed; FAIL or UNKNOWN lines say what is still open (for example the gate is not installed yet).
Before the first deploy (no `state/current_commit`), the confirmed absence of any HTTPS listener
(connection refused and no certificate presented on port 443) is **PENDING**, not a failure, and with
nothing else open the summary says **READY FOR FIRST DEPLOY** (exit 0). A certificate that fails
verification (wrong name or trust), a failed or ambiguous TLS handshake, a domain that does not resolve,
a timeout or any HTTP answer other than 200 is a FAIL (Correction Rounds 8 and 9). A last line without a
final newline in `authorized_keys` or `allowed-ssh-keys` is read like any other (Correction Round 9).

**Folders, settings, secrets:**

```bash
P=/opt/spj-group-duet/deploy/production
sudo sh $P/spj-ops init-dirs                       # folders and modes
sh $P/spj-ops init-config app.spjlive.com staging  # staging first (F28); production later (below)
sh $P/spj-ops gen-secrets                          # never replaces an existing key
#   then copy /var/lib/spj-group-duet/secrets/* to a safe offline place
sh $P/spj-ops check                                # files, modes, compose file, API logins
```

**Two GitHub keys behind the SSH gate** (as root). The existing deploy key (secret `VPS_SSH_KEY`) gets
the deploy mode; a new key pair, made by the owner on his own PC, gets the check mode
(`ssh-keygen -t ed25519 -f spj-check -C github-check`; its private half goes into GitHub as
`VPS_CHECK_SSH_KEY`, its public half onto the server):

```bash
sudo install -m 0755 -o root -g root $P/ssh-gate.sh /usr/local/sbin/spj-ssh-gate
# ~spjdeploy/.ssh/authorized_keys, one line per GitHub key:
#   command="/usr/local/sbin/spj-ssh-gate deploy-key",restrict ssh-ed25519 AAAA... github-deploy
#   command="/usr/local/sbin/spj-ssh-gate check-key",restrict ssh-ed25519 AAAA... github-check
# The approved keys with their role, one per line "ROLE FINGERPRINT" (Correction Round 8):
#   deploy SHA256:...   the GitHub deploy key (exactly one)
#   check  SHA256:...   the GitHub check key (exactly one, a different key)
#   owner  SHA256:...   the owner's own administration keys in this file (none if he uses another account)
ssh-keygen -lf ~/.ssh/authorized_keys | awk '{print $2}'   # review; give each approved key its role
nano /var/lib/spj-group-duet/config/allowed-ssh-keys
```

Keep the owner's own administration key without a forced command (or use the provider console). The
server check proves the keys, not only their fingerprints: every key in `authorized_keys` must be on the
list once; the deploy key must carry exactly `command="/usr/local/sbin/spj-ssh-gate deploy-key",restrict`
and the check key exactly the `check-key` form (in either order, nothing else); each listed owner key must
be present without a forced command or `restrict`; `authorized_keys` must not be writable by group or
others. A missing, doubled, differently restricted, unapproved or unreadable key, a list without exactly
one deploy and one separate check key, or no readable list keeps the server NOT READY. Only counts are
printed.

**GitHub (owner, in the repository settings).** Create two environments and give each the owner as a
required reviewer, then put the secrets into the environment that uses them, so a job outside that
environment cannot read them:

| Environment | Secrets | Used by |
|---|---|---|
| `production-check` | `VPS_CHECK_SSH_KEY`, `VPS_KNOWN_HOSTS`, `VPS_HOST`, `VPS_PORT`, `VPS_USER` | Server check (read-only) |
| `production` | `VPS_SSH_KEY`, `VPS_KNOWN_HOSTS`, `VPS_HOST`, `VPS_PORT`, `VPS_USER` | Deploy to production |

Create the environments first: a workflow that names an environment that does not exist creates it
without protection. Both workflows run only from `main`. Automatic deploy stays off until the
repository variable `SPJ_DEPLOY_ENABLED` is `true`.

Two more owner steps, in the same settings, before the first server check:

1. **Remove the old repository-level secrets.** Under Secrets and variables, Actions, *Repository
   secrets*, delete every `VPS_*` secret (`VPS_SSH_KEY`, `VPS_HOST`, `VPS_PORT`, `VPS_USER`,
   `VPS_KNOWN_HOSTS`, and any other). A repository secret is readable by every workflow job; the
   environment secrets above are readable only inside their environment. Delete the matching old key
   from the server's `authorized_keys` too (the server check counts unapproved keys).
2. **Limit both environments to `main`.** In each environment (`production-check`, `production`), set
   *Deployment branches and tags* to *Selected branches and tags* with the single rule `main`. The
   workflows already refuse other branches; this makes GitHub refuse them as well, even for a workflow
   file changed on another branch.

Off-server backups (after choosing storage, for example Backblaze B2, S3 or Google Drive):

```bash
sudo apt install age rclone
age-keygen -o spj-backup.key       # ON YOUR OWN PC, not the server; keep the file safe and offline
sudo rclone config                 # make a remote, for example "spjremote"
printf 'OFFSITE_AGE_RECIPIENT=age1...\nOFFSITE_REMOTE=spjremote:spj-backups\nOFFSITE_KEEP_DAYS=30\nOFFSITE_KEEP_MIN=7\n' \
  | sudo tee /var/lib/spj-group-duet/config/offsite.env
sudo cp $P/systemd/spj-*.service $P/systemd/spj-*.timer /etc/systemd/system/
sudo systemctl daemon-reload && sudo systemctl enable --now spj-offsite-backup.timer spj-disk-check.timer
```

Use a remote folder of its own for SPJ_GROUP_DUET (and a different one for staging): the copies are
pruned there (section 5), though only this application's file names are ever touched.

**From staging to production** (Correction Round 8; each step waits for the owner's approval). Staging
and production never share settings, secrets, deploy records, backups or the database. Nothing here
deletes data automatically; the one destructive step (the staging database volume) is the owner's.

```bash
sh $P/spj-ops backup-now                       # a last staging backup (it will be archived, not deleted)
sh $P/spj-ops compose down                     # stop and remove the staging services; NEVER add -v
docker volume ls                               # the staging database volume is spj_db-data
docker volume rm spj_db-data                   # DESTRUCTIVE: the owner's own step, after approval
sh $P/spj-ops promote-production app.spjlive.com   # in a terminal; asks you to type PRODUCTION
```

`promote-production` refuses (nothing changed) unless the settings are staging settings, no deploy
failure is open, no state file is a link, no deploy runs, the staging services are gone and the staging
database volume is gone. It then moves `state/current_commit`, `previous_commit`, `protected-backups`
and `offsite-sent` into `state/staging-<time>/` (the rollback guard stays in force, with a copy there),
every staging backup into `backups/staging-<time>/` (production's restore and retention never see them),
the staging `config/compose.env`, `api.env` and `offsite.env` into `config/staging-<time>/` and the
staging secrets into `secrets/staging-<time>/` (mode 700), then writes production settings
(`APP_ENV=production`) and **new** secrets, and records `promote-production` in `deploy.log` (the deploy
history stays). Afterwards: an offline copy of the new secrets, a new `offsite.env` with a production
remote folder, `allowed-ssh-keys` stays as it is, the first production deploy by hand
(`deploy.sh deploy <tip of main>`) on the new empty database, then `spj-ops setup` with the real company.

`init-config` never keeps another environment's settings silently: asked for production over staging
settings (or for another domain) it refuses and names `promote-production`. `deploy.sh` refuses a new
empty database while a deployed commit is still recorded, and names `promote-production`.

## 4. Deploys

**First deploy** (fresh, empty database): `deploy.sh` creates the three logins, runs the release as the
owner and starts everything. There is nothing to back up yet. Then, in a terminal on the server:

```bash
sh $P/spj-ops setup      # asks the questions; prints the one-time password once
```

**Every later deploy** (`deploy.sh deploy <commit>`, normally through GitHub Actions):

1. One at a time (`flock`); refused while an earlier failure or an interrupted deploy is unresolved, and
   refused when the state folder cannot take a failure record (both marker paths are written for real).
2. The deployed-commit record `state/current_commit` must be trustworthy (Correction Round 7): missing means "never deployed" and is allowed only on a proven-empty database; a record that is empty, unreadable, not exactly one commit, or not a regular file (a link, also to a valid record, or a folder) refuses the deploy, and so does a versioned database with no record. `spj-ops rollback` and `restore` refuse the same records, `deploy.sh status` shows them as not trusted, and the record and `previous_commit` are written through a new file and a rename, so a link there is replaced, never followed. The commit must be the tip of `origin/main` and must follow the deployed commit (no stale or older commit). The commit already deployed ends with success only when the release is verified serving (the same check as below); otherwise it is refused and nothing changes.
3. Settings, secret file modes and disk space (default 8 GB free on Docker's disk and the backup disk).
4. The previous release's images must be the ones tagged `latest`, so a back-out can be verified.
5. Both images built from `git archive` of the commit, labelled `org.spj-group-duet.commit=<sha>`, tagged `spj-api:<sha>`, `spj-web:<sha>`. A failed build changes nothing.
6. The database state is proven: a proven-empty database (no relation, no schema history) for a first install, or a versioned database with all three logins for an upgrade. Unreadable history, tables without history, partial logins, a failing query, a database newer than the build, or (for an upgrade) a database not at exactly the schema the deployed release was built for are refused before anything stops, because a back-out to that release could not be verified.
7. Maintenance window: `web` and `api` stop and are proven stopped (a failed stop is followed by a kill); Caddy answers with a maintenance page (503). Writers that cannot be proven stopped end the deploy as a verified back-out; nothing has changed yet. Before any "unchanged" decision later, `quiesce_db` also ends every database session of the API (its application name, or the runtime or owner login) and waits until no transaction with an id is open (Correction Round 5).
8. Verified backup (`spj-predeploy-…-<sha12>.dump`, read back with `pg_restore --list`), or on a proven-empty database the three logins. The deploy goes on only when `backup.sh` reports a published file of that name and `deploy.sh` reads it back again from the backups folder; `backup.sh` itself checks the move into place, the final file, its owner, its checksum and a verify of the final file, and removes everything on any failure (Correction Round 5).
9. `api -release` in a one-off container with the owner login (it also takes its own `before-release-…` backup); afterwards the schema must be exactly the build's version. The database fingerprint is read just before, so a failed release can be told apart: nothing changed, or something changed.
10. The new images become `latest`, everything starts, and the release must pass **`verify_release`**: the checkout is the commit, both `latest` images carry its label, the running api and web containers are those images, the schema equals what the API image reports, db, api, web and caddy are healthy, and the API reports ready. The same check closes a back-out and allows "already deployed".
11. `current_commit`, `previous_commit` and one JSON line in `deploy.log`; images of the last three deploys are kept, older `spj-api:<sha>`/`spj-web:<sha>` tags removed (never `docker system prune`).

On the server: `sh $P/deploy.sh status` shows the deployed commit, an unresolved failure and the last deploys.

### What happens when something fails (all tested, section 7)

A back-out means: check out exactly the previous commit, confirm both `latest` images carry its label,
confirm the database schema equals what that build needs, start the services, and pass `verify_release`
for that commit. Only then is the deploy closed as backed out.

**When is going back safe?** The schema version alone does not prove it: `api -release` also commits
grants, historical backfills (one transaction per company) and its release records, and a migration
could be partly committed. So `deploy.sh` proves "nothing changed" with exact sources only, never with
statistics counters (Correction Round 4: counters are reported late by a session that stays open, can
be reset, and do not see sequences; all three were reproduced):

- **Transaction ids.** Every transaction that writes gets an id, and ids are shared by every database of
  the PostgreSQL server. `mark_db` analyzes every database (`vacuumdb --all --analyze-only`, so that
  pending automatic statistics work, also in `template1` and `postgres`, does not commit later; a run
  without it showed exactly that), waits until no writing transaction is open, and records the next id. `unchanged_since` requires every id assigned since then to be **aborted**
  (`pg_xact_status`); a committed or still running one counts as a change. Autovacuum is paused for
  that window and put back afterwards, because its own `ANALYZE` or `VACUUM` commits an id and would
  otherwise turn a safe back-out into an unresolved stop. If the pause cannot be proven, the mark
  fails and going back is not treated as safe. The pause is recorded in `state/autovacuum-paused`
  before it is applied. A kill or a reboot cannot run the exit handler, so `deploy.sh resolve` and
  the next deploy turn autovacuum back on from that record. Putting it back uses `ALTER SYSTEM RESET`.
  A database already at the wraparound freeze age is not paused: that vacuum still runs while
  autovacuum is off, and the deploy stops rather than enter the proof window.
  "No transaction open" is an exact count (Correction Round 5): ids in the snapshot's list, ids held by
  any session, prepared transactions; read between two equal readings of the next id. The snapshot's
  `xmin = xmax` alone was not enough: an open transaction holding the newest id leaves both equal (the
  d5a0078 check said "unchanged" with such a writer open; reproduced in `dbproof-tests.sh`).
- **Writers stopped first.** A session in a transaction that has no id yet writes only later, after the
  check (reproduced). So before `unchanged_since`, `quiesce_db` ends the API's sessions and requires no
  open transaction; `unchanged_since` itself also refuses while one is open. A session that cannot be
  ended, or another writer that stays open, means "not proven" (unresolved, never backed out).
- **Sequences.** `nextval`/`setval` change a sequence without a transaction id, so every sequence's last
  value is compared.
- **Definitions and rights**, hashed (tables, columns, constraints, functions, schemas, triggers,
  policies, rights, default rights, role memberships, logins; `TRUNCATE` changes the file node).

Anything that cannot be read, or a writing transaction still open when marking, means "not proven".

| Situation | Back-out only when | Otherwise |
|---|---|---|
| Release failed | schema version unchanged **and** proven unchanged since just before the release | unresolved |
| New version not verified | no migration applied **and** proven unchanged since just before it started | unresolved |

A successful release with no migration still commits its backfills and records. Going back over them
rests on F09 (docs/RELEASE.md): backfills are the same for every build with the same `BackfillVersion`,
a build that changes them raises it, `release_state` keeps the highest version, and an older build
refuses to start on a higher one. `verify_release` then fails for the previous release (its API never
becomes ready), so the deploy ends unresolved instead of backed out (tested: scenario `cr3`, raised
`BackfillVersion`). Anything else that writes during the window (there should be nothing: api and web
are stopped) also counts; that can only turn a back-out into an unresolved stop, never the other way round.

| Failure | Result |
|---|---|
| Image build fails | Nothing changed, production keeps serving. |
| Low disk, stale or older commit, second deploy at once, unresolved failure, previous images missing, state folder not writable | Refused before any change. |
| The deployed commit again | Success, nothing changed. |
| Database state not proven (history unreadable, tables without history, partial logins, role query error, newer schema, schema not the deployed release's) | Refused before any change; writers never stopped. |
| Verified backup fails or is not published (move, owner, checksum, final file or read-back fails) | Back-out; closed only when verified. |
| Release fails before any migration (schema proven unchanged) | Back-out; closed only when verified. |
| New version unhealthy, no migration applied | Back-out; closed only when verified. |
| The deployed commit again, not verified serving (a service down, another image tagged latest, a container not running the latest image, schema mismatch) | Refused, nothing changed. |
| api and web cannot be proven stopped at the window start | Back-out; closed only when verified. |
| Release fails having changed something with the schema version unchanged; new version not verified after changing the database | Unresolved. |
| Any back-out step fails (checkout, labels, schema, compose up, health, readiness) | **Unresolved:** api and web stopped and proven stopped (`writers=stopped` in `state/FAILED`; if a stop and a kill both fail, `writers=running`, the result is `unresolved-writers-running` and the message says it is NOT fail closed), `state/FAILED` names the failed step and the actual state, backups protected (`backups_protected=yes`, or `NO: <why>`), deploys refused until resolved. While `FAILED` or `IN_PROGRESS` exists, `backup.sh` and `offsite-backup.sh` prune nothing, so a failed protection cannot lose a recovery backup. `IN_PROGRESS` is removed only after `FAILED` is proven written; if it cannot be written (full disk, broken folder), `IN_PROGRESS` stays with the reason added and refuses deploys the same way. |
| Release fails after migrations, schema cannot be read, or schema after the release is not the build's | Unresolved, as above. |
| First deploy fails with the database still proven empty | Nothing was serving; recorded, and a new deploy may run. Otherwise unresolved. |
| Deploy interrupted (killed, server crash) | `IN_PROGRESS` stays; api and web stay stopped; new deploys refused. |
| SSH connection drops during a deploy | The deploy carries on (own session); its output stays in `deploy-*.log`. |
| Server reboot | Docker starts every service again by its restart policy; services stopped by a failed deploy stay stopped. |

Nothing restores a database automatically: a restore could throw away business entries.

Restores and rollbacks by hand (Correction Rounds 8 and 9): the chosen backup is copied once into the
private state folder, and that staged copy is what gets checked and restored: its digest must equal the
backup's own checksum record (exactly one record, for that name; required for the files `backup.sh`
writes) and `backup.sh verify` reads it whole, all before anything stops. A truncated, changed or
mismatched file is refused with production untouched. The API and web start again after a failed
restore only when the live database is positively proven to be the same database as before
(`restore-db.sh prepare` exit 10 and the same identity read again; after a failed release, the set-aside
database put back and checked by identity) and no deploy failure is open. Anything else (an unexpected
exit, a killed command, a lost reply, an identity that differs or cannot be read) is **unresolved**:
`restore.sh` exits 3, stops the API and web, checks that neither is still running, and never reports them stopped when that check fails or cannot be read. Every database copy is kept, and `spj-ops` writes
`state/FAILED` (`kind=restore`, `writers=unknown`: writer status is not inferred), so deploys are
refused and pruning pauses until `deploy.sh resolve`. Before the restore or rollback script runs,
`spj-ops` writes `state/IN_PROGRESS` (`kind=restore` or `kind=rollback`). If that command is killed,
`deploy.sh resolve` clears the marker; there is no deploy commit to guard. A restore or rollback is
refused while another restore or rollback marker is open. While a **deploy** `IN_PROGRESS` or `FAILED`
is open, restore and rollback still run, writers stay stopped even after a successful restore or
rollback, and the deploy marker is left in place. A successful recovery does not start the API, web
or Caddy. After `deploy.sh resolve`, start the services and check the API health:
`docker compose up -d api web` (rollback: `up -d api`, health, then `up -d web caddy`) and
`docker compose exec -T api wget -qO- http://127.0.0.1:8080/api/v1/health`.
`restore.sh` and `rollback.sh` bind the live database identity before staging and pass that identity
to `prepare` and `swap`. A missing identity, a concurrent replacement, or an identity that is not the
bound one is refused before the live database is renamed. An originally absent database is bound as
`none`. Temporary protection cleanup fails if a hold or obligation file cannot be removed or is still
present; permanent and incident names stay listed, and a later retry can finish the cleanup.
`restore-db.sh` owns a staging database only after proving the name free and creating it itself; a
catalog error, a failed or ambiguous create or a same-name database is never dropped. The staging
database identity recorded when it was created is checked before `api -migrate-only`, again after
migration, and before swap and cleanup. An absent, malformed, mismatched or unreadable identity is
refused before mutation, and cleanup never drops a staging database by name alone. A rollback is
refused when no deployed commit is recorded (the commit it goes back from could not be guarded).
`spj-ops rollback` treats four ends separately: a genuine refusal with the database as it was
(exit 1), verified success (exit 0, `current_commit` written and read back as the original target),
partial (exit 4: the earlier API is healthy on the restored database, web or caddy did not start),
and uncertain. Partial and uncertain ends keep `FAILED`, protect the backup, and block deploys and
pruning until `deploy.sh resolve`. A missing target or a failed state write is uncertain, not success.
An identity command is trusted only when it exits 0 and prints exactly one valid value (`none` is the
absence sentinel). A swap refusal is accepted only when the swap prints `LIVE_UNCHANGED` for the
identity bound before the swap and a separate successful read returns that same identity. A lost
reply, a changed identity or an unreadable identity is uncertain: writers stay stopped, copies stay,
and `spj-ops` records `FAILED`. `spj-ops rollback` resolves the target once and passes that full
commit id to `rollback.sh`, which refuses a branch or other moving name. Success is not reported as a
normal next deploy while an earlier marker is still open. The protected-backup list is rewritten with
one name per line, including when the previous last line had no newline; a failed write is recorded
as `backups_protected=NO` and in `state/PROTECT_FAILED`. Before a restore, rollback or release can
put a backup at risk, its exact name is written first to `state/protect-obligation`, then to
`state/required-backups` and `state/protected-backups`. The obligation is independent of those
two lists: if both appends miss the same name, `resolve` still refuses until that name is listed.
`resolve` refuses a malformed list, and it refuses while any required or obligated name is missing
from `protected-backups`, even when the remaining lines are valid. Repair the list by adding those
exact names. Do not change `backups_protected=NO` to yes by hand. After the names are listed,
`resolve` checks the list and may clear the incident. Incident protections stay listed. An incident
with no required backup and a trustworthy list can still be resolved. While protection cannot be
proved, deploys and local and remote pruning stay blocked. A successful deploy or a verified clean
back-out releases only that operation's temporary pre-deploy hold. Permanent, unknown and incident
protections stay.
Local and offsite pruning pause on an unreadable or malformed protection list. An offsite
confirmation that is duplicated, conflicting or accompanied by a malformed row stays as written
across later cycles, is not counted, and is not used to delete a copy, until it is reconciled by hand.
The sent list is replaced only after the whole file is read, rewritten and read back. A partial
read, a failed write or a failed rename leaves the previous list. One malformed row makes the
whole list untrusted: fresh unrelated backups are not confirmed or pruned until an operator
removes or corrects that row by hand and runs the offsite copy again. Later size checks are
metadata only; the digest is read from the remote bytes when a copy is sent. A restore or
rollback restarts writers only when every `LIVE_UNCHANGED` line names the database identity
bound before the operation and a fresh read returns that same identity. Before the swap renames
anything, the original identity is read again and the fallback name must be free. After a
successful swap, restore and rollback continue only when the fallback name and identity are one
consistent pair for that original database. An empty pair is accepted only when the live database
was proven absent. A missing, duplicate, malformed or mismatched pair keeps writers stopped, skips
the release or the API start, and leaves the incident unresolved. An automatic put-back
runs only when the fallback identity is that original identity, and the live identity is read
again afterward. A missing, conflicting or changed identity keeps writers stopped and copies kept.

**After an unresolved stop** (owner, on the server): read `deploy.sh status` and the deploy log, then either
fix the cause in a new commit, or restore the protected backup:

```bash
sh $P/spj-ops restore spj-predeploy-….dump   # a file name in backups/; asks you to type RESTORE
sh $P/deploy.sh resolve                      # asks you to type RESOLVED
```

`resolve` adds the failed or interrupted commit to the rollback guard (below), so GitHub's automatic retry of it is refused; deploy it again by hand, or push a fix as a newer commit.

`deploy.sh resolve`, `spj-ops restore` and `spj-ops rollback` take the deploy lock: they are refused
while a deploy runs, so a marker is never removed under a running deploy.

Going back to an earlier release uses `spj-ops rollback <before-release file name> <commit>` (docs/RELEASE.md, Rollback); afterwards the deploy record names that commit, and the release you went back from is deployed again only by hand (Actions, "Deploy to production", Run workflow, with its commit) or by a new commit. This does not rest on GitHub's deploy status. **The rollback guard** `state/rolled-back-commits` (one line per commit: `<commit> <why>`) lists commits an automatic deploy never brings back:

- the rolled-back-from commit, written by `spj-ops rollback` (Correction Round 5);
- the commit of a **failed or interrupted deploy** (Correction Round 6): read from `FAILED` (`commit=`) or `IN_PROGRESS`, written by `spj-ops rollback` while that marker is open (when the record still names the previous commit, as after a failed deploy, the rolled-back-from commit is not the failed one) and again by `deploy.sh resolve`.

`spj-ops rollback` writes the guard **before** it changes anything and refuses the rollback when it cannot (or when an open marker names no readable commit). Nothing is written through a link (Correction Round 7): a guard path that is a link, also a dangling one, refuses the write, and a new guard file is made with noclobber; `deploy.sh resolve` refuses, keeping the marker, in the same cases. `deploy.sh` refuses an automatic deploy (exit 1, never retried) of a listed commit, and refuses every automatic deploy while the guard cannot be trusted: not a regular file (a folder or a link), unreadable, or any malformed line. A manual dispatch sends `deploy <sha> <run> manual` through the gate and is allowed; any successful deploy (manual, or a newer commit) clears the guard. `deploy.sh status` lists it. Backup files belong to the API user, so `spj-ops` has the backup service copy the chosen file into the private state folder for the script and deletes the copy afterwards.

## 5. Backups

| Kind | File | When | Kept |
|---|---|---|---|
| Daily, custom format | `spj-YYYY-MM-DD_HHMMSS.dump` | 02:30 IST | 14 days |
| Daily, plain SQL (portable, gzip) | `plain/spj-…sql.gz` | 02:30 IST | 14 days |
| Before each deploy | `spj-predeploy-…-<sha12>.dump` | each deploy | 30 days |
| Before each release (`api -release`) | `before-release-….dump` | each release with migrations | 30 days |
| Database Backup screen (manual, uploaded, before-restore) | as the app names them | by people | not deleted by scripts |

Every file is checked after writing and gets a SHA-256 in `meta/`. The check (`backup.sh verify`, also
used before a release and by `spj-ops restore`/`rollback` before anything stops) reads a custom dump to
its end (`pg_restore --list`, the schema history table, then a full `pg_restore -f /dev/null`: a truncated
dump keeps a readable table of contents, Correction Round 8), a plain dump with `gzip -t` and pg_dump's
closing line, and compares the file's own bytes with its checksum file, which must hold exactly one
record for that file's name (Correction Round 9: another backup's valid record, mixed or doubled records
are refused); a file of this script without one is refused. Only exact names of this script count
toward retention or are removed (`spj-<date>_<time>[-N].dump`, the same `.sql.gz`,
`spj-predeploy-<date>_<time>-<commit12>[-N].dump`, the API's `before-release-…`); any other name is left. Each run writes into a temporary file of its own and publishes it with a hard link, which
never replaces an existing file; a second backup in the same second gets the next free name (`-2` …),
operations take a lock in `meta/`, and a failed run removes only what it made itself (Correction Round 8). Publishing checks every step (Correction Round 5): the move into place, the final file present and the partial file gone, the owner, the checksum written and read back, and a verify of the final file; any failure removes the file and its checksum and the run fails (no `BACKUP=` line, no daily success marker). The daily success marker is written and checked too. The off-server copy (`offsite-backup.sh`, Correction Round 9) treats its sent list (`state/offsite-sent`: name, size and SHA-256 of each encrypted copy) as a hint: every run lists the remote, sends a recorded copy again when it is missing and reports one of another size without touching it. A new copy is encrypted once from a private copy that matches its own checksum record, kept in `state/offsite-pending` until confirmed (age encrypts differently each time, so a retry sends the same bytes), uploaded under a temporary name recorded there, read back and compared by SHA-256, moved to its final name (never over an existing object) and read back again; only then is it recorded. An object already at the final name without a matching record is never overwritten or removed; the only objects removed on a failure are this script's own recorded temporary uploads. Remote copies are pruned only after a fully successful cycle (every copy confirmed, nothing pending, a daily dump from the last 26 hours, the remote listed, no deploy failure open, a protection list whose every line, the last one too, is a backup name), only exact backup names at the top of the remote folder, one name at a time, older than `OFFSITE_KEEP_DAYS` by the date in the name, never the newest `OFFSITE_KEEP_MIN` (7) confirmed copies of each kind and never a protected copy. A confirmed copy is a managed name with exactly one well-formed sent record: a positive size matching the remote object and a 64-hex SHA-256. Duplicate, conflicting, malformed or size-mismatched records are reported, not counted and not deleted. Empty, invalid, unrecorded or size-mismatched objects do not count toward the minimum and are not deleted, so an old object with no record stays until it is confirmed or removed by hand. Lookalike or unknown names are never counted or touched. Recorded copies are checked by size on later runs (metadata); the digest is read back from the remote bytes when a copy is sent. A dump is not started when the disk
has less than 4 GB (or twice the database size) free. The newest 3 of each kind and every file listed in
`state/protected-backups` are always kept. `spj-ops backup-now` takes one straight away.

The backup service's health check (`backup.sh health`) reads evidence kept in `meta/`, so a restart of
the container never makes an overdue or failed daily backup look healthy (Correction Rounds 8 and 9).
`last-daily-ok` holds one line: the time and the names of the completed daily pair from the same
publication, including a same-second `-2` suffix. Healthy only when that time is
within 26 hours and not in the future, both files of the pair are present and not empty, each has a valid
checksum record of its own, and no later daily backup failed (`last-daily-failed`); or on a genuinely
new install: no daily backup ever taken or failed, no daily dump, and `installed-at` (written once,
when the service first finds an empty folder) holding a time within 26 hours. Missing, empty, malformed,
future-dated, linked or inconsistent evidence is unhealthy. This is the light check at every poll; each
file is read whole and checked when it is published.

## 6. GitHub Actions

| Workflow | When | Secrets | Reaches the server |
|---|---|---|---|
| `CI` (unchanged) | push, pull request | none | no |
| `Production deploy scripts (INFRA-01)` (`infra.yml`) | every push to main; pull requests touching `deploy/`, Dockerfiles, migrations; by hand | none | no (throwaway Docker server on the runner) |
| `Server check (read-only)` (`server-check.yml`) | by hand, from main only, environment `production-check` | `VPS_CHECK_SSH_KEY` and host settings | `check` through the check-key gate; no repository code is sent |
| `Deploy to production` (`deploy.yml`) | when CI or the scenarios finish for a push to main, or by hand from main; off unless `SPJ_DEPLOY_ENABLED=true` | `VPS_SSH_KEY` and host settings (deploy job only) | `deploy <sha> <run>` through the deploy-key gate |

`deploy.yml` has two jobs. The **gate** job (no secrets) runs `deploy/production/ci-gate.sh`: the commit
must be the tip of main, and the newest run of **both** `ci.yml` and `infra.yml` for a push of exactly
that commit to main must have finished with success. When one of them is missing or still running, an
automatic run waits (the other workflow's completion starts the check again); a manual run refuses.
Failed, cancelled, timed-out or unreadable runs refuse. Waits and skips end green; only a refusal fails
the job. A manual run on a stale commit refuses.

**No deploy run is replaced, and a busy server is retried.** `deploy.yml` has its own concurrency group
(`production-deploy`) with `queue: max`: by GitHub's documentation the default allows one pending run and
"any additional pending runs cancel the previous one", while `queue: max` keeps up to 100 pending runs in
order. The read-only server check uses its own group (`production-check`), so neither it nor a manual
dispatch can take the place of a pending automatic run (Correction Round 4: both workflows shared
`production-server` before). When the server's lock is held (a deploy, `resolve`, `spj-ops restore` or
`rollback`), `deploy.sh` exits 75 and the deploy job tries again every 60 seconds for 30 minutes. The
queueing itself is GitHub's behaviour and cannot be run from a pull request (manually started workflows
must be on main); the workflow policy test checks the settings.

**No eligible automatic deploy is lost.** An automatic run does not decide on the commit whose workflow
started it but on the tip of main at the moment the gate runs. The deploy job writes the commit status
`spj/production-deploy` (success or failure) on the commit it deployed; a tip that already carries a
success is skipped, and a missing or unreadable status never skips (the server's verified "already
deployed" makes a repeat harmless).

| GitHub behaviour | Why nothing is lost |
|---|---|
| One run of the group at a time; with `queue: max` pending runs wait in order (beyond 100 pending, GitHub cancels new ones) | Every run decides on the current tip when it runs; if a run were cancelled, a later one still decides on the tip. |
| CI and scenarios finish at the same moment | Two runs, one after the other: the first deploys the tip, the second sees `spj/production-deploy` success and skips. |
| A workflow re-run (failed then passed) | Its completion starts a new run, which decides on the tip; the newest run attempt counts. |
| The other workflow still running | Wait; its completion starts the next run. |
| A newer push while a deploy runs | The newer push's runs queue behind it and deploy the newer tip. |
| A deploy fails | Its status is failure; the next completion on that tip tries again. The server refuses while the failure is unresolved, and after `resolve` (or a manual rollback) the failed commit is in the rollback guard, so the retry is refused too (Correction Round 6); it is deployed again only by hand or replaced by a newer commit. A back-out that changed nothing records no failure, so its retry runs normally. |
| A manual rollback (`spj-ops rollback`) | The server's record follows: `current_commit` becomes the rolled-back-to commit (and `deploy.log` gets `manual-rollback`), so the next deploy runs normally. The server's rollback guard refuses every automatic deploy of the rolled-back-from commit, also when its GitHub status is missing or unreadable and on queued retries; redeploying it is a **manual dispatch** (sent as `manual`) or a new commit. |
| A restore (`spj-ops restore`) | The code and record stay (the restore ends with that version's release); `deploy.log` gets `manual-restore`. | Only then does the **deploy** job start,
in the `production` environment. `infra.yml` runs on every push to main (not cancelled by a newer push),
so the evidence the gate needs always exists. Permissions: `contents: read`, `actions: read`. SSH uses
`StrictHostKeyChecking=yes` with `VPS_KNOWN_HOSTS`. Deploys and server checks use separate concurrency groups (above).

## 7. Test evidence

`deploy/production/tests/scenarios.sh` runs every row of the failure table against a real Docker engine
with synthetic data. In this task it ran in a cloud sandbox where Alpine's package mirror is blocked, so
the API image there was a stand-in (the real Go code of each commit on `postgres:17-alpine`, which has the
same PostgreSQL 17 client tools); the web image was the real Dockerfile. The `infra.yml` workflow runs the
same script on GitHub with both real Dockerfiles. Results: see the PR description and the handoff
(docs/handoffs/INFRA-01.md).

**Correction Round 4 evidence.** Code head `6242837f3cec40e0ed020044014afad059244797` (the commit after it
changes only this runbook and the handoff): CI run 50505450008, 8 of 8 jobs passed; infrastructure run
50505450005: ShellCheck passed, static tests 53 of 53, scenarios 144 of 144 with the real Dockerfiles.
Local sandbox (non-root docker-group user, stand-in API image): scenarios 144 of 144.

**Correction Round 9 evidence.** Code head `9c69ff43dd32586c2de3ea1bf7d4d67feb54181a` (the commit after
it adds only this evidence and the handoff): CI run 50638012296, 8 of 8 jobs passed; infrastructure run
50638012286: ShellCheck passed, static tests 141 of 141, backup publishing and health 60 of 60, off-server
42 of 42 (stand-in rclone, real `age` round trip) and 30 of 30 with the real rclone on a disposable
local-folder remote, restore tests 29 of 29 (real PostgreSQL 17, container shell), database proof race
tests 9 of 9, scenario safety tests 34 of 34, scenarios 209 of 209 with the real Dockerfiles. Local
sandbox (non-root docker-group user, stand-in API image, real rclone 1.68.2): the same counts. The Round 9
tests on the a14d868 code: static 11 failed, backup 16 failed, off-server with the real rclone 13 failed,
restore 23 failed. The old FAIL / new PASS table is in docs/handoffs/INFRA-01.md.

**Correction Round 8 evidence.** Code head `90cafd6` (full SHA in the PR description; the commit after
it adds only this evidence): CI run 50591581878, 8 of 8 jobs passed; infrastructure run 50591581872:
ShellCheck passed, static tests 128 of 128, backup publishing and health 38 of 38, off-server 27 of 27
(with a real `age` round trip), database proof race tests 9 of 9, scenario safety tests 34 of 34,
scenarios 206 of 206 with the real Dockerfiles (including `cr8` and `promote`). Local sandbox
(non-root docker-group user, stand-in API image): the same counts. The Round 8 tests on the f8468b8
code: static 31 failed, backup 17 failed, off-server 10 failed, scenarios `cr8` and `promote` (run with
`first`) 21 failed. The per-finding matrix is in docs/handoffs/INFRA-01.md.

**Correction Round 7 evidence.** Code and runbook head `3867a10868b8e0cf395b925f6d2ba1ec21ee0574` (the commit after
it adds only this evidence): CI run 50581333185, 8 of 8 jobs passed; infrastructure run 50581333157:
ShellCheck passed, static tests 91 of 91, backup publishing 13 of 13, off-server 10 of 10, database proof
race tests 9 of 9, scenario safety tests 33 of 33, scenarios 182 of 182 with the real Dockerfiles (including
`cr7`). Local sandbox (non-root docker-group user, stand-in API image): the same counts. The new tests on
the a367caa code: static 11 failed, scenario `cr7` all 10 checks failed (clean run with `first`, whose
checks passed), safety tests 3 failed (foreign-owned files, taken-over container, moved image tag).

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

**Correction Round 5 evidence.** Code head `86ba66134245c53fc47f72d20a3b6b551be822a7` (the commit after it
changes only this runbook and the handoff): CI run 50517800381, 8 of 8 jobs passed; infrastructure run
50517800340: ShellCheck passed, static tests 60 of 60, backup publishing tests 13 of 13, off-server tests
10 of 10, database proof race tests 9 of 9 (real PostgreSQL 17), scenarios 154 of 154 with the real
Dockerfiles, including "production-like 'spj' resources untouched". Local sandbox (non-root docker-group user,
stand-in API image): the same, scenarios 154 of 154. The same tests against the d5a0078 scripts: backup 2 of
13, off-server 6 of 10, database proof 7 of 9.

## 8. Remaining risks and gaps

- **Scenario tests are isolated** (Correction Rounds 5 and 6): their own Compose project, image and volume prefix (`spjtest<random>`), and they refuse to run with the prefix `spj`, on a machine with the production folders, or when resources of their prefix exist. They create production-like `spj` sentinels (volume, network, container, images) and prove them untouched. Their files live in a new folder they make and mark (`spj-infra-XXXXXX` inside `SPJ_TEST_DIR` or the temporary folder); cleanup removes only that marked folder, never `SPJ_TEST_DIR` or anything beside it, and every inherited `SPJ_*` and `COMPOSE_*` setting is dropped so no state, backup, setting or secret path can come from the caller (`scenario-safety-tests.sh` proves sentinel files survive completion, refusal, failure and interruption). Production-like sentinels they make carry the run's owner label (images: the image id they were tagged to); cleanup removes only what still carries it, so a resource another project made or took over by the same name meanwhile is left alone (Correction Round 7). Files in the test folder that a container wrote as another user (backups belong to the API user) are given back through a throwaway container before the folder is removed. Still, never run them on the production server.
- **Docker group = root.** Anyone with a shell as `spjdeploy` is root. The gate limits both GitHub keys; keep
  any other key for `spjdeploy` personal and protected.
- **GitHub environment protection is an owner setting.** The workflows name `production-check` and
  `production`; their required reviewers, environment secrets, the `main`-only deployment branch rule and
  the removal of old repository-level `VPS_*` secrets (section 3) are done by the owner and cannot be
  checked from the repository.
- **GitHub queue behaviour is GitHub's.** The no-loss argument (section 6) rests on documented
  concurrency behaviour; the gate logic is tested with synthetic run lists, not against GitHub itself.
- **"Unchanged" errs on the safe side.** Any committed transaction in the window (autovacuum, a manual
  query) or any sequence use, even by an aborted insert, turns a back-out into an unresolved stop that
  needs the owner. It can never turn a change into a back-out.
- **A new version that writes while its checks fail is never backed out.** The API marks pending
  security notifications as sent once a minute; if any are pending when a new version starts and then
  fails its checks, the deploy ends unresolved instead of backed out. The same happens when autovacuum
  runs during the minutes the new version is checked (its transactions count too): seen in some local
  test runs, safe, but it needs the owner. The test for this back-out pauses autovacuum for that deploy.
- **Deploying main = trusting main.** The gate runs the `deploy.sh` of the commit already on the server, and the
  deployed code runs as containers. Only reviewed, merged commits reach main (owner merges).
- **Maintenance login reaches owner rights** (F10 design for the in-app restore), see section 1.
- **RPO is 24 hours.** F04 asks for WAL archiving and point-in-time recovery (RPO 15 minutes). Not built here.
- **No Content-Security-Policy** header yet (Next.js inline scripts need a nonce setup); other headers are set.
- **Off-server copies need the owner's storage choice**; until then backups exist only on the server. The retention rules are tested against a stand-in `rclone` on a local folder, not a cloud remote.
- **Off-server copies already recorded are checked by size on later runs**, not read back each time (a full read-back happens when a copy is sent); a copy changed at the remote to the same size would be noticed only by a restore drill. The real `rclone` was tested on a disposable local-folder remote only (Correction Round 9).
- **The staging database volume is removed by the owner**, not by any script (section 3, "From staging to production").
- Monitoring is local (health checks, `deploy.log`, `disk.log`); no alert reaches a phone yet.
- Branch protection on main is recorded in the [F02 record](CONTINUITY.md#f02-branch-protection-verified-awaiting-merge-of-this-record) (VERIFIED, awaiting merge of that record). The deploy workflow's checks do not replace it.
- F28 (staging) is satisfied only after the first staging deploy on the real server.

## Activation checklist

Each line waits for the owner's explicit approval. Nothing below has been done yet.

1. Independent review of PR 46; the owner merges.
2. First check by the owner on the server (section 3, bootstrap); read the FAIL and UNKNOWN lines.
3. On the server: `init-dirs`, `init-config … staging`, `gen-secrets`, offline copy of the secrets, `spj-ops check`.
4. SSH gate with the deploy-key and check-key lines; `allowed-ssh-keys` with the approved keys and their roles (deploy, check, owner).
5. GitHub: environments `production-check` and `production` with the owner as required reviewer, and their secrets.
6. Run **Server check (read-only)** from main; before the first deploy it should end READY FOR FIRST DEPLOY (only HTTPS PENDING).
7. First deploy as staging, by hand on the server (`deploy.sh deploy <tip of main>`), synthetic data only.
8. `spj-ops setup` with synthetic company data; test sign-in, MFA, HTTPS, a backup, a restore with `spj-ops restore` (F28).
9. Off-server backups: storage, `age` key kept offline, timers; restore one encrypted copy on another machine.
10. Production, as in section 3 "From staging to production": last staging backup, services down, the owner removes the staging database volume (destructive, its own approval), `spj-ops promote-production`, new offline secrets copy, first production deploy by hand, then `spj-ops setup` with the real company and super admin.
11. Turn on automatic deploy: repository variable `SPJ_DEPLOY_ENABLED=true`.

Separate pending decisions or checks, not covered by this PR: RPO 15 minutes (WAL archiving and point-in-time
recovery), RTO 2 hours (needs a timed restore drill on the real server), off-server recovery evidence, F02
branch protection (VERIFIED, awaiting merge of the record), F28 staging.
