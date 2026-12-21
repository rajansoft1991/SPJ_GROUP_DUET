# API contract, version 1 (F13)

The machine-readable contract is [backend/internal/apicontract/contract.json](../backend/internal/apicontract/contract.json).
This page explains it; when the two differ, the JSON file is right because the tests read it.

## What is covered in B03

Every foundation route is in the contract: the 21 routes outside the company modules (identity,
company context, permissions, health, sign-in, passwords, two-step sign-in and sessions). It was
closed in two substeps: substep 1 (`me`, `me.preferences.put`, `company.me.permissions`) and
substep 2 (the other 18).

| Endpoint | Method and path | Access | Writes on success |
|---|---|---|---|
| `me` | `GET /api/v1/me` | session | none |
| `me.preferences.put` | `PUT /api/v1/me/preferences` | session | `users` (own row) |
| `company.me.permissions` | `GET /api/v1/c/{companyID}/me/permissions` | mfa-ready, company scope | none |
| `health.live` | `GET /api/v1/health/live` | public, never gated | none |
| `health.ready` | `GET /api/v1/health/ready` | public, never gated | none |
| `health` | `GET /api/v1/health` | public, never gated | none |
| `auth.login` | `POST /api/v1/auth/login` | public | `sessions`, `users`, `mfa_challenges`, `audit_log` |
| `auth.refresh` | `POST /api/v1/auth/refresh` | public (refresh cookie) | `sessions` |
| `auth.logout` | `POST /api/v1/auth/logout` | public (refresh cookie) | `sessions`, `audit_log` |
| `auth.forgot-password` | `POST /api/v1/auth/forgot-password` | public | `password_reset_tokens`, `audit_log` |
| `auth.reset-password.verify` | `POST /api/v1/auth/reset-password/verify` | public (token) | none |
| `auth.reset-password` | `POST /api/v1/auth/reset-password` | public (token) | `users`, `password_history`, `password_reset_tokens`, `sessions`, `audit_log` |
| `auth.mfa.verify` | `POST /api/v1/auth/mfa/verify` | public (challenge) | `sessions`, `users`, `mfa_challenges`, `mfa_recovery_codes`, `audit_log` |
| `auth.change-password` | `POST /api/v1/auth/change-password` | session | `users`, `password_history`, `password_reset_tokens`, `sessions`, `audit_log` |
| `me.mfa` | `GET /api/v1/me/mfa` | password-current | none |
| `me.mfa.setup` | `POST /api/v1/me/mfa/setup` | password-current | `users` |
| `me.mfa.enable` | `POST /api/v1/me/mfa/enable` | password-current | `users`, `mfa_recovery_codes`, `sessions`, `audit_log` |
| `me.mfa.disable` | `POST /api/v1/me/mfa/disable` | password-current | `users`, `mfa_recovery_codes`, `mfa_challenges`, `audit_log` |
| `me.mfa.recovery-codes` | `POST /api/v1/me/mfa/recovery-codes` | password-current | `users`, `mfa_recovery_codes`, `audit_log` |
| `me.sessions` | `GET /api/v1/me/sessions` | mfa-ready | none |
| `me.sessions.delete` | `DELETE /api/v1/me/sessions/{sessionID}` | mfa-ready | `sessions`, `audit_log` |

Three refusals are allowed to write, and the contract lists them on the answer itself: a wrong
password or unknown email at sign-in (401, counted on `users` and audited), a wrong two-step code
at sign-in (401, counted on the challenge and the account, audited) and a wrong password in the
two-step settings (422, audited). Every other refusal changes nothing.

For each endpoint the contract gives the request and response fields with type, nullability and
allowed values, every status and error code, the permission rule, the scope, the tables a call
may change, pagination (none) and the compatibility note. The other 350 registered routes are
the company modules under `/c/{companyID}`, listed in [API_ROUTES.md](API_ROUTES.md), generated
from the router.

Every route except the three health routes waits behind the restore guard and the readiness
gate, so each gated endpoint also declares 503 `not_ready` (with `error.reasons`) and 503
`restoring`.

## Department metadata (gap, recorded)

SPJ_GROUP_DUET has no departments today; HR employees carry only a free-text department. No
identity, context or permissions answer has a department field, and v1 promises none.
Departments belong to B04 (F18 onwards). The minimum B03 contract is: B04 may add department
data only as new additive or optional fields, which v1 clients ignore. Nothing about
departments is built or promised in B03.

## Compatibility rules for v1

- Allowed in v1: a new endpoint, a new optional request field, a new response field (added to
  the contract in the same change), a new error code.
- Not allowed in v1 (needs `/api/v2` and a new contract): removing or moving an endpoint,
  stricter access, removing a status or error code, removing or retyping a response field,
  making a response field nullable or optional, a new enum value in a response, a new required
  request field, removing an allowed request value.
- The comparison follows use, not names. For each endpoint the old request schema is compared
  with the new request schema, and the old schema of each response status with the new schema of
  the same status, through nested schemas, arrays and maps, so pointing an endpoint at another
  existing schema is compared too. Responses may not lose or loosen a field. Requests must still
  take every body old callers sent: no request field removed (unknown fields are refused), no
  narrower type, no nullable or optional field becoming non-null or required, no value
  restriction added or tightened. A schema used both ways (such as `Preferences`) gets both
  rules. A narrower response value or type, a wider request type, a request field made optional
  or nullable, and a new optional request field are compatible.
