# F76 · API route recount

Baseline in `docs/NEXT_BATCHES.md`: 374 routes, 21 detailed contracts, 86 unresolved frontend call sites.

Current generated inventory (`docs/API_ROUTES.md`, `TestRouteInventory`) on this candidate, after merging main `adf31b9`:

- 499 routes under `/api/v1`
- 21 in the contract
- 0 frontend call sites whose module could not be worked out

Every registered method and path has an owner area in the inventory. Every frontend `call(path, method)` now resolves to a registered route: named hooks (`useAdminCall`, `useMastersCall`, `useMfgCall`, `usePOSCall`, `usePeopleCall("hr"|"payroll")`) and the shared wrappers (`useNotesCall`, `useOrdersCall`, `useReceiptsCall`) supply the module and path prefix. `TestRouteInventory` fails if an exact caller names no route.

F57 added `/g/{groupID}/masters` and `GET /c/{companyID}/masters/session`. Main then added product units, codes, attributes and approval (PM-03 to PM-06), parties (PARTY-01 to PARTY-06), G7-01 locations, LIST-01 dates, AGEING-01 and DAYBOOK-01. The financial-year master added `GET /c/{companyID}/finance/years` and `POST /c/{companyID}/finance/years/start`. G6b added `GET` and `PUT /c/{companyID}/finance/accounts/{accountID}/bank`. G6a added `GET` and `POST /c/{companyID}/finance/journals/{entryID}/allocations` and `POST /c/{companyID}/finance/allocations/{allocationID}/reverse`.

## F78 · contract coverage

Owner, 25 December 2026: choose the best targets and record them. Full 100% machine-readable contracts for all 499 routes are not built. The contract stays the 21 foundation endpoints in `backend/internal/apicontract/contract.json`. `TestClientTypesMatchContract` and `TestNoBreakingChange` still guard that contract. Module writes keep their existing handler tests. Coverage by area is the "In the contract" column in `docs/API_ROUTES.md`.
