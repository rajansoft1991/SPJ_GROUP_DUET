# SPJ_GROUP_DUET · Technical baseline (F04)

Recorded for B01 step F04 from the repository at `batch/b01-foundation` (main `b1378c6` plus B01 docs). It describes
what the code and setup files say today. It is not a deployment and holds no secret values. Owner targets are marked as
waiting until Rajan gives them.

## Information and environment owners

| Area | Owner | Notes |
|---|---|---|
| Business data, users, roles and approvals | Rajan | Only owner today. |
| Repository, CI and merges | Rajan | One GitHub identity, `rajansoft1991`, used by Rajan and by every agent (see F02). |
| Development environment (Rajan's Windows PC) | Rajan | Local cluster on port 5433 via `scripts/dev-db.ps1`. |
| CI environment (GitHub Actions) | Rajan | Throwaway PostgreSQL service per run. |
| Test, staging and production servers | Rajan | None exist yet; Rajan's instruction is to work locally for now. |
| Server secrets (database password, sign-in signing key, two-step key, mail, GSP) | Rajan | Kept in `deploy/.env` on the server, never in the repository. |

## Runtime versions

| Part | Version in the repository | Where it is set |
|---|---|---|
| Go (API) | 1.27.4; build image `golang:1.27-alpine` | `backend/go.mod`, `backend/Dockerfile` |
| API runtime image | `alpine:3.22` with `postgresql17-client` | `backend/Dockerfile` |
| Node (web) | 22 (CI and `node:22-alpine` images); README asks for 22+ | `.github/workflows`, `frontend/Dockerfile` |
| Next.js / React | 16.5.1 / 19.3.1 | `frontend/package.json` |
| PostgreSQL | 17 (local, CI `postgres:17`, server `postgres:17-alpine`) | README, workflow, `deploy/docker-compose.yml` |
| HTTPS proxy | Caddy 2 (`caddy:2-alpine`) | `deploy/docker-compose.yml` |
| Main Go libraries | chi 5.5.0, golang-jwt 5.4.0, pgx 5.13.0, goose 3.30.2, x/crypto 0.61.0, uuid 1.6.0 | `backend/go.mod` |
| Database migrations | 40 goose migrations, applied by the API at start | `backend/internal/db/migrations` |

## Trust boundaries

1. **Browser to edge.** On a server, the browser talks HTTPS to Caddy, which sets HSTS and forwards `/api/*` to the API
   and everything else to the web app. Locally there is no Caddy: the browser talks plain HTTP to the Next dev server,
   which forwards `/api/*` to the API.
2. **Web app to API.** The web app holds no business data; it forwards `/api/*` to `API_URL`. On the server the API is
   reached directly by Caddy, so it sees the real client address for sign-in limits and the audit log.
3. **API.** Sign-in with passwords and JWT access and refresh tokens in cookies (`COOKIE_SECURE=true` on the server);
   optional two-step sign-in with secrets encrypted by `MFA_ENCRYPTION_KEY`; permission checks in `internal/authz`;
   operational scope rule switchable by `OPERATIONAL_SCOPE`. Health at `/api/v1/health`.
4. **API to database.** One connection string. Locally it signs in as the cluster superuser `postgres`; on the server as
   `spj`, which the official image creates as a superuser. No separate least-privilege role yet (B02 F10).
5. **Files.** Database backups: the daily `backup` service writes `pg_dump` files to `deploy/backups`, kept
   `BACKUP_KEEP_DAYS` days (default 14) on the same server; super admins can list, download and restore them on the
   Database Backup screen. PDFs are generated in memory and CSV imports are read from uploads; neither is stored as a file.
6. **Background work.** Emails are sent asynchronously inside the API process. The Database Backup screen runs
   `pg_dump`, `pg_restore` and `psql` as child processes of the API. The daily backup is the separate `backup`
   container. No worker service or queue; `REDIS_URL` is read but unused.
7. **Outbound.** SMTP for mail (off when `SMTP_HOST` is empty; written to the log in development). E-invoice and e-way
   bill: Sandbox works inside the app; Live needs a GSP connection that is not built yet.
8. **Diagnostics.** Text logs to stdout (`slog`, info level); container health checks on the API and web. No metrics,
   tracing or log shipping.

## Data classes

| Class | Examples | Where |
|---|---|---|
| Sign-in secrets | Password hashes, two-step secrets (encrypted), refresh tokens | Database |
| Server secrets | Database password, `JWT_SECRET`, `MFA_ENCRYPTION_KEY`, SMTP and GSP secrets | `deploy/.env` / local `backend\.env` only |
| Personal data | Employee names, dates of birth, payroll and contact details; customer and supplier contacts | Database, backups |
| Financial and tax records | Invoices, bills, ledgers, GSTINs, e-invoice IRNs | Database, backups, PDFs |
| Configuration and masters | Group, categories, types, companies, branches, units | Database |
| Audit trail | Audit log, Recycle Bin | Database |

Backups hold every class above except the server secrets, and are useless for two-step sign-in without the same
`MFA_ENCRYPTION_KEY`.

## Current permissions

- GitHub: one identity with full rights; no branch protection or rulesets (F02, PENDING with accepted risk).
- Database: the API runs as a superuser in every environment.
- Application: roles give what; company and branch scope give where (decisions G1–G7 in `docs/ARCHITECTURE.md`).
- Server: containers run as user 10001 for the API and web; Caddy and PostgreSQL use their images' defaults.

## Owner targets

| Item | Value | Source |
|---|---|---|
| Intended deployment size | Waiting for Rajan | |
| Expected device mix | Waiting for Rajan | |
| Recovery time objective (RTO) | Waiting for Rajan | |
| Acceptable data loss (RPO) | Waiting for Rajan. Today's setup gives up to about 24 hours (one daily backup) | `deploy/docker-compose.yml` |

## Unknowns

- Exact Go, Node and PostgreSQL patch versions on Rajan's PC.
- Server host, size and operating system; no server exists yet.
- Whether any backup leaves the server (off-site copy); the compose setup keeps them on the same disk.
- Which GSP will be used for Live e-invoicing.
