# F76 · API route recount

Baseline in `docs/NEXT_BATCHES.md`: 374 routes, 21 detailed contracts, 86 unresolved frontend call sites.

Current generated inventory (`docs/API_ROUTES.md`, `TestRouteInventory`):

- 438 routes under `/api/v1`
- 21 in the contract
- 93 frontend call sites whose module could not be worked out

F57 added `/g/{groupID}/masters` (33 routes) and `GET /c/{companyID}/masters/session`. F61 added query parameters only.
