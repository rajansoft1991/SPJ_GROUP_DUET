# F21 · Module decision path (G6, architecture only)

Status: designed and proved on the current code with synthetic data. It records how SPJ_GROUP_DUET decides today whether a user may use a page or call, and the gaps that later steps close. It adds no table, flag, module, menu page or permission, and changes no live setting. The six levels are unchanged. Enforcement work belongs to F22 (access model) and B05 (F24).

## The five decisions

Each decision has one owner and one place in the code. None of them can stand in for another.

| No. | Decision | What it answers | Who sets it | Where it lives |
|---|---|---|---|---|
| 1 | Module enablement | Is the module switched on or off for this company? | Group administrator (G6) | `company_modules` (the company's final switch), saved by `PUT /c/{company}/admin/company/modules`; a cleared switch falls back to decision 2. Administration cannot be switched off. |
| 2 | Business applicability | Does the module fit the company's lines of business? | Group administrator, in the business setup | `business_category_modules`, changed by `business_sub_category_modules` and `business_type_modules`, read through `business_type_enabled_modules` for the company's types (`company_business_types`). Together with decision 1 this is the view `company_enabled_modules`. |
| 3 | Allowed resources | Which pages and calls belong to the module? | Product catalogue (migrations) | `resources.module_id`, `resource_actions`. A resource of a module that is off has no action for anybody. |
| 4 | Visible navigation | What do the menus, search and new-entry links show? | Nobody: it is derived | `frontend/src/lib/navigation.ts` (`menuFor`, `searchEntries`) and `permissions.ts` (`can`, `moduleEnabled`), from the permission answer `GET /c/{company}/me/permissions`. The menu style and the selector view only arrange it; they never add a page. |
| 5 | User permission | May this user do this action here? | Administrators who hand out roles (G1) | `role_assignments` at group, company, branch, or category, sub-category or type path, with `role_permissions` and `user_permission_overrides`, computed by `internal/authz` (`effectiveSQL`, `superAdminSQL`) and checked on every call by `authz.Require` and the handlers' own scope checks. |

Department, designation, team and reporting line (F18–F20) are not on this path. They describe people; they never decide a module, a page or a permission.

## How the server applies them

1. `CompanyScope` loads the permission set for the user and company. It refuses a company the user has no grant in (`403 no_access`) and a working branch the user may not use (`403 no_branch_access`).
2. The permission set holds only actions whose resource's module is in `company_enabled_modules` for that company (decisions 1, 2 and 3 together). A module that is off therefore removes every action, however the role was written.
3. `authz.Require(resource, action)` refuses any call without that action company-wide or at the working branch (`403 forbidden`). Handlers apply their own record scope inside the transaction.
4. The screens read the same permission set. A menu, a search result or a selector view can only hide what the server would refuse; it can never make a refused call succeed.

## Views 04, 05 and 07 compared

| View | Context sent | Server answer for the same account | Menu and search |
|---|---|---|---|
| 05 Company (default) | company, no branch | rights company-wide, plus the branches where branch grants apply | every page the rights allow |
| 04 Line of business | company and type, no branch | exactly as view 05: the type choice labels the context and is sent with typed entries only | exactly as view 05 |
| 07 Branch | company and working branch | company-wide rights, plus rights at that branch; a branch the user may not use is refused | the same pages; new-entry links only where the user may create at that branch |

## Evidence

Server: `TestF21ModuleDecisionPath` (`backend/cmd/api/f21_decision_db_test.go`) serves the real API on a fresh disposable database. Group SYNM has Alpha Traders (ALP1, branches X and Y, type Goods trader, Inventory in its list) and Beta Services (BET1, branch Z, type Consulting, whose sub-category takes Inventory off). All users and data are synthetic.

| Request (GET inventory items) | Account and scope | Decisive step | Result |
|---|---|---|---|
| Alpha, no branch | store viewer at Alpha and Beta | all five pass | 200 |
| Beta, no branch | same store viewer | 2: Consulting leaves Inventory out | 403 forbidden |
| Alpha after the switch is set off | same | 1: company switch off | 403 forbidden; the permission answer drops Inventory |
| Beta after the switch is set on | same | 1: company switch on overrides 2 | 200 |
| Alpha and Beta after the switch is cleared | same | back to 2 | 200 and 403 |
| Alpha | sales viewer only | 5: no grant for the resource | 403 forbidden; Inventory stays on |
| Alpha, no branch, branch X, branch Y | store viewer at company Alpha | all pass in views 05, 04 and 07 | 200, 200, 200 |
| Alpha, branch X | store viewer at branch X | 5 at the working branch | 200 |
| Alpha, branch Y | same | 5: not allowed at Y | 403 no_branch_access |
| Alpha, no branch | same | lists its own branch only | 200 |
| Beta, branch Z | same | no grant in Beta | 403 no_access |
| Alpha, after the sales viewer is moved to Stores as Store keeper (free text and the F19 assignment) | sales viewer | department changes nothing | 403 forbidden, same permission answer as before |

Screens: `frontend/src/lib/f21-decision-path.test.ts` (12 tests) checks four synthetic accounts in both menu styles and views 05, 04 and 07 (branches X and Y). The pages are the same in every style and view, search offers nothing the menus do not, views 05 and 04 give the identical menu, view 07 changes only new-entry links, a new-entry link appears only where the same right allows it, and a module that is off removes its pages in every style and view. The MASTER-01 tests in `navigation.test.ts` and the selector tests in `components/shell/menu-switch.test.tsx` stay as they are.

## Gaps found (not changed in F21)

1. A role given at a category, sub-category or type path still opens the whole company (Step 00-A finding, decision G1). F22 plans the explicit model and its conversion; B05 (F24) enforces it.
2. Business applicability is per company: if any of a company's types uses a module, the module is on for all its branches. The branch's own type mapping (G2, G4) limits entries only where the operational scope rule is enforced (F23), not modules.
3. The permission set is cached per user for up to five minutes and is refreshed when an administrator changes roles, modules or a user's rights. Revocation timing across instances is F26.
4. F21 proves the path on one resource family (items). Every other read surface (details, dashboards, reports, exports, background jobs) is checked one family at a time in F24.
5. The menu style and the selector view are screen choices only; the server does not know them. That is intended: rights must not depend on them.
