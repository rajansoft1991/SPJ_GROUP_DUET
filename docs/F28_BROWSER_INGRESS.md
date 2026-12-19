# F28 · Browser, API and network boundaries · PENDING

**Status:** PENDING for development, unverified. See [the owner decision](CONTINUITY.md#f28-staging-deferral). F29 can proceed. Production is on hold until staging proof passes.

## Why

F28 must test the deployed topology (browser → HTTPS edge → web app → API) in an approved staging environment
(FOUNDATION_GUIDE F28; Rajan, 2026-12-17 19:45Z: "F28 requires actual approved staging evidence").
`docs/TECHNICAL_BASELINE.md` records that no test, staging or production server exists; Rajan's instruction is to work
locally. Local runs have no Caddy, no HTTPS and no real ingress, so they cannot stand in for staging evidence, and no
part of F28 is claimed from them.

## Smallest owner action

Rajan provides one approved staging server running this branch with `deploy/docker-compose.yml` (Caddy with HTTPS on a
staging hostname, `COOKIE_SECURE=true`, synthetic data only, its own secrets in `deploy/.env`), and names its URL.
Nothing else is needed to resume.

## Checks waiting for staging

| Check | What must be shown |
|---|---|
| Trusted ingress | Only Caddy reaches the API; direct API port closed; `X-Forwarded-*` from outside not trusted |
| HTTPS and HSTS | HTTP redirects to HTTPS; HSTS header set; no mixed content |
| Cookies | `Secure`, `HttpOnly`, `SameSite` on session cookies over the real hostname |
| Request origin | Cross-site writes refused (`RequireXHR` and origin checks) through the edge |
| Response headers and cache | Security headers present; `Cache-Control: no-store` on private API responses |
| Bad requests | Unauthorised or malformed requests leave no state change |
| After logout | No sensitive content served from browser cache or back button |

## What exists today (not evidence)

Security headers, `RequireXHR` and cookie settings exist in code and are covered by unit tests from earlier batches.
They are listed only so the staging run knows what to check; they are not F28 verification.
