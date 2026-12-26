# API route inventory (F13)

Generated from the API's registered router by `TestRouteInventory` (`backend/cmd/api`), joined
with the frontend's API calls and the [contract](../backend/internal/apicontract/contract.json)
(see [API_CONTRACT.md](API_CONTRACT.md)). Regenerate with
`cd backend && go test ./cmd/api/ -run TestRouteInventory -update`.

"Access" and "Scope" come from the middlewares on each route. "Permission middleware" says
whether a permission check sits on the route itself; "in handler or none" routes check inside
the handler or are open to every signed-in user. "Frontend callers" are files whose API path
literal names the route (any method); paths built at run time may be missed, so "none found"
is a hint, not proof.

<!-- apicontract:routes:begin -->
859 routes are registered under /api/v1; 21 are in the contract. 0 frontend call sites name a path whose module could not be worked out and are not checked.

| Area | Routes | In the contract | With a frontend caller found |
|---|---|---|---|
| auth | 8 | 8 | 8 |
| c/admin | 65 | 0 | 60 |
| c/dashboard | 1 | 0 | 1 |
| c/finance | 55 | 0 | 54 |
| c/hr | 21 | 0 | 18 |
| c/inventory | 36 | 0 | 35 |
| c/manufacturing | 16 | 0 | 16 |
| c/masters | 250 | 0 | 217 |
| c/me | 1 | 1 | 1 |
| c/payroll | 15 | 0 | 15 |
| c/pos | 15 | 0 | 15 |
| c/purchase | 55 | 0 | 45 |
| c/recycle-bin | 2 | 0 | 2 |
| c/reports | 17 | 0 | 14 |
| c/sales | 68 | 0 | 56 |
| g | 221 | 0 | 61 |
| health | 3 | 3 | 1 |
| me | 10 | 9 | 10 |

