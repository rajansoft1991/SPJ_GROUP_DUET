# Database logins: owner, runtime and maintenance (F10)

SPJ_GROUP_DUET can use three PostgreSQL logins, each with one job:

| Login | Used by | May do | May not do |
|---|---|---|---|
| **Owner** | `api -release`, `api -setup` (`MIGRATION_DATABASE_URL`) | Own the database and every object in schema `public`; run migrations and historical updates; grant the runtime login its rights. It bypasses row-level security so a full backup can read every company. | Superuser, create roles, create databases, replicate. |
| **Runtime** | The serving API (`DATABASE_URL`) | Read and write rows: plain tables directly, business tables only inside a company transaction (`SET LOCAL ROLE erp_app` with `app.company_ids`), so it sees only the companies and branches of the signed-in user. Add to the audit trail. | Create, change or drop any table, schema or policy; create or change roles; turn off row-level security; write the schema history, release records or the record of an unfinished restore; change or empty the audit trail; take a full backup or restore one. |
| **Maintenance** | Backups and restores, from the Database Backup screen or after a restore (`MAINTENANCE_DATABASE_URL`) | Act as the owner, but only when it says so (`options=-c role=<owner>` in its URL); it holds no rights of its own. | Anything without the owner's role. |

When only `DATABASE_URL` is set, one login does all three jobs, as before F10. That is how a
local development database and the current Docker setup run today. The API still starts, and says
in its log that it serves with the schema owner's login (a warning on a deployed server).

The logins are separate as soon as `MIGRATION_DATABASE_URL` or `MAINTENANCE_DATABASE_URL` differs
from `DATABASE_URL`. This one rule decides both what the serving API checks and what the release
checks:

- **Serving.** Ownership is no exception: a runtime login that is a superuser, owns the database or
  owns any object in `public` is refused like any other excess right.
- **Release** (`-release`, `-setup` and the release after an in-app restore). Before it reads the
  schema, takes the safety backup, grants anything, applies a migration or writes the release log,
  it refuses to run as the runtime login (for example `DATABASE_URL` and a maintenance connection
  set but no `MIGRATION_DATABASE_URL`), as a login that neither owns the database nor is a superuser,
  or when the runtime login holds more than row rights. A refused release changes nothing.

With one login for everything (neither `MIGRATION_DATABASE_URL` nor `MAINTENANCE_DATABASE_URL` set,
or both equal to `DATABASE_URL`) the release runs as that login, as before F10. In every mode a
`DATABASE_URL` that is empty or not a connection string names no runtime login, and the release
refuses before changing anything.

## Settings

| Variable | Default | Login |
|---|---|---|
| `DATABASE_URL` | required | Runtime: the login the API serves with |
| `MIGRATION_DATABASE_URL` | `DATABASE_URL` | Owner: used by `-release` and `-setup` |
| `MAINTENANCE_DATABASE_URL` | `MIGRATION_DATABASE_URL` | Maintenance: backups and restores |

With separate logins (`MIGRATION_DATABASE_URL` or `MAINTENANCE_DATABASE_URL` differs from
`DATABASE_URL`), the release needs `MIGRATION_DATABASE_URL` set to the owner's login; serving needs
only `DATABASE_URL` and `MAINTENANCE_DATABASE_URL`. Then:

- every release grants the runtime login exactly the rights above, and refuses a runtime login
  that holds more;
- every ordinary start checks the runtime login and stops if it can create roles or databases,
  bypass row-level security, replicate, create objects or schemas, or act as the owner;
- the Database Backup screen backs up and restores with the maintenance login, never the runtime
  login, and the release that follows every restore runs with it too.

A space in `options` is written `%20` in a URL (`options=-c%20role%3Dspj_owner`); PostgreSQL does
not read `+` as a space there.

## Creating the logins

`deploy/db-roles.sql` makes or updates the three logins on one database. A superuser runs it once,
connected to that database, with the names and passwords chosen by the owner of the server:

```
psql --dbname=<database> --file=deploy/db-roles.sql \
  --set=owner=spj_owner --set=runtime=spj_app --set=maintenance=spj_maint \
  --set=owner_password=... --set=runtime_password=... --set=maintenance_password=...
```

It runs in one transaction and can be run again. It:

1. creates or updates the three logins with the attributes in the table above;
2. makes the maintenance login a member of the owner (without inheriting its rights) and gives the
   owner the right to grant `erp_app`;
3. makes the owner the owner of the database and of every table, view, sequence, function and type
   in `public`, so an existing database keeps its data and history;
4. sets the owner's default privileges so later tables reach `erp_app` as before;
5. stops everyone else from creating objects in `public` or schemas in the database, and lets the
   runtime and maintenance logins connect.

