# F28 · Browser, API and network boundaries · PENDING

**Status:** PENDING. F28 has no PASS and no FAIL. Correction through PR #116 adds no staging claim. CSP, proxy request-IP evidence and cached sign-in responses stay open until an approved HTTPS staging run. App logout stays with Duet. The production observation of 24 December 2026 below is not F28 proof and does not close F28. Closing F28 still needs an owner-approved HTTPS staging run with synthetic data only, the checklist below, an independent review, and Rajan's written decision. The [deferral](CONTINUITY.md#f28-staging-deferral) wording stays as it is.

## Why

F28 must test the deployed topology (browser → HTTPS edge → web app → API) in an approved staging environment
(FOUNDATION_GUIDE F28; Rajan, 2026-12-17 19:45Z: "F28 requires actual approved staging evidence").
A production server now runs at `https://app.spjlive.com` (Rajan, 24 December 2026). No approved staging server exists.
Production cannot stand in for staging, because synthetic-only data is not confirmed there and F28 requires staging
proof. Local runs have no Caddy, no HTTPS and no real ingress, so they cannot stand in for staging evidence either. No
part of F28 is claimed from production or from local runs.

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

## Production observation, 24 December 2026 (not F28 proof)

This is an observation of the production server, not staging proof, and it does not close F28. Rajan named the server
`https://app.spjlive.com` (Caddy, HTTPS), ran each command and browser check himself from his own computer and pasted the
output. The reviewer (Claude Duet) did not sign in and read no business data. Its limits:

- It ran on the production server, not on an approved staging server.
- Synthetic-only data was not confirmed, so no check wrote data.
- SameSite was taken from code, not read from the live cookies.
- Proxy-header handling was compared with the Caddyfile, not seen at run time.
- Mixed content was not recorded.

| Check | Evidence | What was seen |
|---|---|---|
| HTTPS and HSTS | `http://` answers 308 to `https://`; `Strict-Transport-Security: max-age=31536000; includeSubDomains` on pages and API | As expected |
| Response headers | `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy`, `Permissions-Policy` on pages and API | As expected; CSP missing (observation 1) |
| Cache | Signed-out `/api/v1/me` and signed-in dashboard API: `Cache-Control: no-store` | As expected |
| Bad requests | Signed-out `/api/v1/me` 401; POST to `/api/v1/auth/logout` with a foreign `Origin` and no `X-Requested-With`: 403 | As expected |
| Trusted ingress | Ports 8080 and 3000 give no answer from outside; 5432 times out | As expected |
| Proxy headers | Deployed headers match `deploy/production/Caddyfile`, which removes `True-Client-IP` and sets `X-Real-IP`. The API request log has no client IP, so this was not seen at run time | Matches config; not seen at run time (observation 3) |
| Cookies | Logout response: `access_token` and `refresh_token` `HttpOnly; Secure`, `spj_auth` `Secure`. SameSite (Strict, Strict, Lax) is fixed in `internal/auth/handlers.go`, not read at run time | As expected; SameSite from code |
| After logout | An access token from before logout answers 401 afterwards; Back shows the sign-in page | As expected |

Findings (all five stay open; none is fixed in this record):

1. **Medium.** No `Content-Security-Policy` on web pages. Add one in Caddy or `next.config.ts` (infra, Cursor).
2. Low. Logout revokes the session only through the refresh cookie; also revoke the session named in the access token.
3. Low. The API request log has no client IP, so proxy-header handling cannot be checked at run time.
4. Low. `Server: Caddy` on the HTTP redirect and `Via: 1.1 Caddy` on HTTPS responses.
5. Low. The prerendered sign-in page has `Cache-Control: s-maxage=31536000`; a shared cache could keep an old page after a release.
