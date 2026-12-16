# SPJ_GROUP_DUET · Environments and secrets (F06)

Four profiles, chosen by `APP_ENV`. Each has its own database, settings and secrets; nothing is shared between them.
Any other `APP_ENV` value stops the API. No secret values appear here; examples use dummy material only.

## Profiles

| Profile | Runs where | Database | Demo seed | Cookies and address | Mail | Owner |
|---|---|---|---|---|---|---|
| `development` | Rajan's PC | own cluster on 5433, `spj_group_duet` | allowed (`SEED_DEMO=true`) | http on localhost | written to the log | Rajan |
| `test` | CI or a throwaway machine | throwaway, made per run | refused | http on localhost | off unless set | Rajan |
| `staging` | a server, before production | its own, never a copy of production without Rajan's approval | refused | `COOKIE_SECURE=true`, public https `APP_BASE_URL` | real sender only | Rajan |
| `production` | the live server (`deploy/`) | its own | refused | `COOKIE_SECURE=true`, public https `APP_BASE_URL` | real sender only | Rajan |

CI today runs its jobs with `APP_ENV=development` on a throwaway database; that is unchanged.

## What staging and production refuse

The API stops at start-up, naming each setting but never its value, when any of these holds:

- `DATABASE_URL` empty; `JWT_SECRET` shorter than 32 characters; `MFA_ENCRYPTION_KEY` missing or not 32 bytes.
- `SEED_DEMO=true` (also refused in `test`).
- `COOKIE_SECURE` not `true`, or `APP_BASE_URL` not a public https address (localhost, `.local` and plain http refused).
- `JWT_SECRET` or `MFA_ENCRYPTION_KEY` that looks typed or repeated (fewer than 8 different characters, such as
  `CHANGE_ME` or `xxxx…`), or both set to the same value.
- Mail switched on (`SMTP_HOST` set) with the built-in `.local` sender in `MAIL_FROM`.

## Secret inventory

All are owned by Rajan and live only in `backend\.env` on the PC or `deploy/.env` on a server, never in the
repository. `dev-db.ps1 init` makes random development values; `openssl rand -hex 32` makes server values.

| Secret | Protects | Rotation | If lost |
|---|---|---|---|
| `POSTGRES_PASSWORD` / password in `DATABASE_URL` | The database | Change the role's password in PostgreSQL, update `.env`, restart the API and backup service | Reset it as the database superuser; no data lost |
| `JWT_SECRET` | Sign-in tokens | Replace and restart: every old token is refused, so everyone signs in again | Make a new one; same effect as rotation |
| `MFA_ENCRYPTION_KEY` | Two-step sign-in secrets in the database | Not by replacement: secrets sealed with the old key do not open with a new one. A rotation needs a re-encryption tool or every user setting up two-step sign-in again | Users with two-step sign-in cannot finish signing in until it is reset for them. Keep a copy offline and restore it with any backup |
| `SMTP_PASSWORD` | The mail account | Change it at the mail provider, then in `.env` | Change it at the provider |
| `EINVOICE_<CODE>_*`, `EWAYBILL_<CODE>_*` | GSP portal access | Through the GSP, then in `.env` | Through the GSP |
| Caddy's certificate keys (`caddy-data` volume) | HTTPS | Caddy renews them by itself | Caddy gets new ones on start |

Recovery needs, together: a database backup, the same `MFA_ENCRYPTION_KEY`, and a new or the same value for every
other secret. Backups hold business and personal data, so they are kept as carefully as the secrets.

## Proof (B01, 2026-12-16)

Synthetic only: dummy keys, throwaway PostgreSQL 16 databases in a disposable container, local ports.

| Check | Result |
|---|---|
| Unit tests in `backend/internal/config` | Every profile loads with valid synthetic settings; `APP_ENV=prod` refused; staging and production each refuse the 12 unsafe cases above without showing a secret; development and test keep local defaults; test refuses the seed |
| Rotation tests in `backend/internal/auth` with dummy keys | A token signed with the old `JWT_SECRET` is refused after rotation and a new one works; a two-step secret sealed with one `MFA_ENCRYPTION_KEY` does not open with another |
| API started as staging with development settings | Stopped, exit 1, listing the demo seed, cookies, address and both placeholder keys |
| API started as production with nothing set | Stopped, exit 1, listing the database, both keys, cookies and address |
| Development and staging side by side | Each on its own port and database answered health `ok`; a synthetic company made in development appeared only there (1 against 0); both stopped cleanly |
