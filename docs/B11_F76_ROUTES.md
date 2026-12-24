# F76 · API route recount

Baseline in `docs/NEXT_BATCHES.md`: 374 routes, 21 detailed contracts, 86 unresolved frontend call sites.

Current generated inventory (`docs/API_ROUTES.md`, `TestRouteInventory`):

- 471 routes under `/api/v1`
- 21 in the contract
- 102 frontend call sites whose module could not be worked out

F57 added `/g/{groupID}/masters` and `GET /c/{companyID}/masters/session`. Main then added product units, codes, attributes and approval (PM-03 to PM-06) on the company and group product routes. F61 added query parameters only. F62 added no route. The financial-year master added `GET /c/{companyID}/finance/years` and `POST /c/{companyID}/finance/years/start`.
