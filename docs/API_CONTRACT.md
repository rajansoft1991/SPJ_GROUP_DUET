# API contract, version 1 (F13)

The machine-readable contract is [backend/internal/apicontract/contract.json](../backend/internal/apicontract/contract.json).
This page explains it; when the two differ, the JSON file is right because the tests read it.

## What is covered in B03

| Endpoint | Method and path | Access | Scope | Writes |
|---|---|---|---|---|
| `me` | `GET /api/v1/me` | session | none | none |
| `me.preferences.put` | `PUT /api/v1/me/preferences` | session | none | `users` (own row) |
| `company.me.permissions` | `GET /api/v1/c/{companyID}/me/permissions` | mfa-ready | company | none |

For each endpoint the contract gives the request and response fields with type, nullability and
allowed values, every status and error code, the permission rule, the scope, the tables a
successful call may change, pagination (none) and the compatibility note. The other 368
registered routes are listed in [API_ROUTES.md](API_ROUTES.md), generated from the router.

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
- Unknown request fields are refused (400 `bad_request`). Unsafe methods need the
  `X-Requested-With` header (403 `csrf`). Errors are `{"error":{"code","message","fields"?,"details"?}}`.
- A selection, menu or `X-Branch-ID` header never widens rights.

## Checks (all run in CI)

| Check | Where | What fails it |
|---|---|---|
| Server contract on PostgreSQL 17 | `backend/cmd/api` `TestFoundationContract` | an answer not in the contract, a body field missing, extra or of the wrong type, a declared status or code never reached, a table changed that the endpoint does not declare (any change on a refusal) |
| Client types | `backend/cmd/api` `TestClientTypesMatchContract` | a frontend type reading a field the contract lacks, expecting non-null or always-present where the contract allows null or absence, or missing an enum value; a request type sending a value the contract refuses |
| Route inventory | `backend/cmd/api` `TestRouteInventory` | a contract endpoint not registered or with other access or scope; a frontend call to a path no route serves; an unclassified middleware; API_ROUTES.md out of date |
| No breaking change | `backend/internal/apicontract` `TestNoBreakingChange` | any change in the list above against the copy of contract.json on `main` (skipped with a note while main has no copy, until B03 merges) |
| Checker self-tests | `backend/internal/apicontract` | the validator, breaking-change rules, TypeScript reader or route matcher stop catching their synthetic cases |

The server test covers, per endpoint: allowed; not signed in (401 `unauthenticated`); not a
token (401 `token_expired`); revoked session (401 `session_ended`); forbidden (403 `no_access`,
`password_change_required`, `mfa_setup_required`, `csrf`); wrong scope (another group's company,
another branch of the company, another group's branch, 403 `no_access` or `no_branch_access`;
a company id that is not a UUID, 404); invalid input (400). It uses synthetic users and
companies only.

## Remaining scoped routes

Module routes under `/c/{companyID}` keep their current behaviour and are inventoried, not
contracted, in B03. Each module's contract belongs to the batch that changes the module, added
to contract.json under the same rules.
