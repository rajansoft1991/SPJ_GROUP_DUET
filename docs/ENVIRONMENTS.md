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

On a PC a missing `APP_ENV` still means `development`. On a server it cannot: the API image
(`backend/Dockerfile`) and `deploy/docker-compose.yml` set `REQUIRE_SERVER_PROFILE=true`, and then the API stops
unless `APP_ENV` is exactly `staging` or `production`. Compose also stops before starting anything when `APP_ENV`
is missing from `deploy/.env`.

## What the API refuses at start-up

These checks run before the API touches the database or its port, and name each setting but never a secret value.

In every profile:

- `ACCESS_TOKEN_TTL`, `REFRESH_TOKEN_TTL` or `SESSION_IDLE_TIMEOUT` that is not a duration, or is zero or negative.
- Mail switched on (`SMTP_HOST` set) with `SMTP_PORT` that is not a whole number from 1 to 65535, or a `MAIL_FROM`
  that is not a sender address such as `SPJ Group <erp@example.com>`.
- `APP_ENV` that is not one of the four profiles, and, with `REQUIRE_SERVER_PROFILE=true`, one that is not
  `staging` or `production` (missing and empty included).

In staging and production also:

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
| `JWT_SECRET` | Access tokens (15 minutes by default) | Replace and restart. Access tokens signed with the old key are refused, but a device whose session was not revoked gets a new one with its refresh token, so nobody is signed out. To sign people out, revoke their sessions as well (below) | Make a new one; same effect as rotation |
| `MFA_ENCRYPTION_KEY` | Two-step sign-in secrets in the database | Not by replacement: secrets sealed with the old key do not open with a new one. A rotation needs a re-encryption tool or every user setting up two-step sign-in again | Users with two-step sign-in cannot finish signing in until it is reset for them. Keep a copy offline and restore it with any backup |
| `SMTP_PASSWORD` | The mail account | Change it at the mail provider, then in `.env` | Change it at the provider |
| `EINVOICE_<CODE>_*`, `EWAYBILL_<CODE>_*` | GSP portal access | Through the GSP, then in `.env` | Through the GSP |
| Caddy's certificate keys (`caddy-data` volume) | HTTPS | Caddy renews them by itself | Caddy gets new ones on start |

## Routine key rotation and session revocation

They are two different steps, and the API keeps them separate.

- **Routine rotation of `JWT_SECRET`** replaces the key that signs access tokens. Refresh tokens are not signed
  with it: they are random values kept in the `sessions` table only as hashes. So after the API restarts with a new
  key, an old access token is refused (`token_expired`), the browser refreshes, and the same session continues
  with an access token signed by the new key. Use it when the key may have been seen or on a schedule.
- **Session revocation** ends sessions. A revoked session's refresh token and its access token are both refused
  on the next request (`session_ended`), whatever the key. The app revokes sessions on sign-out, on *Sign out* for
  one device under My account, for all of a user's devices on a password reset or when two-step sign-in is reset,
  for the other devices on a password change or two-step setup, and for every device when an administrator
  disables the user. There is no control to sign out every user at once; that is not added here.

How to verify each, with synthetic material on a throwaway database (`TEST_DATABASE_URL`):

```powershell
cd backend
go test -count=1 -run 'TestJWTSecretRotationKeepsUnrevokedSessions|TestRotatingJWTSecretRefusesOldTokens' -v ./internal/auth
```

It signs in a synthetic user with one key, switches to another, and checks that the old access token is refused
(401), the same session's refresh token gives a new access token that is accepted (200), and that after the
session is revoked both its access token and its refresh token are refused. On a running server, the same shows as
a signed-in browser carrying on after a key change, and a device removed under My account being signed out.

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

### Correction round 1

The table above is the original B01 run, kept as history; its rotation row checked access tokens only. Same
synthetic rules; the database test used a throwaway PostgreSQL 16 database in the container, and CI runs it on
PostgreSQL 17.

| Check | Result |
|---|---|
| `TestJWTSecretRotationKeepsUnrevokedSessions` (database) | old access token 401 after rotation; the unrevoked session's refresh token gave a new access token, accepted with 200; after *Sign out* for that device, access token 401 and refresh refused |
| Unit tests in `backend/internal/config` | staging and production each refuse 21 unsafe cases (the 12 above, zero, negative and unreadable token lifetimes, a mail port that is not a number, 0 or above 65535, a sender that is not an address) without showing a secret; with valid mail settings every profile loads; with `REQUIRE_SERVER_PROFILE=true` a missing, empty, blank, `development` or `test` `APP_ENV` is refused and `staging` and `production` load; on a PC a missing `APP_ENV` is still `development` |
| `cmd/api` start-up tests, real API binary, `DATABASE_URL` pointing at a listener that counts connections | a server without `APP_ENV`, production with development settings and a bad mail port, staging with zero and negative token lifetimes, and development with a bad sender each stopped with exit 1, the setting named, no secret shown and 0 connections; with valid settings the same listener was contacted (control) |
| `docker compose config` on `deploy/` with dummy settings | without `APP_ENV` it stopped: "required variable APP_ENV is missing a value"; with `APP_ENV=staging` the API service got `APP_ENV: staging` and `REQUIRE_SERVER_PROFILE: "true"`. No image was built or started |
| CI | runs `TestPreflightRealDatabase` and the rotation test on a throwaway PostgreSQL 17 database and fails if either is skipped |