| Method | Path | Access | Scope | Permission middleware | Contract | Frontend callers |
|---|---|---|---|---|---|---|
| POST | `/auth/change-password` | session | none | in handler or none | auth.change-password | components/account/change-password-form.tsx |
| POST | `/auth/forgot-password` | public | none | in handler or none | auth.forgot-password | app/(auth)/forgot-password/page.tsx |
| POST | `/auth/login` | public | none | in handler or none | auth.login | app/(auth)/login/login-form.tsx |
| POST | `/auth/logout` | public | none | in handler or none | auth.logout | lib/session.tsx |
| POST | `/auth/mfa/verify` | public | none | in handler or none | auth.mfa.verify | app/(auth)/login/login-form.tsx |
| POST | `/auth/refresh` | public | none | in handler or none | auth.refresh | lib/api.ts |
| POST | `/auth/reset-password` | public | none | in handler or none | auth.reset-password | app/(auth)/reset-password/reset-form.tsx |
| POST | `/auth/reset-password/verify` | public | none | in handler or none | auth.reset-password.verify | app/(auth)/reset-password/reset-form.tsx |
| GET | `/c/{companyID}/admin/audit` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, lib/admin.ts, lib/codes.ts, components/admin/audit.tsx |
| GET | `/c/{companyID}/admin/backups` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, lib/admin.ts, lib/codes.ts, components/admin/backups.tsx |
| POST | `/c/{companyID}/admin/backups` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, lib/admin.ts, lib/codes.ts, components/admin/backups.tsx |
| POST | `/c/{companyID}/admin/backups/upload` | mfa-ready | company | yes | not yet | components/admin/organisation.tsx, components/admin/backups.tsx, lib/backup.ts |
| DELETE | `/c/{companyID}/admin/backups/{name}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx, components/admin/organisation.tsx, components/admin/backups.tsx, lib/backup.ts |
| GET | `/c/{companyID}/admin/backups/{name}/download` | mfa-ready | company | yes | not yet | lib/backup.ts |
| POST | `/c/{companyID}/admin/backups/{name}/restore` | mfa-ready | company | yes | not yet | components/admin/backups.tsx |
| GET | `/c/{companyID}/admin/branches` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, lib/admin.ts, lib/codes.ts |
| POST | `/c/{companyID}/admin/branches` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, lib/admin.ts, lib/codes.ts |
| GET | `/c/{companyID}/admin/branches/code-available` | mfa-ready | company | yes | not yet | components/admin/organisation.tsx |
| PUT | `/c/{companyID}/admin/branches/{branchID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx, components/admin/organisation.tsx |
| PUT | `/c/{companyID}/admin/branches/{branchID}/billing` | mfa-ready | company | yes | not yet | none found |
| PUT | `/c/{companyID}/admin/branches/{branchID}/classification` | mfa-ready | company | yes | not yet | components/admin/head-office.tsx |
| GET | `/c/{companyID}/admin/catalogue` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, lib/admin.ts, lib/codes.ts |
| GET | `/c/{companyID}/admin/company` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, lib/admin.ts, lib/codes.ts, components/admin/organisation.tsx |
| PUT | `/c/{companyID}/admin/company` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, lib/admin.ts, lib/codes.ts, components/admin/organisation.tsx |
| PUT | `/c/{companyID}/admin/company/billing` | mfa-ready | company | yes | not yet | components/admin/organisation.tsx |
| PUT | `/c/{companyID}/admin/company/costing` | mfa-ready | company | yes | not yet | components/admin/organisation.tsx |
| PUT | `/c/{companyID}/admin/company/einvoice` | mfa-ready | company | yes | not yet | components/admin/organisation.tsx |
| PUT | `/c/{companyID}/admin/company/ewaybill` | mfa-ready | company | yes | not yet | components/admin/organisation.tsx |
| PUT | `/c/{companyID}/admin/company/modules` | mfa-ready | company | yes | not yet | components/admin/organisation.tsx |
| PUT | `/c/{companyID}/admin/company/negative-stock` | mfa-ready | company | yes | not yet | components/admin/organisation.tsx |
| GET | `/c/{companyID}/admin/grant-options` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, lib/admin.ts, lib/codes.ts |
| POST | `/c/{companyID}/admin/grants` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, lib/admin.ts, lib/codes.ts, components/admin/user-detail.tsx |
| DELETE | `/c/{companyID}/admin/grants/{grantID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx, components/admin/organisation.tsx, components/admin/user-detail.tsx |
| GET | `/c/{companyID}/admin/group` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, lib/admin.ts, lib/codes.ts, components/admin/group.tsx |
| PUT | `/c/{companyID}/admin/group` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, lib/admin.ts, lib/codes.ts, components/admin/group.tsx |
| GET | `/c/{companyID}/admin/group/code-available` | mfa-ready | company | yes | not yet | components/admin/organisation.tsx |
| POST | `/c/{companyID}/admin/group/companies` | mfa-ready | company | yes | not yet | components/admin/organisation.tsx, components/admin/group.tsx |
| GET | `/c/{companyID}/admin/group/companies/{targetID}/branches` | mfa-ready | company | yes | not yet | none found |
| POST | `/c/{companyID}/admin/group/companies/{targetID}/branches` | mfa-ready | company | yes | not yet | none found |
| GET | `/c/{companyID}/admin/group/companies/{targetID}/branches/code-available` | mfa-ready | company | yes | not yet | none found |
| PUT | `/c/{companyID}/admin/group/companies/{targetID}/branches/{branchID}` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| PUT | `/c/{companyID}/admin/group/companies/{targetID}/branches/{branchID}/classification` | mfa-ready | company | yes | not yet | none found |
| PUT | `/c/{companyID}/admin/group/companies/{targetID}/locations` | mfa-ready | company | yes | not yet | components/admin/group.tsx |
| PUT | `/c/{companyID}/admin/group/companies/{targetID}/status` | mfa-ready | company | yes | not yet | components/admin/group.tsx |
| PUT | `/c/{companyID}/admin/group/companies/{targetID}/types` | mfa-ready | company | yes | not yet | components/admin/group.tsx |
| GET | `/c/{companyID}/admin/group/head-offices` | mfa-ready | company | yes | not yet | components/admin/organisation.tsx |
| GET | `/c/{companyID}/admin/group/location-review` | mfa-ready | company | yes | not yet | components/admin/organisation.tsx |
| POST | `/c/{companyID}/admin/group/locations` | mfa-ready | company | yes | not yet | components/admin/organisation.tsx, components/admin/group.tsx |
| DELETE | `/c/{companyID}/admin/group/locations/{locationID}` | mfa-ready | company | yes | not yet | components/admin/head-office.tsx, components/admin/group.tsx |
| PUT | `/c/{companyID}/admin/group/locations/{locationID}` | mfa-ready | company | yes | not yet | components/admin/head-office.tsx, components/admin/group.tsx |
| PUT | `/c/{companyID}/admin/group/locations/{locationID}/companies` | mfa-ready | company | yes | not yet | components/admin/group.tsx |
| POST | `/c/{companyID}/admin/group/nodes` | mfa-ready | company | yes | not yet | components/admin/organisation.tsx, components/admin/group-nodes.tsx |
| DELETE | `/c/{companyID}/admin/group/nodes/{level}/{nodeID}` | mfa-ready | company | yes | not yet | components/admin/group-nodes.tsx |
| PUT | `/c/{companyID}/admin/group/nodes/{level}/{nodeID}` | mfa-ready | company | yes | not yet | components/admin/group-nodes.tsx |
| PUT | `/c/{companyID}/admin/group/nodes/{level}/{nodeID}/modules` | mfa-ready | company | yes | not yet | components/admin/group-nodes.tsx |
| GET | `/c/{companyID}/admin/group/recycle-bin` | mfa-ready | company | yes | not yet | components/admin/organisation.tsx |
| POST | `/c/{companyID}/admin/group/recycle-bin/{level}/{id}/restore` | mfa-ready | company | yes | not yet | components/admin/recycle-bin.tsx |
| GET | `/c/{companyID}/admin/roles` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, lib/admin.ts, lib/codes.ts, components/admin/roles.tsx |
| POST | `/c/{companyID}/admin/roles` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, lib/admin.ts, lib/codes.ts, components/admin/roles.tsx |
| DELETE | `/c/{companyID}/admin/roles/{roleID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx, components/admin/organisation.tsx, components/admin/roles.tsx |
| GET | `/c/{companyID}/admin/roles/{roleID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx, components/admin/organisation.tsx, components/admin/roles.tsx |
| PUT | `/c/{companyID}/admin/roles/{roleID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx, components/admin/organisation.tsx, components/admin/roles.tsx |
| PUT | `/c/{companyID}/admin/roles/{roleID}/limits` | mfa-ready | company | yes | not yet | components/admin/roles.tsx |
| PUT | `/c/{companyID}/admin/roles/{roleID}/own` | mfa-ready | company | yes | not yet | components/admin/roles.tsx |
| PUT | `/c/{companyID}/admin/roles/{roleID}/permissions` | mfa-ready | company | yes | not yet | components/admin/roles.tsx |
| GET | `/c/{companyID}/admin/users` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, lib/admin.ts, lib/codes.ts, components/admin/users.tsx |
| POST | `/c/{companyID}/admin/users` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, lib/admin.ts, lib/codes.ts, components/admin/users.tsx |
| GET | `/c/{companyID}/admin/users/{userID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx, components/admin/organisation.tsx |
| PUT | `/c/{companyID}/admin/users/{userID}/mfa` | mfa-ready | company | yes | not yet | components/admin/user-detail.tsx |
| POST | `/c/{companyID}/admin/users/{userID}/mfa/reset` | mfa-ready | company | yes | not yet | components/admin/user-detail.tsx |
| PUT | `/c/{companyID}/admin/users/{userID}/overrides` | mfa-ready | company | yes | not yet | components/admin/user-detail.tsx |
| POST | `/c/{companyID}/admin/users/{userID}/send-link` | mfa-ready | company | yes | not yet | components/admin/user-detail.tsx |
| PUT | `/c/{companyID}/admin/users/{userID}/status` | mfa-ready | company | yes | not yet | components/admin/user-detail.tsx |
| GET | `/c/{companyID}/dashboard` | mfa-ready | company | in handler or none | not yet | components/reports/shared.tsx, components/views/business.tsx |
| GET | `/c/{companyID}/finance/accounts` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/finance/accounts.tsx |
| POST | `/c/{companyID}/finance/accounts` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/finance/accounts.tsx |
| GET | `/c/{companyID}/finance/accounts/export` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/finance/accounts.tsx |
| PUT | `/c/{companyID}/finance/accounts/{accountID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx, components/finance/accounts.tsx |
| GET | `/c/{companyID}/finance/accounts/{accountID}/bank` | mfa-ready | company | yes | not yet | components/finance/accounts.tsx |
| PUT | `/c/{companyID}/finance/accounts/{accountID}/bank` | mfa-ready | company | yes | not yet | components/finance/accounts.tsx |
| GET | `/c/{companyID}/finance/accounts/{accountID}/ledger` | mfa-ready | company | yes | not yet | components/finance/ledger.tsx |
| GET | `/c/{companyID}/finance/accounts/{accountID}/ledger/export` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx, components/finance/ledger.tsx |
| POST | `/c/{companyID}/finance/allocations/{allocationID}/reverse` | mfa-ready | company | yes | not yet | components/finance/journal-detail.tsx |
| GET | `/c/{companyID}/finance/bank` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/finance/bank.tsx |
| PUT | `/c/{companyID}/finance/bank/clearances` | mfa-ready | company | yes | not yet | components/finance/bank.tsx |
| GET | `/c/{companyID}/finance/bank/export` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/finance/bank.tsx |
| POST | `/c/{companyID}/finance/bank/reconciliations` | mfa-ready | company | yes | not yet | components/finance/bank.tsx |
| POST | `/c/{companyID}/finance/bank/statement/import` | mfa-ready | company | yes | not yet | components/finance/bank-import.tsx |
| GET | `/c/{companyID}/finance/bank/statement/template` | mfa-ready | company | yes | not yet | components/finance/bank-import.tsx |
| GET | `/c/{companyID}/finance/closing` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/finance/closing.tsx |
| POST | `/c/{companyID}/finance/closing` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/finance/closing.tsx |
| POST | `/c/{companyID}/finance/closing/{closingID}/reopen` | mfa-ready | company | yes | not yet | components/finance/closing.tsx |
| GET | `/c/{companyID}/finance/day-book` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/finance/daybook.tsx |
| GET | `/c/{companyID}/finance/day-book/export` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/finance/daybook.tsx |
| GET | `/c/{companyID}/finance/journals` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/finance/journal-form.tsx, components/finance/journals.tsx |
| POST | `/c/{companyID}/finance/journals` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/finance/journal-form.tsx, components/finance/journals.tsx |
| GET | `/c/{companyID}/finance/journals/export` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/finance/journal-detail.tsx, components/finance/journal-form.tsx, components/finance/journals.tsx |
| POST | `/c/{companyID}/finance/journals/import` | mfa-ready | company | yes | not yet | components/finance/journal-detail.tsx, components/finance/journal-form.tsx |
| GET | `/c/{companyID}/finance/journals/import/template` | mfa-ready | company | yes | not yet | none found |
| GET | `/c/{companyID}/finance/journals/options` | mfa-ready | company | yes | not yet | components/finance/journal-detail.tsx, components/finance/journal-form.tsx |
| GET | `/c/{companyID}/finance/journals/parties` | mfa-ready | company | yes | not yet | components/finance/journal-detail.tsx, components/finance/journal-form.tsx |
| DELETE | `/c/{companyID}/finance/journals/{entryID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx, components/finance/journal-detail.tsx, components/finance/journal-form.tsx, components/finance/journals.tsx |
| GET | `/c/{companyID}/finance/journals/{entryID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx, components/finance/journal-detail.tsx, components/finance/journal-form.tsx, components/finance/journals.tsx |
| PUT | `/c/{companyID}/finance/journals/{entryID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx, components/finance/journal-detail.tsx, components/finance/journal-form.tsx, components/finance/journals.tsx |
| GET | `/c/{companyID}/finance/journals/{entryID}/allocations` | mfa-ready | company | yes | not yet | components/finance/journal-detail.tsx |
| POST | `/c/{companyID}/finance/journals/{entryID}/allocations` | mfa-ready | company | yes | not yet | components/finance/journal-detail.tsx |
| POST | `/c/{companyID}/finance/journals/{entryID}/approve` | mfa-ready | company | yes | not yet | components/finance/journal-detail.tsx, components/finance/journal-form.tsx |
| POST | `/c/{companyID}/finance/journals/{entryID}/cancel` | mfa-ready | company | yes | not yet | components/finance/journal-detail.tsx |
| GET | `/c/{companyID}/finance/journals/{entryID}/print` | mfa-ready | company | yes | not yet | components/finance/journal-print.tsx |
| POST | `/c/{companyID}/finance/journals/{entryID}/print` | mfa-ready | company | yes | not yet | components/finance/journal-print.tsx |
| GET | `/c/{companyID}/finance/parties` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts |
| GET | `/c/{companyID}/finance/payments` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/finance/journal-form.tsx, components/finance/payment-form.tsx, components/finance/payments.tsx |
| POST | `/c/{companyID}/finance/payments` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/finance/journal-form.tsx, components/finance/payment-form.tsx, components/finance/payments.tsx |
| GET | `/c/{companyID}/finance/payments/export` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/finance/payment-detail.tsx, components/finance/payment-form.tsx, components/finance/payments.tsx |
| GET | `/c/{companyID}/finance/payments/open-documents` | mfa-ready | company | yes | not yet | components/finance/payment-detail.tsx, components/finance/payment-form.tsx |
| GET | `/c/{companyID}/finance/payments/options` | mfa-ready | company | yes | not yet | components/finance/payment-detail.tsx, components/finance/payment-form.tsx |
| GET | `/c/{companyID}/finance/payments/parties` | mfa-ready | company | yes | not yet | components/finance/payment-detail.tsx, components/finance/payment-form.tsx |
| DELETE | `/c/{companyID}/finance/payments/{paymentID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx, components/finance/payment-detail.tsx, components/finance/payment-form.tsx, components/finance/payments.tsx |
| GET | `/c/{companyID}/finance/payments/{paymentID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx, components/finance/payment-detail.tsx, components/finance/payment-form.tsx, components/finance/payments.tsx |
| PUT | `/c/{companyID}/finance/payments/{paymentID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx, components/finance/payment-detail.tsx, components/finance/payment-form.tsx, components/finance/payments.tsx |
| PUT | `/c/{companyID}/finance/payments/{paymentID}/allocations` | mfa-ready | company | yes | not yet | components/finance/payment-detail.tsx |
| POST | `/c/{companyID}/finance/payments/{paymentID}/approve` | mfa-ready | company | yes | not yet | components/finance/payment-detail.tsx, components/finance/payment-form.tsx |
| POST | `/c/{companyID}/finance/payments/{paymentID}/cancel` | mfa-ready | company | yes | not yet | components/finance/payment-detail.tsx |
| GET | `/c/{companyID}/finance/payments/{paymentID}/print` | mfa-ready | company | yes | not yet | components/finance/payment-print.tsx |
| POST | `/c/{companyID}/finance/payments/{paymentID}/print` | mfa-ready | company | yes | not yet | components/finance/payment-print.tsx |
| GET | `/c/{companyID}/finance/tds` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/finance/tds.tsx |
| GET | `/c/{companyID}/finance/tds/export` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/finance/tds.tsx |
| GET | `/c/{companyID}/finance/years` | mfa-ready | company | in handler or none | not yet | lib/documents.ts, lib/hr.ts, components/finance/years.tsx, components/shell/year-picker.tsx |
| POST | `/c/{companyID}/finance/years/start` | mfa-ready | company | yes | not yet | components/finance/years.tsx |
| GET | `/c/{companyID}/hr/attendance` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/hr/attendance.tsx |
| PUT | `/c/{companyID}/hr/attendance` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/hr/attendance.tsx |
| POST | `/c/{companyID}/hr/attendance/import` | mfa-ready | company | yes | not yet | none found |
| GET | `/c/{companyID}/hr/attendance/import/template` | mfa-ready | company | yes | not yet | none found |
| GET | `/c/{companyID}/hr/attendance/month` | mfa-ready | company | yes | not yet | components/hr/attendance.tsx |
| GET | `/c/{companyID}/hr/employees` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/hr/employees.tsx, components/hr/leave.tsx |
| POST | `/c/{companyID}/hr/employees` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/hr/employees.tsx, components/hr/leave.tsx |
| GET | `/c/{companyID}/hr/employees/export` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/hr/employees.tsx |
| POST | `/c/{companyID}/hr/employees/import` | mfa-ready | company | yes | not yet | components/hr/employees.tsx |
| GET | `/c/{companyID}/hr/employees/import/template` | mfa-ready | company | yes | not yet | none found |
| GET | `/c/{companyID}/hr/employees/{employeeID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx, components/hr/employees.tsx |
| PUT | `/c/{companyID}/hr/employees/{employeeID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx, components/hr/employees.tsx |
| GET | `/c/{companyID}/hr/leave` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/hr/leave.tsx |
| POST | `/c/{companyID}/hr/leave` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/hr/leave.tsx |
| GET | `/c/{companyID}/hr/leave/balances` | mfa-ready | company | yes | not yet | components/hr/leave.tsx |
| GET | `/c/{companyID}/hr/leave/types` | mfa-ready | company | yes | not yet | components/hr/leave.tsx |
| POST | `/c/{companyID}/hr/leave/types` | mfa-ready | company | yes | not yet | components/hr/leave.tsx |
| PUT | `/c/{companyID}/hr/leave/types/{typeID}` | mfa-ready | company | yes | not yet | components/hr/leave.tsx |
| POST | `/c/{companyID}/hr/leave/{leaveID}/approve` | mfa-ready | company | yes | not yet | components/hr/leave.tsx |
| POST | `/c/{companyID}/hr/leave/{leaveID}/cancel` | mfa-ready | company | yes | not yet | components/hr/leave.tsx |
| POST | `/c/{companyID}/hr/leave/{leaveID}/reject` | mfa-ready | company | yes | not yet | components/hr/leave.tsx |
| GET | `/c/{companyID}/inventory/adjustments` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/inventory/doc-form.tsx, components/inventory/docs.tsx |
| POST | `/c/{companyID}/inventory/adjustments` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/inventory/doc-form.tsx, components/inventory/docs.tsx |
| GET | `/c/{companyID}/inventory/adjustments/items` | mfa-ready | company | yes | not yet | components/inventory/doc-detail.tsx, components/inventory/doc-form.tsx |
| GET | `/c/{companyID}/inventory/adjustments/options` | mfa-ready | company | yes | not yet | components/inventory/doc-detail.tsx, components/inventory/doc-form.tsx |
| DELETE | `/c/{companyID}/inventory/adjustments/{docID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx, components/inventory/doc-detail.tsx, components/inventory/doc-form.tsx |
| GET | `/c/{companyID}/inventory/adjustments/{docID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx, components/inventory/doc-detail.tsx, components/inventory/doc-form.tsx |
| PUT | `/c/{companyID}/inventory/adjustments/{docID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx, components/inventory/doc-detail.tsx, components/inventory/doc-form.tsx |
| POST | `/c/{companyID}/inventory/adjustments/{docID}/approve` | mfa-ready | company | yes | not yet | components/inventory/doc-detail.tsx, components/inventory/doc-form.tsx |
| POST | `/c/{companyID}/inventory/adjustments/{docID}/cancel` | mfa-ready | company | yes | not yet | components/inventory/doc-detail.tsx |
| GET | `/c/{companyID}/inventory/adjustments/{docID}/print` | mfa-ready | company | yes | not yet | components/inventory/doc-print.tsx |
| POST | `/c/{companyID}/inventory/adjustments/{docID}/print` | mfa-ready | company | yes | not yet | components/inventory/doc-print.tsx |
| GET | `/c/{companyID}/inventory/items` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/inventory/doc-form.tsx, components/inventory/docs.tsx, components/inventory/items.tsx |
| POST | `/c/{companyID}/inventory/items` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/inventory/doc-form.tsx, components/inventory/docs.tsx, components/inventory/items.tsx |
| GET | `/c/{companyID}/inventory/items/export` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/inventory/doc-detail.tsx, components/inventory/doc-form.tsx, components/inventory/items.tsx |
| GET | `/c/{companyID}/inventory/items/group-products` | mfa-ready | company | yes | not yet | components/inventory/doc-detail.tsx, components/inventory/doc-form.tsx, components/inventory/items.tsx |
| POST | `/c/{companyID}/inventory/items/import` | mfa-ready | company | yes | not yet | components/inventory/doc-detail.tsx, components/inventory/doc-form.tsx, components/inventory/items.tsx |
| GET | `/c/{companyID}/inventory/items/import/template` | mfa-ready | company | yes | not yet | none found |
| PUT | `/c/{companyID}/inventory/items/{itemID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx, components/inventory/doc-detail.tsx, components/inventory/doc-form.tsx, components/inventory/items.tsx |
| GET | `/c/{companyID}/inventory/ledger` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/inventory/doc-form.tsx, components/inventory/docs.tsx, components/inventory/stock.tsx |
| GET | `/c/{companyID}/inventory/ledger/export` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/inventory/doc-detail.tsx, components/inventory/doc-form.tsx, components/inventory/stock.tsx |
| GET | `/c/{companyID}/inventory/stock` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/inventory/doc-form.tsx, components/inventory/docs.tsx, components/inventory/stock.tsx |
| GET | `/c/{companyID}/inventory/stock/export` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/inventory/doc-detail.tsx, components/inventory/doc-form.tsx, components/inventory/stock.tsx |
| GET | `/c/{companyID}/inventory/stock/items` | mfa-ready | company | yes | not yet | components/inventory/doc-detail.tsx, components/inventory/doc-form.tsx |
| GET | `/c/{companyID}/inventory/stock/layers` | mfa-ready | company | yes | not yet | components/inventory/doc-detail.tsx, components/inventory/doc-form.tsx, components/inventory/stock.tsx |
| GET | `/c/{companyID}/inventory/transfers` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/inventory/doc-form.tsx, components/inventory/docs.tsx |
| POST | `/c/{companyID}/inventory/transfers` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/inventory/doc-form.tsx, components/inventory/docs.tsx |
| GET | `/c/{companyID}/inventory/transfers/items` | mfa-ready | company | yes | not yet | components/inventory/doc-detail.tsx, components/inventory/doc-form.tsx |
| GET | `/c/{companyID}/inventory/transfers/options` | mfa-ready | company | yes | not yet | components/inventory/doc-detail.tsx, components/inventory/doc-form.tsx |
| DELETE | `/c/{companyID}/inventory/transfers/{docID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx, components/inventory/doc-detail.tsx, components/inventory/doc-form.tsx |
| GET | `/c/{companyID}/inventory/transfers/{docID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx, components/inventory/doc-detail.tsx, components/inventory/doc-form.tsx |
| PUT | `/c/{companyID}/inventory/transfers/{docID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx, components/inventory/doc-detail.tsx, components/inventory/doc-form.tsx |
| POST | `/c/{companyID}/inventory/transfers/{docID}/approve` | mfa-ready | company | yes | not yet | components/inventory/doc-detail.tsx, components/inventory/doc-form.tsx |
| POST | `/c/{companyID}/inventory/transfers/{docID}/cancel` | mfa-ready | company | yes | not yet | components/inventory/doc-detail.tsx |
| GET | `/c/{companyID}/inventory/transfers/{docID}/print` | mfa-ready | company | yes | not yet | components/inventory/doc-print.tsx |
| POST | `/c/{companyID}/inventory/transfers/{docID}/print` | mfa-ready | company | yes | not yet | components/inventory/doc-print.tsx |
| POST | `/c/{companyID}/inventory/transfers/{docID}/receive` | mfa-ready | company | yes | not yet | components/inventory/doc-detail.tsx |
| GET | `/c/{companyID}/manufacturing/boms` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, lib/manufacturing.ts, components/manufacturing/boms.tsx |
| POST | `/c/{companyID}/manufacturing/boms` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, lib/manufacturing.ts, components/manufacturing/boms.tsx |
| GET | `/c/{companyID}/manufacturing/boms/items` | mfa-ready | company | yes | not yet | components/manufacturing/boms.tsx |
| DELETE | `/c/{companyID}/manufacturing/boms/{bomID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx, components/manufacturing/boms.tsx |
| GET | `/c/{companyID}/manufacturing/boms/{bomID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx, components/manufacturing/boms.tsx |
| PUT | `/c/{companyID}/manufacturing/boms/{bomID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx, components/manufacturing/boms.tsx |
| GET | `/c/{companyID}/manufacturing/production` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, lib/manufacturing.ts, components/manufacturing/orders.tsx |
| POST | `/c/{companyID}/manufacturing/production` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, lib/manufacturing.ts, components/manufacturing/orders.tsx |
| GET | `/c/{companyID}/manufacturing/production/items` | mfa-ready | company | yes | not yet | components/manufacturing/order-detail.tsx, components/manufacturing/order-print.tsx, components/manufacturing/orders.tsx |
| GET | `/c/{companyID}/manufacturing/production/options` | mfa-ready | company | yes | not yet | components/manufacturing/order-detail.tsx, components/manufacturing/order-print.tsx, components/manufacturing/orders.tsx |
| DELETE | `/c/{companyID}/manufacturing/production/{orderID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx, components/manufacturing/order-detail.tsx, components/manufacturing/order-print.tsx, components/manufacturing/orders.tsx |
| GET | `/c/{companyID}/manufacturing/production/{orderID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx, components/manufacturing/order-detail.tsx, components/manufacturing/order-print.tsx, components/manufacturing/orders.tsx |
| PUT | `/c/{companyID}/manufacturing/production/{orderID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx, components/manufacturing/order-detail.tsx, components/manufacturing/order-print.tsx, components/manufacturing/orders.tsx |
| POST | `/c/{companyID}/manufacturing/production/{orderID}/cancel` | mfa-ready | company | yes | not yet | components/manufacturing/order-detail.tsx |
| POST | `/c/{companyID}/manufacturing/production/{orderID}/complete` | mfa-ready | company | yes | not yet | components/manufacturing/order-detail.tsx |
| POST | `/c/{companyID}/manufacturing/production/{orderID}/print` | mfa-ready | company | yes | not yet | components/manufacturing/order-print.tsx |
| GET | `/c/{companyID}/masters` | mfa-ready | company | yes | not yet | components/reports/shared.tsx |
| GET | `/c/{companyID}/masters/manufacturers` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts |
| POST | `/c/{companyID}/masters/manufacturers` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts |
| PUT | `/c/{companyID}/masters/manufacturers/{entryID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx, components/masters/catalogue.tsx |
| GET | `/c/{companyID}/masters/manufacturers/{entryID}/history` | mfa-ready | company | yes | not yet | none found |
| GET | `/c/{companyID}/masters/packing-sizes` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts |
| POST | `/c/{companyID}/masters/packing-sizes` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts |
| GET | `/c/{companyID}/masters/packing-sizes/units` | mfa-ready | company | yes | not yet | components/masters/catalogue.tsx |
| PUT | `/c/{companyID}/masters/packing-sizes/{entryID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx, components/masters/catalogue.tsx |
| GET | `/c/{companyID}/masters/packing-sizes/{entryID}/history` | mfa-ready | company | yes | not yet | none found |
| GET | `/c/{companyID}/masters/parties` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/masters/parties.tsx |
| POST | `/c/{companyID}/masters/parties` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/masters/parties.tsx |
| GET | `/c/{companyID}/masters/parties/account-review` | mfa-ready | company | yes | not yet | components/masters/catalogue.tsx, components/masters/parties.tsx |
| PUT | `/c/{companyID}/masters/parties/{partyID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx, components/masters/catalogue.tsx, components/masters/parties.tsx |
| GET | `/c/{companyID}/masters/parties/{partyID}/accounts` | mfa-ready | company | yes | not yet | components/masters/parties.tsx |
| POST | `/c/{companyID}/masters/parties/{partyID}/accounts` | mfa-ready | company | yes | not yet | components/masters/parties.tsx |
| POST | `/c/{companyID}/masters/parties/{partyID}/accounts/new` | mfa-ready | company | yes | not yet | components/masters/parties.tsx |
| POST | `/c/{companyID}/masters/parties/{partyID}/accounts/{role}/{accountID}/unlink` | mfa-ready | company | yes | not yet | none found |
| POST | `/c/{companyID}/masters/parties/{partyID}/addresses` | mfa-ready | company | yes | not yet | components/masters/party-details.tsx |
| PUT | `/c/{companyID}/masters/parties/{partyID}/addresses/{addressID}` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx, components/masters/party-details.tsx |
| POST | `/c/{companyID}/masters/parties/{partyID}/approve` | mfa-ready | company | yes | not yet | none found |
| POST | `/c/{companyID}/masters/parties/{partyID}/attachments` | mfa-ready | company | yes | not yet | components/masters/party-details.tsx |
| DELETE | `/c/{companyID}/masters/parties/{partyID}/attachments/{attachmentID}` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/parties/{partyID}/attachments/{attachmentID}` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/parties/{partyID}/balances` | mfa-ready | company | yes | not yet | none found |
| POST | `/c/{companyID}/masters/parties/{partyID}/contacts` | mfa-ready | company | yes | not yet | components/masters/party-details.tsx |
| PUT | `/c/{companyID}/masters/parties/{partyID}/contacts/{contactID}` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx, components/masters/party-details.tsx |
| GET | `/c/{companyID}/masters/parties/{partyID}/details` | mfa-ready | company | yes | not yet | none found |
| POST | `/c/{companyID}/masters/parties/{partyID}/gstins` | mfa-ready | company | yes | not yet | components/masters/parties.tsx |
| PUT | `/c/{companyID}/masters/parties/{partyID}/gstins/{gstinID}` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx, components/masters/parties.tsx |
| GET | `/c/{companyID}/masters/parties/{partyID}/history` | mfa-ready | company | yes | not yet | none found |
| PUT | `/c/{companyID}/masters/parties/{partyID}/identity` | mfa-ready | company | yes | not yet | components/masters/party-details.tsx |
| GET | `/c/{companyID}/masters/parties/{partyID}/ledger` | mfa-ready | company | yes | not yet | none found |
| GET | `/c/{companyID}/masters/parties/{partyID}/ledger/export` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx, components/masters/parties.tsx |
| POST | `/c/{companyID}/masters/parties/{partyID}/reject` | mfa-ready | company | yes | not yet | none found |
| POST | `/c/{companyID}/masters/parties/{partyID}/submit` | mfa-ready | company | yes | not yet | components/masters/parties.tsx |
| GET | `/c/{companyID}/masters/product-categories` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts |
| POST | `/c/{companyID}/masters/product-categories` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts |
| PUT | `/c/{companyID}/masters/product-categories/{entryID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx, components/masters/catalogue.tsx |
| GET | `/c/{companyID}/masters/product-categories/{entryID}/history` | mfa-ready | company | yes | not yet | none found |
| GET | `/c/{companyID}/masters/product-groups` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts |
| POST | `/c/{companyID}/masters/product-groups` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts |
| PUT | `/c/{companyID}/masters/product-groups/{entryID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx, components/masters/catalogue.tsx |
| GET | `/c/{companyID}/masters/product-groups/{entryID}/history` | mfa-ready | company | yes | not yet | none found |
| GET | `/c/{companyID}/masters/product-sub-groups` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts |
| POST | `/c/{companyID}/masters/product-sub-groups` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts |
| GET | `/c/{companyID}/masters/product-sub-groups/parents` | mfa-ready | company | yes | not yet | components/masters/catalogue.tsx |
| PUT | `/c/{companyID}/masters/product-sub-groups/{entryID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx, components/masters/catalogue.tsx |
| GET | `/c/{companyID}/masters/product-sub-groups/{entryID}/history` | mfa-ready | company | yes | not yet | none found |
| GET | `/c/{companyID}/masters/products` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/masters/products.tsx |
| POST | `/c/{companyID}/masters/products` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/masters/products.tsx |
| GET | `/c/{companyID}/masters/products/attributes` | mfa-ready | company | yes | not yet | components/masters/catalogue.tsx, components/masters/products.tsx |
| POST | `/c/{companyID}/masters/products/attributes` | mfa-ready | company | yes | not yet | components/masters/catalogue.tsx, components/masters/products.tsx |
| PUT | `/c/{companyID}/masters/products/attributes/{attributeID}` | mfa-ready | company | yes | not yet | components/masters/products.tsx |
| PUT | `/c/{companyID}/masters/products/attributes/{attributeID}/values/{valueID}` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/products/choices` | mfa-ready | company | yes | not yet | components/masters/catalogue.tsx, components/masters/products.tsx |
| GET | `/c/{companyID}/masters/products/link-review` | mfa-ready | company | yes | not yet | components/masters/catalogue.tsx, components/masters/products.tsx |
| PUT | `/c/{companyID}/masters/products/{productID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx, components/masters/catalogue.tsx, components/masters/products.tsx |
| POST | `/c/{companyID}/masters/products/{productID}/approve` | mfa-ready | company | yes | not yet | components/masters/products.tsx |
| GET | `/c/{companyID}/masters/products/{productID}/attributes` | mfa-ready | company | yes | not yet | components/masters/products.tsx |
| PUT | `/c/{companyID}/masters/products/{productID}/attributes` | mfa-ready | company | yes | not yet | components/masters/products.tsx |
| PUT | `/c/{companyID}/masters/products/{productID}/billing` | mfa-ready | company | yes | not yet | components/masters/products.tsx |
| GET | `/c/{companyID}/masters/products/{productID}/codes` | mfa-ready | company | yes | not yet | components/masters/products.tsx |
| POST | `/c/{companyID}/masters/products/{productID}/codes` | mfa-ready | company | yes | not yet | components/masters/products.tsx |
| PUT | `/c/{companyID}/masters/products/{productID}/codes/{codeID}` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx, components/masters/products.tsx |
| GET | `/c/{companyID}/masters/products/{productID}/history` | mfa-ready | company | yes | not yet | components/masters/products.tsx |
| POST | `/c/{companyID}/masters/products/{productID}/links` | mfa-ready | company | yes | not yet | components/masters/products.tsx |
| POST | `/c/{companyID}/masters/products/{productID}/links/{itemID}/unlink` | mfa-ready | company | yes | not yet | none found |
| POST | `/c/{companyID}/masters/products/{productID}/reject` | mfa-ready | company | yes | not yet | components/masters/products.tsx |
| POST | `/c/{companyID}/masters/products/{productID}/submit` | mfa-ready | company | yes | not yet | components/masters/products.tsx |
| GET | `/c/{companyID}/masters/products/{productID}/units` | mfa-ready | company | yes | not yet | components/masters/products.tsx |
| POST | `/c/{companyID}/masters/products/{productID}/units` | mfa-ready | company | yes | not yet | components/masters/products.tsx |
| PUT | `/c/{companyID}/masters/products/{productID}/units/{unitID}` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx, components/masters/products.tsx |
| GET | `/c/{companyID}/masters/ref` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts |
| GET | `/c/{companyID}/masters/ref/adjustment-reasons` | mfa-ready | company | yes | not yet | components/masters/catalogue.tsx, components/masters/refcat.tsx |
| POST | `/c/{companyID}/masters/ref/adjustment-reasons` | mfa-ready | company | yes | not yet | components/masters/catalogue.tsx, components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/adjustment-reasons/export` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/adjustment-reasons/lookalikes` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/adjustment-reasons/parents` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| DELETE | `/c/{companyID}/masters/ref/adjustment-reasons/{entryID}` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| PUT | `/c/{companyID}/masters/ref/adjustment-reasons/{entryID}` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/adjustment-reasons/{entryID}/history` | mfa-ready | company | yes | not yet | none found |
| POST | `/c/{companyID}/masters/ref/adjustment-reasons/{entryID}/restore` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/bank-branches` | mfa-ready | company | yes | not yet | components/masters/catalogue.tsx, components/masters/refcat.tsx |
| POST | `/c/{companyID}/masters/ref/bank-branches` | mfa-ready | company | yes | not yet | components/masters/catalogue.tsx, components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/bank-branches/export` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/bank-branches/lookalikes` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/bank-branches/parents` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| DELETE | `/c/{companyID}/masters/ref/bank-branches/{entryID}` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| PUT | `/c/{companyID}/masters/ref/bank-branches/{entryID}` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/bank-branches/{entryID}/history` | mfa-ready | company | yes | not yet | none found |
| POST | `/c/{companyID}/masters/ref/bank-branches/{entryID}/restore` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/banks` | mfa-ready | company | yes | not yet | components/masters/catalogue.tsx, components/masters/refcat.tsx |
| POST | `/c/{companyID}/masters/ref/banks` | mfa-ready | company | yes | not yet | components/masters/catalogue.tsx, components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/banks/export` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/banks/lookalikes` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/banks/parents` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| DELETE | `/c/{companyID}/masters/ref/banks/{entryID}` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| PUT | `/c/{companyID}/masters/ref/banks/{entryID}` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/banks/{entryID}/history` | mfa-ready | company | yes | not yet | none found |
| POST | `/c/{companyID}/masters/ref/banks/{entryID}/restore` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/blocks` | mfa-ready | company | yes | not yet | components/masters/catalogue.tsx, components/masters/refcat.tsx |
| POST | `/c/{companyID}/masters/ref/blocks` | mfa-ready | company | yes | not yet | components/masters/catalogue.tsx, components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/blocks/export` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/blocks/lookalikes` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/blocks/parents` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| DELETE | `/c/{companyID}/masters/ref/blocks/{entryID}` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| PUT | `/c/{companyID}/masters/ref/blocks/{entryID}` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/blocks/{entryID}/history` | mfa-ready | company | yes | not yet | none found |
| POST | `/c/{companyID}/masters/ref/blocks/{entryID}/restore` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/brands` | mfa-ready | company | yes | not yet | components/masters/catalogue.tsx, components/masters/refcat.tsx |
| POST | `/c/{companyID}/masters/ref/brands` | mfa-ready | company | yes | not yet | components/masters/catalogue.tsx, components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/brands/export` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/brands/lookalikes` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/brands/parents` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| DELETE | `/c/{companyID}/masters/ref/brands/{entryID}` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| PUT | `/c/{companyID}/masters/ref/brands/{entryID}` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/brands/{entryID}/history` | mfa-ready | company | yes | not yet | none found |
| POST | `/c/{companyID}/masters/ref/brands/{entryID}/restore` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/countries` | mfa-ready | company | yes | not yet | components/masters/catalogue.tsx, components/masters/refcat.tsx |
| POST | `/c/{companyID}/masters/ref/countries` | mfa-ready | company | yes | not yet | components/masters/catalogue.tsx, components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/countries/export` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/countries/lookalikes` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/countries/parents` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| DELETE | `/c/{companyID}/masters/ref/countries/{entryID}` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| PUT | `/c/{companyID}/masters/ref/countries/{entryID}` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/countries/{entryID}/history` | mfa-ready | company | yes | not yet | none found |
| POST | `/c/{companyID}/masters/ref/countries/{entryID}/restore` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/departments` | mfa-ready | company | yes | not yet | components/masters/catalogue.tsx, components/masters/refcat.tsx |
| POST | `/c/{companyID}/masters/ref/departments` | mfa-ready | company | yes | not yet | components/masters/catalogue.tsx, components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/departments/export` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/departments/lookalikes` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/departments/parents` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| DELETE | `/c/{companyID}/masters/ref/departments/{entryID}` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| PUT | `/c/{companyID}/masters/ref/departments/{entryID}` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/departments/{entryID}/history` | mfa-ready | company | yes | not yet | none found |
| POST | `/c/{companyID}/masters/ref/departments/{entryID}/restore` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/designations` | mfa-ready | company | yes | not yet | components/masters/catalogue.tsx, components/masters/refcat.tsx |
| POST | `/c/{companyID}/masters/ref/designations` | mfa-ready | company | yes | not yet | components/masters/catalogue.tsx, components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/designations/export` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/designations/lookalikes` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/designations/parents` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| DELETE | `/c/{companyID}/masters/ref/designations/{entryID}` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| PUT | `/c/{companyID}/masters/ref/designations/{entryID}` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/designations/{entryID}/history` | mfa-ready | company | yes | not yet | none found |
| POST | `/c/{companyID}/masters/ref/designations/{entryID}/restore` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/districts` | mfa-ready | company | yes | not yet | components/masters/catalogue.tsx, components/masters/refcat.tsx |
| POST | `/c/{companyID}/masters/ref/districts` | mfa-ready | company | yes | not yet | components/masters/catalogue.tsx, components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/districts/export` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/districts/lookalikes` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/districts/parents` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| DELETE | `/c/{companyID}/masters/ref/districts/{entryID}` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| PUT | `/c/{companyID}/masters/ref/districts/{entryID}` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/districts/{entryID}/history` | mfa-ready | company | yes | not yet | none found |
| POST | `/c/{companyID}/masters/ref/districts/{entryID}/restore` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/hsn-sac` | mfa-ready | company | yes | not yet | components/masters/catalogue.tsx, components/masters/refcat.tsx |
| POST | `/c/{companyID}/masters/ref/hsn-sac` | mfa-ready | company | yes | not yet | components/masters/catalogue.tsx, components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/hsn-sac/export` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/hsn-sac/lookalikes` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/hsn-sac/parents` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| DELETE | `/c/{companyID}/masters/ref/hsn-sac/{entryID}` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| PUT | `/c/{companyID}/masters/ref/hsn-sac/{entryID}` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/hsn-sac/{entryID}/history` | mfa-ready | company | yes | not yet | none found |
| POST | `/c/{companyID}/masters/ref/hsn-sac/{entryID}/restore` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/payment-modes` | mfa-ready | company | yes | not yet | components/masters/catalogue.tsx, components/masters/refcat.tsx |
| POST | `/c/{companyID}/masters/ref/payment-modes` | mfa-ready | company | yes | not yet | components/masters/catalogue.tsx, components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/payment-modes/export` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/payment-modes/lookalikes` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/payment-modes/parents` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| DELETE | `/c/{companyID}/masters/ref/payment-modes/{entryID}` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| PUT | `/c/{companyID}/masters/ref/payment-modes/{entryID}` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/payment-modes/{entryID}/history` | mfa-ready | company | yes | not yet | none found |
| POST | `/c/{companyID}/masters/ref/payment-modes/{entryID}/restore` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/police-stations` | mfa-ready | company | yes | not yet | components/masters/catalogue.tsx, components/masters/refcat.tsx |
| POST | `/c/{companyID}/masters/ref/police-stations` | mfa-ready | company | yes | not yet | components/masters/catalogue.tsx, components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/police-stations/export` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/police-stations/lookalikes` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/police-stations/parents` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| DELETE | `/c/{companyID}/masters/ref/police-stations/{entryID}` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| PUT | `/c/{companyID}/masters/ref/police-stations/{entryID}` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/police-stations/{entryID}/history` | mfa-ready | company | yes | not yet | none found |
| POST | `/c/{companyID}/masters/ref/police-stations/{entryID}/restore` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/post-offices` | mfa-ready | company | yes | not yet | components/masters/catalogue.tsx, components/masters/refcat.tsx |
| POST | `/c/{companyID}/masters/ref/post-offices` | mfa-ready | company | yes | not yet | components/masters/catalogue.tsx, components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/post-offices/export` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/post-offices/lookalikes` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/post-offices/parents` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| DELETE | `/c/{companyID}/masters/ref/post-offices/{entryID}` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| PUT | `/c/{companyID}/masters/ref/post-offices/{entryID}` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/post-offices/{entryID}/history` | mfa-ready | company | yes | not yet | none found |
| POST | `/c/{companyID}/masters/ref/post-offices/{entryID}/restore` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/states` | mfa-ready | company | yes | not yet | components/masters/catalogue.tsx, components/masters/refcat.tsx |
| POST | `/c/{companyID}/masters/ref/states` | mfa-ready | company | yes | not yet | components/masters/catalogue.tsx, components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/states/export` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/states/lookalikes` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/states/parents` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| DELETE | `/c/{companyID}/masters/ref/states/{entryID}` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| PUT | `/c/{companyID}/masters/ref/states/{entryID}` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/states/{entryID}/history` | mfa-ready | company | yes | not yet | none found |
| POST | `/c/{companyID}/masters/ref/states/{entryID}/restore` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/sub-districts` | mfa-ready | company | yes | not yet | components/masters/catalogue.tsx, components/masters/refcat.tsx |
| POST | `/c/{companyID}/masters/ref/sub-districts` | mfa-ready | company | yes | not yet | components/masters/catalogue.tsx, components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/sub-districts/export` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/sub-districts/lookalikes` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/sub-districts/parents` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| DELETE | `/c/{companyID}/masters/ref/sub-districts/{entryID}` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| PUT | `/c/{companyID}/masters/ref/sub-districts/{entryID}` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/sub-districts/{entryID}/history` | mfa-ready | company | yes | not yet | none found |
| POST | `/c/{companyID}/masters/ref/sub-districts/{entryID}/restore` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/tcs-sections` | mfa-ready | company | yes | not yet | components/masters/catalogue.tsx, components/masters/refcat.tsx |
| POST | `/c/{companyID}/masters/ref/tcs-sections` | mfa-ready | company | yes | not yet | components/masters/catalogue.tsx, components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/tcs-sections/export` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/tcs-sections/lookalikes` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/tcs-sections/parents` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| DELETE | `/c/{companyID}/masters/ref/tcs-sections/{entryID}` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| PUT | `/c/{companyID}/masters/ref/tcs-sections/{entryID}` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/tcs-sections/{entryID}/history` | mfa-ready | company | yes | not yet | none found |
| POST | `/c/{companyID}/masters/ref/tcs-sections/{entryID}/restore` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/tds-sections` | mfa-ready | company | yes | not yet | components/masters/catalogue.tsx, components/masters/refcat.tsx |
| POST | `/c/{companyID}/masters/ref/tds-sections` | mfa-ready | company | yes | not yet | components/masters/catalogue.tsx, components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/tds-sections/export` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/tds-sections/lookalikes` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/tds-sections/parents` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| DELETE | `/c/{companyID}/masters/ref/tds-sections/{entryID}` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| PUT | `/c/{companyID}/masters/ref/tds-sections/{entryID}` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/tds-sections/{entryID}/history` | mfa-ready | company | yes | not yet | none found |
| POST | `/c/{companyID}/masters/ref/tds-sections/{entryID}/restore` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/towns` | mfa-ready | company | yes | not yet | components/masters/catalogue.tsx, components/masters/refcat.tsx |
| POST | `/c/{companyID}/masters/ref/towns` | mfa-ready | company | yes | not yet | components/masters/catalogue.tsx, components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/towns/export` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/towns/lookalikes` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/towns/parents` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| DELETE | `/c/{companyID}/masters/ref/towns/{entryID}` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| PUT | `/c/{companyID}/masters/ref/towns/{entryID}` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/towns/{entryID}/history` | mfa-ready | company | yes | not yet | none found |
| POST | `/c/{companyID}/masters/ref/towns/{entryID}/restore` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/villages` | mfa-ready | company | yes | not yet | components/masters/catalogue.tsx, components/masters/refcat.tsx |
| POST | `/c/{companyID}/masters/ref/villages` | mfa-ready | company | yes | not yet | components/masters/catalogue.tsx, components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/villages/export` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/villages/lookalikes` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/villages/parents` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| DELETE | `/c/{companyID}/masters/ref/villages/{entryID}` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| PUT | `/c/{companyID}/masters/ref/villages/{entryID}` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/ref/villages/{entryID}/history` | mfa-ready | company | yes | not yet | none found |
| POST | `/c/{companyID}/masters/ref/villages/{entryID}/restore` | mfa-ready | company | yes | not yet | components/masters/refcat.tsx |
| GET | `/c/{companyID}/masters/session` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts |
| GET | `/c/{companyID}/masters/units` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/masters/units.tsx |
| POST | `/c/{companyID}/masters/units` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/masters/units.tsx |
| PUT | `/c/{companyID}/masters/units/{unitID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx, components/masters/catalogue.tsx, components/masters/units.tsx |
| GET | `/c/{companyID}/masters/units/{unitID}/history` | mfa-ready | company | yes | not yet | none found |
| GET | `/c/{companyID}/me/permissions` | mfa-ready | company | in handler or none | company.me.permissions | lib/documents.ts, lib/hr.ts, lib/session.tsx |
| GET | `/c/{companyID}/payroll/payslips` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/payroll/payslips.tsx |
| GET | `/c/{companyID}/payroll/payslips/{runID}/{employeeID}` | mfa-ready | company | yes | not yet | components/payroll/payslip-print.tsx |
| POST | `/c/{companyID}/payroll/payslips/{runID}/{employeeID}/print` | mfa-ready | company | yes | not yet | components/payroll/payslip-print.tsx |
| GET | `/c/{companyID}/payroll/runs` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/payroll/runs.tsx |
| POST | `/c/{companyID}/payroll/runs` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/payroll/runs.tsx |
| DELETE | `/c/{companyID}/payroll/runs/{runID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx, components/payroll/run-detail.tsx |
| GET | `/c/{companyID}/payroll/runs/{runID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx, components/payroll/run-detail.tsx |
| PUT | `/c/{companyID}/payroll/runs/{runID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx, components/payroll/run-detail.tsx |
| POST | `/c/{companyID}/payroll/runs/{runID}/approve` | mfa-ready | company | yes | not yet | components/payroll/run-detail.tsx |
| POST | `/c/{companyID}/payroll/runs/{runID}/cancel` | mfa-ready | company | yes | not yet | components/payroll/run-detail.tsx |
| GET | `/c/{companyID}/payroll/runs/{runID}/ecr` | mfa-ready | company | yes | not yet | components/payroll/run-detail.tsx |
| GET | `/c/{companyID}/payroll/runs/{runID}/esi` | mfa-ready | company | yes | not yet | components/payroll/run-detail.tsx |
| GET | `/c/{companyID}/payroll/runs/{runID}/export` | mfa-ready | company | yes | not yet | components/payroll/run-detail.tsx |
| GET | `/c/{companyID}/payroll/settings` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/payroll/settings.tsx |
| PUT | `/c/{companyID}/payroll/settings` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/payroll/settings.tsx |
| GET | `/c/{companyID}/pos/returns` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, lib/pos.ts, components/pos/returns.tsx, components/pos/sale-detail.tsx |
| GET | `/c/{companyID}/pos/returns/{returnID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx, components/pos/returns.tsx |
| POST | `/c/{companyID}/pos/returns/{returnID}/cancel` | mfa-ready | company | yes | not yet | components/pos/returns.tsx |
| GET | `/c/{companyID}/pos/sales` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, lib/pos.ts, components/pos/billing.tsx, components/pos/sales.tsx |
| POST | `/c/{companyID}/pos/sales` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, lib/pos.ts, components/pos/billing.tsx, components/pos/sales.tsx |
| GET | `/c/{companyID}/pos/sales/counter` | mfa-ready | company | yes | not yet | components/pos/receipt.tsx, components/pos/sale-detail.tsx, components/pos/billing.tsx, components/pos/return-dialog.tsx |
| GET | `/c/{companyID}/pos/sales/items` | mfa-ready | company | yes | not yet | components/pos/receipt.tsx, components/pos/sale-detail.tsx |
| GET | `/c/{companyID}/pos/sales/{saleID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx, components/pos/receipt.tsx, components/pos/sale-detail.tsx, components/pos/billing.tsx, components/pos/return-dialog.tsx |
| POST | `/c/{companyID}/pos/sales/{saleID}/cancel` | mfa-ready | company | yes | not yet | components/pos/sale-detail.tsx |
| POST | `/c/{companyID}/pos/sales/{saleID}/print` | mfa-ready | company | yes | not yet | components/pos/receipt.tsx |
| POST | `/c/{companyID}/pos/sales/{saleID}/returns` | mfa-ready | company | yes | not yet | components/pos/return-dialog.tsx |
| GET | `/c/{companyID}/pos/sessions` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, lib/pos.ts, components/pos/sessions.tsx |
| POST | `/c/{companyID}/pos/sessions` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, lib/pos.ts, components/pos/sessions.tsx |
| GET | `/c/{companyID}/pos/sessions/{sessionID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx, components/pos/session-detail.tsx |
| POST | `/c/{companyID}/pos/sessions/{sessionID}/close` | mfa-ready | company | yes | not yet | components/pos/session-detail.tsx |
| GET | `/c/{companyID}/purchase/bills` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/purchase/bill-form.tsx, components/purchase/bills.tsx |
| POST | `/c/{companyID}/purchase/bills` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/purchase/bill-form.tsx, components/purchase/bills.tsx |
| GET | `/c/{companyID}/purchase/bills/export` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/purchase/bill-detail.tsx, components/purchase/bill-form.tsx, components/purchase/bills.tsx |
| POST | `/c/{companyID}/purchase/bills/import` | mfa-ready | company | yes | not yet | components/purchase/bill-detail.tsx, components/purchase/bill-form.tsx |
| GET | `/c/{companyID}/purchase/bills/import/template` | mfa-ready | company | yes | not yet | none found |
| GET | `/c/{companyID}/purchase/bills/items` | mfa-ready | company | yes | not yet | components/purchase/bill-detail.tsx, components/purchase/bill-form.tsx |
| GET | `/c/{companyID}/purchase/bills/options` | mfa-ready | company | yes | not yet | components/purchase/bill-detail.tsx, components/purchase/bill-form.tsx |
| GET | `/c/{companyID}/purchase/bills/suppliers` | mfa-ready | company | yes | not yet | components/purchase/bill-detail.tsx, components/purchase/bill-form.tsx |
| DELETE | `/c/{companyID}/purchase/bills/{billID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx, components/purchase/bill-detail.tsx, components/purchase/bill-form.tsx, components/purchase/bills.tsx |
| GET | `/c/{companyID}/purchase/bills/{billID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx, components/purchase/bill-detail.tsx, components/purchase/bill-form.tsx, components/purchase/bills.tsx |
| PUT | `/c/{companyID}/purchase/bills/{billID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx, components/purchase/bill-detail.tsx, components/purchase/bill-form.tsx, components/purchase/bills.tsx |
| POST | `/c/{companyID}/purchase/bills/{billID}/approve` | mfa-ready | company | yes | not yet | components/purchase/bill-detail.tsx, components/purchase/bill-form.tsx |
| POST | `/c/{companyID}/purchase/bills/{billID}/cancel` | mfa-ready | company | yes | not yet | components/purchase/bill-detail.tsx |
| GET | `/c/{companyID}/purchase/bills/{billID}/print` | mfa-ready | company | yes | not yet | components/purchase/bill-print.tsx |
| POST | `/c/{companyID}/purchase/bills/{billID}/print` | mfa-ready | company | yes | not yet | components/purchase/bill-print.tsx |
| GET | `/c/{companyID}/purchase/debit-notes` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/notes/form.tsx |
| POST | `/c/{companyID}/purchase/debit-notes` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/notes/form.tsx |
| GET | `/c/{companyID}/purchase/debit-notes/documents` | mfa-ready | company | yes | not yet | none found |
| GET | `/c/{companyID}/purchase/debit-notes/documents/{docID}` | mfa-ready | company | yes | not yet | components/notes/detail.tsx, components/notes/form.tsx |
| GET | `/c/{companyID}/purchase/debit-notes/export` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx |
| DELETE | `/c/{companyID}/purchase/debit-notes/{noteID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx |
| GET | `/c/{companyID}/purchase/debit-notes/{noteID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx |
| PUT | `/c/{companyID}/purchase/debit-notes/{noteID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx |
| POST | `/c/{companyID}/purchase/debit-notes/{noteID}/approve` | mfa-ready | company | yes | not yet | components/notes/detail.tsx, components/notes/form.tsx |
| POST | `/c/{companyID}/purchase/debit-notes/{noteID}/cancel` | mfa-ready | company | yes | not yet | components/notes/detail.tsx |
| GET | `/c/{companyID}/purchase/debit-notes/{noteID}/print` | mfa-ready | company | yes | not yet | none found |
| GET | `/c/{companyID}/purchase/orders` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/orders/form.tsx |
| POST | `/c/{companyID}/purchase/orders` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/orders/form.tsx |
| GET | `/c/{companyID}/purchase/orders/export` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx |
| GET | `/c/{companyID}/purchase/orders/items` | mfa-ready | company | yes | not yet | none found |
| GET | `/c/{companyID}/purchase/orders/options` | mfa-ready | company | yes | not yet | none found |
| GET | `/c/{companyID}/purchase/orders/parties` | mfa-ready | company | yes | not yet | none found |
| DELETE | `/c/{companyID}/purchase/orders/{orderID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx |
| GET | `/c/{companyID}/purchase/orders/{orderID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx |
| PUT | `/c/{companyID}/purchase/orders/{orderID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx |
| POST | `/c/{companyID}/purchase/orders/{orderID}/approve` | mfa-ready | company | yes | not yet | components/orders/detail.tsx, components/orders/form.tsx |
| POST | `/c/{companyID}/purchase/orders/{orderID}/cancel` | mfa-ready | company | yes | not yet | components/orders/detail.tsx |
| POST | `/c/{companyID}/purchase/orders/{orderID}/convert` | mfa-ready | company | yes | not yet | components/orders/detail.tsx |
| GET | `/c/{companyID}/purchase/orders/{orderID}/print` | mfa-ready | company | yes | not yet | none found |
| GET | `/c/{companyID}/purchase/receipts` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/receipts/form.tsx |
| POST | `/c/{companyID}/purchase/receipts` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/receipts/form.tsx |
| GET | `/c/{companyID}/purchase/receipts/orders` | mfa-ready | company | yes | not yet | none found |
| GET | `/c/{companyID}/purchase/receipts/orders/{orderID}` | mfa-ready | company | yes | not yet | components/receipts/detail.tsx, components/receipts/form.tsx |
| DELETE | `/c/{companyID}/purchase/receipts/{receiptID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx |
| GET | `/c/{companyID}/purchase/receipts/{receiptID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx |
| PUT | `/c/{companyID}/purchase/receipts/{receiptID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx |
| POST | `/c/{companyID}/purchase/receipts/{receiptID}/approve` | mfa-ready | company | yes | not yet | components/receipts/detail.tsx, components/receipts/form.tsx |
| POST | `/c/{companyID}/purchase/receipts/{receiptID}/bill` | mfa-ready | company | yes | not yet | components/receipts/detail.tsx |
| POST | `/c/{companyID}/purchase/receipts/{receiptID}/cancel` | mfa-ready | company | yes | not yet | components/receipts/detail.tsx |
| GET | `/c/{companyID}/purchase/receipts/{receiptID}/print` | mfa-ready | company | yes | not yet | none found |
| GET | `/c/{companyID}/purchase/suppliers` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/purchase/suppliers.tsx |
| POST | `/c/{companyID}/purchase/suppliers` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/purchase/suppliers.tsx |
| POST | `/c/{companyID}/purchase/suppliers/import` | mfa-ready | company | yes | not yet | components/purchase/suppliers.tsx |
| GET | `/c/{companyID}/purchase/suppliers/import/template` | mfa-ready | company | yes | not yet | none found |
| PUT | `/c/{companyID}/purchase/suppliers/{supplierID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx, components/purchase/suppliers.tsx |
| GET | `/c/{companyID}/recycle-bin` | mfa-ready | company | yes | not yet | components/reports/shared.tsx, components/admin/recycle-bin.tsx |
| POST | `/c/{companyID}/recycle-bin/{kind}/{id}/restore` | mfa-ready | company | yes | not yet | components/admin/recycle-bin.tsx |
| GET | `/c/{companyID}/reports/finance/balance-sheet` | mfa-ready | company | yes | not yet | none found |
| GET | `/c/{companyID}/reports/finance/profit-loss` | mfa-ready | company | yes | not yet | none found |
| GET | `/c/{companyID}/reports/finance/trial-balance` | mfa-ready | company | yes | not yet | none found |
| GET | `/c/{companyID}/reports/finance/{statement}/export` | mfa-ready | company | yes | not yet | components/finance/statements.tsx |
| GET | `/c/{companyID}/reports/gst` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/reports/ageing.tsx, components/reports/summary.tsx |
| GET | `/c/{companyID}/reports/gst/export` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/reports/ageing.tsx, components/finance/gst.tsx |
| PUT | `/c/{companyID}/reports/gst/opening-credit` | mfa-ready | company | yes | not yet | components/finance/gst.tsx |
| GET | `/c/{companyID}/reports/inventory` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/reports/ageing.tsx, components/reports/summary.tsx |
| GET | `/c/{companyID}/reports/inventory/export` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/reports/ageing.tsx |
| GET | `/c/{companyID}/reports/payable-ageing` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/reports/ageing.tsx, components/reports/summary.tsx, components/reports/consolidated.tsx |
| GET | `/c/{companyID}/reports/payable-ageing/export` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/reports/ageing.tsx |
| GET | `/c/{companyID}/reports/purchase` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/reports/ageing.tsx, components/reports/summary.tsx, components/reports/consolidated.tsx |
| GET | `/c/{companyID}/reports/purchase/export` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/reports/ageing.tsx |
| GET | `/c/{companyID}/reports/receivable-ageing` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/reports/ageing.tsx, components/reports/summary.tsx, components/reports/consolidated.tsx |
| GET | `/c/{companyID}/reports/receivable-ageing/export` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/reports/ageing.tsx |
| GET | `/c/{companyID}/reports/sales` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/reports/ageing.tsx, components/reports/summary.tsx, components/reports/consolidated.tsx |
| GET | `/c/{companyID}/reports/sales/export` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/reports/ageing.tsx |
| GET | `/c/{companyID}/sales/credit-notes` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/notes/form.tsx |
| POST | `/c/{companyID}/sales/credit-notes` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/notes/form.tsx |
| GET | `/c/{companyID}/sales/credit-notes/documents` | mfa-ready | company | yes | not yet | none found |
| GET | `/c/{companyID}/sales/credit-notes/documents/{docID}` | mfa-ready | company | yes | not yet | components/notes/detail.tsx, components/notes/form.tsx |
| GET | `/c/{companyID}/sales/credit-notes/export` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx |
| DELETE | `/c/{companyID}/sales/credit-notes/{noteID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx |
| GET | `/c/{companyID}/sales/credit-notes/{noteID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx |
| PUT | `/c/{companyID}/sales/credit-notes/{noteID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx |
| POST | `/c/{companyID}/sales/credit-notes/{noteID}/approve` | mfa-ready | company | yes | not yet | components/notes/detail.tsx, components/notes/form.tsx |
| POST | `/c/{companyID}/sales/credit-notes/{noteID}/cancel` | mfa-ready | company | yes | not yet | components/notes/detail.tsx |
| GET | `/c/{companyID}/sales/credit-notes/{noteID}/print` | mfa-ready | company | yes | not yet | none found |
| GET | `/c/{companyID}/sales/customers` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/sales/customers.tsx |
| POST | `/c/{companyID}/sales/customers` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/sales/customers.tsx |
| POST | `/c/{companyID}/sales/customers/import` | mfa-ready | company | yes | not yet | components/sales/customers.tsx |
| GET | `/c/{companyID}/sales/customers/import/template` | mfa-ready | company | yes | not yet | none found |
| PUT | `/c/{companyID}/sales/customers/{customerID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx, components/sales/customers.tsx |
| GET | `/c/{companyID}/sales/einvoices` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/einvoice/list.tsx |
| GET | `/c/{companyID}/sales/einvoices/{kind}/{docID}` | mfa-ready | company | yes | not yet | components/einvoice/panel.tsx |
| POST | `/c/{companyID}/sales/einvoices/{kind}/{docID}/cancel` | mfa-ready | company | yes | not yet | components/einvoice/panel.tsx |
| POST | `/c/{companyID}/sales/einvoices/{kind}/{docID}/generate` | mfa-ready | company | yes | not yet | components/einvoice/panel.tsx |
| GET | `/c/{companyID}/sales/ewaybills` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/ewaybill/list.tsx |
| GET | `/c/{companyID}/sales/ewaybills/{kind}/{docID}` | mfa-ready | company | yes | not yet | components/ewaybill/panel.tsx |
| POST | `/c/{companyID}/sales/ewaybills/{kind}/{docID}/cancel` | mfa-ready | company | yes | not yet | components/ewaybill/panel.tsx |
| POST | `/c/{companyID}/sales/ewaybills/{kind}/{docID}/generate` | mfa-ready | company | yes | not yet | components/ewaybill/panel.tsx |
| POST | `/c/{companyID}/sales/ewaybills/{kind}/{docID}/vehicle` | mfa-ready | company | yes | not yet | components/ewaybill/panel.tsx |
| GET | `/c/{companyID}/sales/invoices` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/sales/invoice-form.tsx, components/sales/invoices.tsx |
| POST | `/c/{companyID}/sales/invoices` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/sales/invoice-form.tsx, components/sales/invoices.tsx |
| GET | `/c/{companyID}/sales/invoices/customers` | mfa-ready | company | yes | not yet | components/sales/invoice-detail.tsx, components/sales/invoice-form.tsx |
| GET | `/c/{companyID}/sales/invoices/export` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/sales/invoice-detail.tsx, components/sales/invoice-form.tsx, components/sales/invoices.tsx |
| POST | `/c/{companyID}/sales/invoices/import` | mfa-ready | company | yes | not yet | components/sales/invoice-detail.tsx, components/sales/invoice-form.tsx |
| GET | `/c/{companyID}/sales/invoices/import/template` | mfa-ready | company | yes | not yet | none found |
| GET | `/c/{companyID}/sales/invoices/items` | mfa-ready | company | yes | not yet | components/sales/invoice-detail.tsx, components/sales/invoice-form.tsx |
| GET | `/c/{companyID}/sales/invoices/options` | mfa-ready | company | yes | not yet | components/sales/invoice-detail.tsx, components/sales/invoice-form.tsx |
| DELETE | `/c/{companyID}/sales/invoices/{invoiceID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx, components/sales/invoice-detail.tsx, components/sales/invoice-form.tsx, components/sales/invoices.tsx |
| GET | `/c/{companyID}/sales/invoices/{invoiceID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx, components/sales/invoice-detail.tsx, components/sales/invoice-form.tsx, components/sales/invoices.tsx |
| PUT | `/c/{companyID}/sales/invoices/{invoiceID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx, components/sales/invoice-detail.tsx, components/sales/invoice-form.tsx, components/sales/invoices.tsx |
| POST | `/c/{companyID}/sales/invoices/{invoiceID}/approve` | mfa-ready | company | yes | not yet | components/sales/invoice-detail.tsx, components/sales/invoice-form.tsx |
| POST | `/c/{companyID}/sales/invoices/{invoiceID}/cancel` | mfa-ready | company | yes | not yet | components/sales/invoice-detail.tsx |
| POST | `/c/{companyID}/sales/invoices/{invoiceID}/email` | mfa-ready | company | yes | not yet | components/sales/invoice-email.tsx |
| GET | `/c/{companyID}/sales/invoices/{invoiceID}/pdf` | mfa-ready | company | yes | not yet | components/sales/invoice-email.tsx |
| GET | `/c/{companyID}/sales/invoices/{invoiceID}/print` | mfa-ready | company | yes | not yet | components/sales/invoice-print.tsx |
| POST | `/c/{companyID}/sales/invoices/{invoiceID}/print` | mfa-ready | company | yes | not yet | components/sales/invoice-print.tsx |
| GET | `/c/{companyID}/sales/orders` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/orders/form.tsx |
| POST | `/c/{companyID}/sales/orders` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/orders/form.tsx |
| GET | `/c/{companyID}/sales/orders/export` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx |
| GET | `/c/{companyID}/sales/orders/items` | mfa-ready | company | yes | not yet | none found |
| GET | `/c/{companyID}/sales/orders/options` | mfa-ready | company | yes | not yet | none found |
| GET | `/c/{companyID}/sales/orders/parties` | mfa-ready | company | yes | not yet | none found |
| DELETE | `/c/{companyID}/sales/orders/{orderID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx |
| GET | `/c/{companyID}/sales/orders/{orderID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx |
| PUT | `/c/{companyID}/sales/orders/{orderID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx |
| POST | `/c/{companyID}/sales/orders/{orderID}/approve` | mfa-ready | company | yes | not yet | components/orders/detail.tsx, components/orders/form.tsx |
| POST | `/c/{companyID}/sales/orders/{orderID}/cancel` | mfa-ready | company | yes | not yet | components/orders/detail.tsx |
| POST | `/c/{companyID}/sales/orders/{orderID}/convert` | mfa-ready | company | yes | not yet | components/orders/detail.tsx |
| GET | `/c/{companyID}/sales/orders/{orderID}/print` | mfa-ready | company | yes | not yet | none found |
| GET | `/c/{companyID}/sales/quotations` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/orders/form.tsx |
| POST | `/c/{companyID}/sales/quotations` | mfa-ready | company | yes | not yet | lib/documents.ts, lib/hr.ts, components/orders/form.tsx |
| GET | `/c/{companyID}/sales/quotations/export` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx |
| GET | `/c/{companyID}/sales/quotations/items` | mfa-ready | company | yes | not yet | none found |
| GET | `/c/{companyID}/sales/quotations/options` | mfa-ready | company | yes | not yet | none found |
| GET | `/c/{companyID}/sales/quotations/parties` | mfa-ready | company | yes | not yet | none found |
| DELETE | `/c/{companyID}/sales/quotations/{orderID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx |
| GET | `/c/{companyID}/sales/quotations/{orderID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx |
| PUT | `/c/{companyID}/sales/quotations/{orderID}` | mfa-ready | company | yes | not yet | components/notes/list.tsx, components/orders/list.tsx, components/documents/import-dialog.tsx |
| POST | `/c/{companyID}/sales/quotations/{orderID}/approve` | mfa-ready | company | yes | not yet | components/orders/detail.tsx, components/orders/form.tsx |
| POST | `/c/{companyID}/sales/quotations/{orderID}/cancel` | mfa-ready | company | yes | not yet | components/orders/detail.tsx |
| POST | `/c/{companyID}/sales/quotations/{orderID}/convert` | mfa-ready | company | yes | not yet | components/orders/detail.tsx |
| GET | `/c/{companyID}/sales/quotations/{orderID}/print` | mfa-ready | company | yes | not yet | none found |
| GET | `/g/{groupID}/masters` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/manufacturers` | mfa-ready | group | yes | not yet | none found |
| POST | `/g/{groupID}/masters/manufacturers` | mfa-ready | group | yes | not yet | none found |
| PUT | `/g/{groupID}/masters/manufacturers/{entryID}` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/manufacturers/{entryID}/history` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/packing-sizes` | mfa-ready | group | yes | not yet | none found |
| POST | `/g/{groupID}/masters/packing-sizes` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/packing-sizes/units` | mfa-ready | group | yes | not yet | none found |
| PUT | `/g/{groupID}/masters/packing-sizes/{entryID}` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/packing-sizes/{entryID}/history` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/product-categories` | mfa-ready | group | yes | not yet | none found |
| POST | `/g/{groupID}/masters/product-categories` | mfa-ready | group | yes | not yet | none found |
| PUT | `/g/{groupID}/masters/product-categories/{entryID}` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/product-categories/{entryID}/history` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/product-groups` | mfa-ready | group | yes | not yet | none found |
| POST | `/g/{groupID}/masters/product-groups` | mfa-ready | group | yes | not yet | none found |
| PUT | `/g/{groupID}/masters/product-groups/{entryID}` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/product-groups/{entryID}/history` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/product-sub-groups` | mfa-ready | group | yes | not yet | none found |
| POST | `/g/{groupID}/masters/product-sub-groups` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/product-sub-groups/parents` | mfa-ready | group | yes | not yet | none found |
| PUT | `/g/{groupID}/masters/product-sub-groups/{entryID}` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/product-sub-groups/{entryID}/history` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/products` | mfa-ready | group | yes | not yet | none found |
| POST | `/g/{groupID}/masters/products` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/products/attributes` | mfa-ready | group | yes | not yet | none found |
| POST | `/g/{groupID}/masters/products/attributes` | mfa-ready | group | yes | not yet | none found |
| PUT | `/g/{groupID}/masters/products/attributes/{attributeID}` | mfa-ready | group | yes | not yet | none found |
| PUT | `/g/{groupID}/masters/products/attributes/{attributeID}/values/{valueID}` | mfa-ready | group | yes | not yet | components/masters/refcat.tsx |
| GET | `/g/{groupID}/masters/products/choices` | mfa-ready | group | yes | not yet | none found |
| PUT | `/g/{groupID}/masters/products/{productID}` | mfa-ready | group | yes | not yet | none found |
| POST | `/g/{groupID}/masters/products/{productID}/approve` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/products/{productID}/attributes` | mfa-ready | group | yes | not yet | none found |
| PUT | `/g/{groupID}/masters/products/{productID}/attributes` | mfa-ready | group | yes | not yet | none found |
| PUT | `/g/{groupID}/masters/products/{productID}/billing` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/products/{productID}/codes` | mfa-ready | group | yes | not yet | none found |
| POST | `/g/{groupID}/masters/products/{productID}/codes` | mfa-ready | group | yes | not yet | none found |
| PUT | `/g/{groupID}/masters/products/{productID}/codes/{codeID}` | mfa-ready | group | yes | not yet | components/masters/refcat.tsx |
| GET | `/g/{groupID}/masters/products/{productID}/history` | mfa-ready | group | yes | not yet | none found |
| POST | `/g/{groupID}/masters/products/{productID}/reject` | mfa-ready | group | yes | not yet | none found |
| POST | `/g/{groupID}/masters/products/{productID}/submit` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/products/{productID}/units` | mfa-ready | group | yes | not yet | none found |
| POST | `/g/{groupID}/masters/products/{productID}/units` | mfa-ready | group | yes | not yet | none found |
| PUT | `/g/{groupID}/masters/products/{productID}/units/{unitID}` | mfa-ready | group | yes | not yet | components/masters/refcat.tsx |
| GET | `/g/{groupID}/masters/ref` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/ref/adjustment-reasons` | mfa-ready | group | yes | not yet | none found |
| POST | `/g/{groupID}/masters/ref/adjustment-reasons` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/ref/adjustment-reasons/export` | mfa-ready | group | yes | not yet | components/masters/refcat.tsx |
| GET | `/g/{groupID}/masters/ref/adjustment-reasons/lookalikes` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/ref/adjustment-reasons/parents` | mfa-ready | group | yes | not yet | none found |
| DELETE | `/g/{groupID}/masters/ref/adjustment-reasons/{entryID}` | mfa-ready | group | yes | not yet | components/masters/refcat.tsx |
| PUT | `/g/{groupID}/masters/ref/adjustment-reasons/{entryID}` | mfa-ready | group | yes | not yet | components/masters/refcat.tsx |
| GET | `/g/{groupID}/masters/ref/adjustment-reasons/{entryID}/history` | mfa-ready | group | yes | not yet | none found |
| POST | `/g/{groupID}/masters/ref/adjustment-reasons/{entryID}/restore` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/ref/bank-branches` | mfa-ready | group | yes | not yet | none found |
| POST | `/g/{groupID}/masters/ref/bank-branches` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/ref/bank-branches/export` | mfa-ready | group | yes | not yet | components/masters/refcat.tsx |
| GET | `/g/{groupID}/masters/ref/bank-branches/lookalikes` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/ref/bank-branches/parents` | mfa-ready | group | yes | not yet | none found |
| DELETE | `/g/{groupID}/masters/ref/bank-branches/{entryID}` | mfa-ready | group | yes | not yet | components/masters/refcat.tsx |
| PUT | `/g/{groupID}/masters/ref/bank-branches/{entryID}` | mfa-ready | group | yes | not yet | components/masters/refcat.tsx |
| GET | `/g/{groupID}/masters/ref/bank-branches/{entryID}/history` | mfa-ready | group | yes | not yet | none found |
| POST | `/g/{groupID}/masters/ref/bank-branches/{entryID}/restore` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/ref/banks` | mfa-ready | group | yes | not yet | none found |
| POST | `/g/{groupID}/masters/ref/banks` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/ref/banks/export` | mfa-ready | group | yes | not yet | components/masters/refcat.tsx |
| GET | `/g/{groupID}/masters/ref/banks/lookalikes` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/ref/banks/parents` | mfa-ready | group | yes | not yet | none found |
| DELETE | `/g/{groupID}/masters/ref/banks/{entryID}` | mfa-ready | group | yes | not yet | components/masters/refcat.tsx |
| PUT | `/g/{groupID}/masters/ref/banks/{entryID}` | mfa-ready | group | yes | not yet | components/masters/refcat.tsx |
| GET | `/g/{groupID}/masters/ref/banks/{entryID}/history` | mfa-ready | group | yes | not yet | none found |
| POST | `/g/{groupID}/masters/ref/banks/{entryID}/restore` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/ref/blocks` | mfa-ready | group | yes | not yet | none found |
| POST | `/g/{groupID}/masters/ref/blocks` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/ref/blocks/export` | mfa-ready | group | yes | not yet | components/masters/refcat.tsx |
| GET | `/g/{groupID}/masters/ref/blocks/lookalikes` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/ref/blocks/parents` | mfa-ready | group | yes | not yet | none found |
| DELETE | `/g/{groupID}/masters/ref/blocks/{entryID}` | mfa-ready | group | yes | not yet | components/masters/refcat.tsx |
| PUT | `/g/{groupID}/masters/ref/blocks/{entryID}` | mfa-ready | group | yes | not yet | components/masters/refcat.tsx |
| GET | `/g/{groupID}/masters/ref/blocks/{entryID}/history` | mfa-ready | group | yes | not yet | none found |
| POST | `/g/{groupID}/masters/ref/blocks/{entryID}/restore` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/ref/brands` | mfa-ready | group | yes | not yet | none found |
| POST | `/g/{groupID}/masters/ref/brands` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/ref/brands/export` | mfa-ready | group | yes | not yet | components/masters/refcat.tsx |
| GET | `/g/{groupID}/masters/ref/brands/lookalikes` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/ref/brands/parents` | mfa-ready | group | yes | not yet | none found |
| DELETE | `/g/{groupID}/masters/ref/brands/{entryID}` | mfa-ready | group | yes | not yet | components/masters/refcat.tsx |
| PUT | `/g/{groupID}/masters/ref/brands/{entryID}` | mfa-ready | group | yes | not yet | components/masters/refcat.tsx |
| GET | `/g/{groupID}/masters/ref/brands/{entryID}/history` | mfa-ready | group | yes | not yet | none found |
| POST | `/g/{groupID}/masters/ref/brands/{entryID}/restore` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/ref/countries` | mfa-ready | group | yes | not yet | none found |
| POST | `/g/{groupID}/masters/ref/countries` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/ref/countries/export` | mfa-ready | group | yes | not yet | components/masters/refcat.tsx |
| GET | `/g/{groupID}/masters/ref/countries/lookalikes` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/ref/countries/parents` | mfa-ready | group | yes | not yet | none found |
| DELETE | `/g/{groupID}/masters/ref/countries/{entryID}` | mfa-ready | group | yes | not yet | components/masters/refcat.tsx |
| PUT | `/g/{groupID}/masters/ref/countries/{entryID}` | mfa-ready | group | yes | not yet | components/masters/refcat.tsx |
| GET | `/g/{groupID}/masters/ref/countries/{entryID}/history` | mfa-ready | group | yes | not yet | none found |
| POST | `/g/{groupID}/masters/ref/countries/{entryID}/restore` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/ref/departments` | mfa-ready | group | yes | not yet | none found |
| POST | `/g/{groupID}/masters/ref/departments` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/ref/departments/export` | mfa-ready | group | yes | not yet | components/masters/refcat.tsx |
| GET | `/g/{groupID}/masters/ref/departments/lookalikes` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/ref/departments/parents` | mfa-ready | group | yes | not yet | none found |
| DELETE | `/g/{groupID}/masters/ref/departments/{entryID}` | mfa-ready | group | yes | not yet | components/masters/refcat.tsx |
| PUT | `/g/{groupID}/masters/ref/departments/{entryID}` | mfa-ready | group | yes | not yet | components/masters/refcat.tsx |
| GET | `/g/{groupID}/masters/ref/departments/{entryID}/history` | mfa-ready | group | yes | not yet | none found |
| POST | `/g/{groupID}/masters/ref/departments/{entryID}/restore` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/ref/designations` | mfa-ready | group | yes | not yet | none found |
| POST | `/g/{groupID}/masters/ref/designations` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/ref/designations/export` | mfa-ready | group | yes | not yet | components/masters/refcat.tsx |
| GET | `/g/{groupID}/masters/ref/designations/lookalikes` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/ref/designations/parents` | mfa-ready | group | yes | not yet | none found |
| DELETE | `/g/{groupID}/masters/ref/designations/{entryID}` | mfa-ready | group | yes | not yet | components/masters/refcat.tsx |
| PUT | `/g/{groupID}/masters/ref/designations/{entryID}` | mfa-ready | group | yes | not yet | components/masters/refcat.tsx |
| GET | `/g/{groupID}/masters/ref/designations/{entryID}/history` | mfa-ready | group | yes | not yet | none found |
| POST | `/g/{groupID}/masters/ref/designations/{entryID}/restore` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/ref/districts` | mfa-ready | group | yes | not yet | none found |
| POST | `/g/{groupID}/masters/ref/districts` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/ref/districts/export` | mfa-ready | group | yes | not yet | components/masters/refcat.tsx |
| GET | `/g/{groupID}/masters/ref/districts/lookalikes` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/ref/districts/parents` | mfa-ready | group | yes | not yet | none found |
| DELETE | `/g/{groupID}/masters/ref/districts/{entryID}` | mfa-ready | group | yes | not yet | components/masters/refcat.tsx |
| PUT | `/g/{groupID}/masters/ref/districts/{entryID}` | mfa-ready | group | yes | not yet | components/masters/refcat.tsx |
| GET | `/g/{groupID}/masters/ref/districts/{entryID}/history` | mfa-ready | group | yes | not yet | none found |
| POST | `/g/{groupID}/masters/ref/districts/{entryID}/restore` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/ref/hsn-sac` | mfa-ready | group | yes | not yet | none found |
| POST | `/g/{groupID}/masters/ref/hsn-sac` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/ref/hsn-sac/export` | mfa-ready | group | yes | not yet | components/masters/refcat.tsx |
| GET | `/g/{groupID}/masters/ref/hsn-sac/lookalikes` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/ref/hsn-sac/parents` | mfa-ready | group | yes | not yet | none found |
| DELETE | `/g/{groupID}/masters/ref/hsn-sac/{entryID}` | mfa-ready | group | yes | not yet | components/masters/refcat.tsx |
| PUT | `/g/{groupID}/masters/ref/hsn-sac/{entryID}` | mfa-ready | group | yes | not yet | components/masters/refcat.tsx |
| GET | `/g/{groupID}/masters/ref/hsn-sac/{entryID}/history` | mfa-ready | group | yes | not yet | none found |
| POST | `/g/{groupID}/masters/ref/hsn-sac/{entryID}/restore` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/ref/payment-modes` | mfa-ready | group | yes | not yet | none found |
| POST | `/g/{groupID}/masters/ref/payment-modes` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/ref/payment-modes/export` | mfa-ready | group | yes | not yet | components/masters/refcat.tsx |
| GET | `/g/{groupID}/masters/ref/payment-modes/lookalikes` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/ref/payment-modes/parents` | mfa-ready | group | yes | not yet | none found |
| DELETE | `/g/{groupID}/masters/ref/payment-modes/{entryID}` | mfa-ready | group | yes | not yet | components/masters/refcat.tsx |
| PUT | `/g/{groupID}/masters/ref/payment-modes/{entryID}` | mfa-ready | group | yes | not yet | components/masters/refcat.tsx |
| GET | `/g/{groupID}/masters/ref/payment-modes/{entryID}/history` | mfa-ready | group | yes | not yet | none found |
| POST | `/g/{groupID}/masters/ref/payment-modes/{entryID}/restore` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/ref/police-stations` | mfa-ready | group | yes | not yet | none found |
| POST | `/g/{groupID}/masters/ref/police-stations` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/ref/police-stations/export` | mfa-ready | group | yes | not yet | components/masters/refcat.tsx |
| GET | `/g/{groupID}/masters/ref/police-stations/lookalikes` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/ref/police-stations/parents` | mfa-ready | group | yes | not yet | none found |
| DELETE | `/g/{groupID}/masters/ref/police-stations/{entryID}` | mfa-ready | group | yes | not yet | components/masters/refcat.tsx |
| PUT | `/g/{groupID}/masters/ref/police-stations/{entryID}` | mfa-ready | group | yes | not yet | components/masters/refcat.tsx |
| GET | `/g/{groupID}/masters/ref/police-stations/{entryID}/history` | mfa-ready | group | yes | not yet | none found |
| POST | `/g/{groupID}/masters/ref/police-stations/{entryID}/restore` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/ref/post-offices` | mfa-ready | group | yes | not yet | none found |
| POST | `/g/{groupID}/masters/ref/post-offices` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/ref/post-offices/export` | mfa-ready | group | yes | not yet | components/masters/refcat.tsx |
| GET | `/g/{groupID}/masters/ref/post-offices/lookalikes` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/ref/post-offices/parents` | mfa-ready | group | yes | not yet | none found |
| DELETE | `/g/{groupID}/masters/ref/post-offices/{entryID}` | mfa-ready | group | yes | not yet | components/masters/refcat.tsx |
| PUT | `/g/{groupID}/masters/ref/post-offices/{entryID}` | mfa-ready | group | yes | not yet | components/masters/refcat.tsx |
| GET | `/g/{groupID}/masters/ref/post-offices/{entryID}/history` | mfa-ready | group | yes | not yet | none found |
| POST | `/g/{groupID}/masters/ref/post-offices/{entryID}/restore` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/ref/states` | mfa-ready | group | yes | not yet | none found |
| POST | `/g/{groupID}/masters/ref/states` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/ref/states/export` | mfa-ready | group | yes | not yet | components/masters/refcat.tsx |
| GET | `/g/{groupID}/masters/ref/states/lookalikes` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/ref/states/parents` | mfa-ready | group | yes | not yet | none found |
| DELETE | `/g/{groupID}/masters/ref/states/{entryID}` | mfa-ready | group | yes | not yet | components/masters/refcat.tsx |
| PUT | `/g/{groupID}/masters/ref/states/{entryID}` | mfa-ready | group | yes | not yet | components/masters/refcat.tsx |
| GET | `/g/{groupID}/masters/ref/states/{entryID}/history` | mfa-ready | group | yes | not yet | none found |
| POST | `/g/{groupID}/masters/ref/states/{entryID}/restore` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/ref/sub-districts` | mfa-ready | group | yes | not yet | none found |
| POST | `/g/{groupID}/masters/ref/sub-districts` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/ref/sub-districts/export` | mfa-ready | group | yes | not yet | components/masters/refcat.tsx |
| GET | `/g/{groupID}/masters/ref/sub-districts/lookalikes` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/ref/sub-districts/parents` | mfa-ready | group | yes | not yet | none found |
| DELETE | `/g/{groupID}/masters/ref/sub-districts/{entryID}` | mfa-ready | group | yes | not yet | components/masters/refcat.tsx |
| PUT | `/g/{groupID}/masters/ref/sub-districts/{entryID}` | mfa-ready | group | yes | not yet | components/masters/refcat.tsx |
| GET | `/g/{groupID}/masters/ref/sub-districts/{entryID}/history` | mfa-ready | group | yes | not yet | none found |
| POST | `/g/{groupID}/masters/ref/sub-districts/{entryID}/restore` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/ref/tcs-sections` | mfa-ready | group | yes | not yet | none found |
| POST | `/g/{groupID}/masters/ref/tcs-sections` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/ref/tcs-sections/export` | mfa-ready | group | yes | not yet | components/masters/refcat.tsx |
| GET | `/g/{groupID}/masters/ref/tcs-sections/lookalikes` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/ref/tcs-sections/parents` | mfa-ready | group | yes | not yet | none found |
| DELETE | `/g/{groupID}/masters/ref/tcs-sections/{entryID}` | mfa-ready | group | yes | not yet | components/masters/refcat.tsx |
| PUT | `/g/{groupID}/masters/ref/tcs-sections/{entryID}` | mfa-ready | group | yes | not yet | components/masters/refcat.tsx |
| GET | `/g/{groupID}/masters/ref/tcs-sections/{entryID}/history` | mfa-ready | group | yes | not yet | none found |
| POST | `/g/{groupID}/masters/ref/tcs-sections/{entryID}/restore` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/ref/tds-sections` | mfa-ready | group | yes | not yet | none found |
| POST | `/g/{groupID}/masters/ref/tds-sections` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/ref/tds-sections/export` | mfa-ready | group | yes | not yet | components/masters/refcat.tsx |
| GET | `/g/{groupID}/masters/ref/tds-sections/lookalikes` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/ref/tds-sections/parents` | mfa-ready | group | yes | not yet | none found |
| DELETE | `/g/{groupID}/masters/ref/tds-sections/{entryID}` | mfa-ready | group | yes | not yet | components/masters/refcat.tsx |
| PUT | `/g/{groupID}/masters/ref/tds-sections/{entryID}` | mfa-ready | group | yes | not yet | components/masters/refcat.tsx |
| GET | `/g/{groupID}/masters/ref/tds-sections/{entryID}/history` | mfa-ready | group | yes | not yet | none found |
| POST | `/g/{groupID}/masters/ref/tds-sections/{entryID}/restore` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/ref/towns` | mfa-ready | group | yes | not yet | none found |
| POST | `/g/{groupID}/masters/ref/towns` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/ref/towns/export` | mfa-ready | group | yes | not yet | components/masters/refcat.tsx |
| GET | `/g/{groupID}/masters/ref/towns/lookalikes` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/ref/towns/parents` | mfa-ready | group | yes | not yet | none found |
| DELETE | `/g/{groupID}/masters/ref/towns/{entryID}` | mfa-ready | group | yes | not yet | components/masters/refcat.tsx |
| PUT | `/g/{groupID}/masters/ref/towns/{entryID}` | mfa-ready | group | yes | not yet | components/masters/refcat.tsx |
| GET | `/g/{groupID}/masters/ref/towns/{entryID}/history` | mfa-ready | group | yes | not yet | none found |
| POST | `/g/{groupID}/masters/ref/towns/{entryID}/restore` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/ref/villages` | mfa-ready | group | yes | not yet | none found |
| POST | `/g/{groupID}/masters/ref/villages` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/ref/villages/export` | mfa-ready | group | yes | not yet | components/masters/refcat.tsx |
| GET | `/g/{groupID}/masters/ref/villages/lookalikes` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/ref/villages/parents` | mfa-ready | group | yes | not yet | none found |
| DELETE | `/g/{groupID}/masters/ref/villages/{entryID}` | mfa-ready | group | yes | not yet | components/masters/refcat.tsx |
| PUT | `/g/{groupID}/masters/ref/villages/{entryID}` | mfa-ready | group | yes | not yet | components/masters/refcat.tsx |
| GET | `/g/{groupID}/masters/ref/villages/{entryID}/history` | mfa-ready | group | yes | not yet | none found |
| POST | `/g/{groupID}/masters/ref/villages/{entryID}/restore` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/session` | mfa-ready | group | yes | not yet | app/g/[groupId]/layout.tsx |
| GET | `/g/{groupID}/masters/units` | mfa-ready | group | yes | not yet | none found |
| POST | `/g/{groupID}/masters/units` | mfa-ready | group | yes | not yet | none found |
| PUT | `/g/{groupID}/masters/units/{unitID}` | mfa-ready | group | yes | not yet | none found |
| GET | `/g/{groupID}/masters/units/{unitID}/history` | mfa-ready | group | yes | not yet | none found |
| GET | `/health` | public | none | in handler or none | health | lib/api.ts, lib/documents.ts |
| GET | `/health/live` | public | none | in handler or none | health.live | none found |
| GET | `/health/ready` | public | none | in handler or none | health.ready | none found |
| GET | `/me` | session | none | in handler or none | me | lib/api.ts, lib/documents.ts, app/(auth)/change-password/page.tsx, app/(auth)/login/login-form.tsx, app/(auth)/setup-two-step/page.tsx, lib/session.tsx |
| GET | `/me/mfa` | password-current | none | in handler or none | me.mfa | components/account/two-step.tsx |
| POST | `/me/mfa/disable` | password-current | none | in handler or none | me.mfa.disable | components/account/two-step.tsx |
| POST | `/me/mfa/enable` | password-current | none | in handler or none | me.mfa.enable | components/account/two-step.tsx |
| POST | `/me/mfa/recovery-codes` | password-current | none | in handler or none | me.mfa.recovery-codes | components/account/two-step.tsx |
| POST | `/me/mfa/setup` | password-current | none | in handler or none | me.mfa.setup | components/account/two-step.tsx |
| GET | `/me/navigation` | session | none | in handler or none | not yet | components/shell/context-selector.tsx |
| PUT | `/me/preferences` | session | none | in handler or none | me.preferences.put | lib/session.tsx |
| GET | `/me/sessions` | mfa-ready | none | in handler or none | me.sessions | components/views/account.tsx |
| DELETE | `/me/sessions/{sessionID}` | mfa-ready | none | in handler or none | me.sessions.delete | components/views/account.tsx |
<!-- apicontract:routes:end -->