- Unknown request fields are refused (400 `bad_request`). Unsafe methods need the
  `X-Requested-With` header (403 `csrf`). Errors are
  `{"error":{"code","message","fields"?,"details"?,"reasons"?}}`; `reasons` comes only with 503
  `not_ready`.
- A selection, menu or `X-Branch-ID` header never widens rights.

## Checks (all run in CI)

| Check | Where | What fails it |
|---|---|---|
| Server contract on PostgreSQL 17 | `backend/cmd/api` `TestFoundationContract` | an answer not in the contract, a body field missing, extra or of the wrong type, a body on a no-body answer, a declared status or code never reached, a table changed that the endpoint or answer does not declare |
| Codes reached elsewhere | `backend/cmd/api` `TestCoveredByTestsExist`, `backend/internal/backup` `TestGuardAnswers` | a `coveredBy` entry naming a test that does not exist; the restore guard no longer answering 503 `restoring` or `not_ready` with the Error body |
| Client types | `backend/cmd/api` `TestClientTypesMatchContract` | a frontend type reading a field the contract lacks, expecting non-null or always-present where the contract allows null or absence, or missing an enum value; a request type sending a value the contract refuses |
| Route inventory | `backend/cmd/api` `TestRouteInventory` | a contract endpoint not registered or with other access or scope; a frontend call to a path no route serves; an unclassified middleware; API_ROUTES.md out of date |
| No breaking change | `backend/internal/apicontract` `TestNoBreakingChange` | any change in the list above against the copy of contract.json on `main`; while main has no copy, it runs against the PR's own contract and the rules are proven by the next row |
| Breaking-change rules on the real contract | `backend/internal/apicontract` `TestBreakingOnCurrentContract` | one change at a time to the current v1 contract, named schemas kept: `auth.login` 200 pointed at `Preferences`, its request at `EmailRequest`, `LoginRequest.email` retyped or narrowed to one value, `LoginRequest.password` removed or made required, `Preferences.theme` narrowed (also a request body) not reported; or a compatible change (new optional field, response-only enum narrowed, same shape under a new name) reported. Runs on every PR without main |
| Checker self-tests | `backend/internal/apicontract` | the validator, breaking-change rules, TypeScript reader or route matcher stop catching their synthetic cases |

The server test covers, per endpoint: allowed; not signed in (401 `unauthenticated`); not a
token (401 `token_expired`); revoked session (401 `session_ended`); forbidden (403 `no_access`,
`password_change_required`, `mfa_setup_required`, `csrf`); wrong scope (another group's company,
another branch of the company, another group's branch, 403 `no_access` or `no_branch_access`;
a company id that is not a UUID, 404; another user's session, 404); invalid input (400). For
sign-in, passwords and two-step sign-in it walks the real flows: wrong and locked sign-in, two
devices, refresh, ending the other device, setup and enable with a computed TOTP code, recovery
codes (a used one is refused), the second sign-in step, lock during the step, turning two-step
off (refused while required), changing and resetting the password (weak and reused refused, the
link used up after), and every rate limit (429). It uses synthetic users and companies only.

How each answer is produced:

- On the real router and a real PostgreSQL database: every endpoint's answers, and 503 for every
  gated endpoint and `/health` `db_down` from the same router built on a database it cannot reach.
- With the real readiness handlers and simulated probes: the other `/health` and `/health/ready`
  reasons (`schema_missing`, `release_pending`, `backfill_pending`, `schema_newer`,
  `schema_unreadable`, `restoring`, `restore_incomplete`). The database tests in
  `internal/readiness` reach these on real databases.
- In a unit test of the restore guard (`TestGuardAnswers`): 503 `restoring` from a business
  route, which only appears while an in-app restore runs. The contract names this test for that
  one code (`coveredBy`).

Pre-existing finding, not changed in B03: the router's `RealIP` middleware takes the client
address from `X-Forwarded-For`, `X-Real-IP` or `True-Client-IP`, and the sign-in, reset and
two-step rate limits count per address. Without a proxy that sets these headers, a client can
choose its own address and spread attempts; the per-email sign-in limit and account lockout still
apply. This belongs to the security batch (B05).

## Remaining scoped routes

Module routes under `/c/{companyID}` keep their current behaviour and are inventoried, not
contracted, in B03. Each module's contract belongs to the batch that changes the module, added
to contract.json under the same rules.

## Sales invoice and purchase bill CSV import commits

`POST /c/{companyID}/sales/invoices/import` and `POST /c/{companyID}/purchase/bills/import`
with `commit: true` require exactly one `Idempotency-Key` header. The value is a non-zero UUID.
A missing, blank, malformed, zero or repeated header is refused with 422 and saves nothing.
The server does not invent a key. Preview and validation (`commit` false or omitted) stay
key-free. The business Reference column stays optional. There is no manual key field and no
new CSV column.

The screen creates the key for one intended import and reuses it for a double click, a
concurrent retry, a lost response and a reopened unfinished import of the same file. A
confirmed success releases the key, so the next deliberate import gets a new one. The same
key with the same authorized operation and body returns the first outcome. The same key with
a changed body or the other import is refused with 409 and creates no document.

An older client that commits without the header must be changed to send one. Customer,
supplier and bank statement imports are unchanged by this rule.