Then run the release once with the owner and the runtime login, and start the API:

```
MIGRATION_DATABASE_URL=postgres://spj_owner:...@db/spj \
DATABASE_URL=postgres://spj_app:...@db/spj \
api -release

DATABASE_URL=postgres://spj_app:...@db/spj \
MAINTENANCE_DATABASE_URL='postgres://spj_maint:...@db/spj?options=-c%20role%3Dspj_owner' \
api
```

Migration 00042 also takes back from `erp_app` every write to the schema history and release
records and every change to the audit trail, in all installations, whether the logins are
separate or not.

## Backups and restores

- A backup taken by the maintenance login (acting as the owner) holds every company's data.
- A restore runs in one transaction as the owner, so every object stays owned by the owner, and
  the release that follows it grants the runtime login again and checks it holds no more. In the
  serving API that release runs through the maintenance connection acting as the owner, so the API
  needs only `DATABASE_URL` and `MAINTENANCE_DATABASE_URL`, never the owner's own credentials. This
  includes a backup made before the logins were separated, which holds no rights for the runtime
  login.
- A backup taken before the logins were separated holds default privileges for the login that ran
  the migrations then. A restore by a login that is not a superuser leaves those entries out; the
  release that follows sets the owner's default privileges again.
- The runtime login cannot take a full backup or restore one: both fail and the database is left
  as it was.
- Rollback after a failed upgrade works as in [RELEASE.md](RELEASE.md): restore the release's
  safety backup with the maintenance login and start the earlier version.

## Tests

`backend/internal/dbroles/roles_db_test.go` (CI job "Database roles (F10)") makes the three logins
with `deploy/db-roles.sql` on throwaway `*_test` databases, a fresh one and one built and seeded by
an earlier release (41ac3c5), and proves:

- the runtime login reads and writes in its own company, sees nothing of another company, cannot
  change another company's rows or move a row there, and sees no business rows outside a company
  transaction;
- one reused connection carries no company scope and no role switch after a company transaction,
  also after a failed one;
- the runtime login is refused schema changes, role management, turning off row-level security,
  writing the schema history or release records, changing or emptying the audit trail, running
  programs and reading server files (permission denied, 42501);
- the runtime login cannot back up or restore; the maintenance login can, directly and through the
  Database Backup screen, and every object stays owned by the owner;
- on the upgraded database, the release's safety backup restored by the maintenance login gives
  back the earlier release's database, the earlier release starts on it, and the release goes
  forward again;
- a runtime login with CREATEROLE, BYPASSRLS, CREATE on `public`, membership of the owner,
  superuser, ownership of the database or ownership of a table in `public` is refused by the start
  and by the release, and the refused release logs no run;
- on an older database, a superuser runtime login stops the release before the safety backup and
  the migrations, with the database unchanged;
- a backup made before the logins were separated (schema 36, no rights for the runtime login),
  restored from the Database Backup screen of an API serving with only the runtime and maintenance
  connections, is upgraded, the runtime login is granted again, readiness turns green, the restore
  is in the audit trail and the runtime login's scoped reads and writes and denied operations are
  as before;
- with separate logins, through the real CLI on a fresh and on an older database, the release
  refuses with the database, the safety backups and the release log unchanged when `DATABASE_URL`
  is the owner and a maintenance connection is set without `MIGRATION_DATABASE_URL`, when the
  release would run as the runtime login, when it would run as a login that does not own the
  database, and when `DATABASE_URL` is not a connection string; the documented release as the owner
  and serving with the runtime and maintenance connections then work
  (`TestRolesSplitModeReleaseIdentity`);
- one login for everything still releases and serves.

The regression harness also serves this build with separate logins (`candidate-roles-clean` and
`candidate-roles-upgrade` in `scripts/regression/run.sh`).

## Future owner actions (not done in B02)

These need the server owner and are not applied by B02. INFRA-01 prepares steps 1 to 4 for the
production server (`deploy/production`, [PRODUCTION.md](PRODUCTION.md)); they still run only after the
owner approves.


1. Choose the three login names and passwords, and keep the passwords outside the repository.
2. Run `deploy/db-roles.sql` on the production database as a superuser.
3. Change the Docker setup so the API container gets `DATABASE_URL` (runtime),
   `MIGRATION_DATABASE_URL` (owner) and `MAINTENANCE_DATABASE_URL` (maintenance). The current
   `deploy/docker-compose.yml` still gives one login for everything and is left unchanged.
4. Run `docker compose run --rm api -release`, then start the API and check its log says it serves
   with the runtime login.
5. Take a backup from the Database Backup screen and restore it on a copy, to confirm the
   maintenance login works on that server.
