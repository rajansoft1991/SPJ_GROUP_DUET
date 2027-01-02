# Module ownership and dependencies (F12)

This page says which module owns each Go package, database table and frontend area of
SPJ_GROUP_DUET, which dependencies between modules are allowed, and how a new one is reviewed.
Owners are modules or technical responsibilities, not people. The source of truth is
`backend/internal/archcheck/ownership.json`; everything under "Generated" below comes from that
file, and a test fails when this page and the file differ.

## The check

`backend/internal/archcheck` reads the code and compares it with the ownership file:

- Go packages and their imports, from the source files (test files left out).
- Tables, by applying the Up part of every migration in order.
- SQL in Go string literals, in any letter case: `INSERT INTO`, `UPDATE`, `DELETE FROM`,
  `MERGE INTO` and every table in a `TRUNCATE` list are writes, `FROM` and `JOIN` are reads. A
  table may be bare or double-quoted, with or without `ONLY` and a bare or quoted `public.`
  schema. A literal that ends in a write keyword (`"update " + t`), or puts a format verb where
  the table goes (`fmt.Sprintf("UPDATE %s SET ...", t)`, `DELETE FROM "%s"`), builds its table at
  run time and marks a dynamic writer. `FOR UPDATE`, `FOR NO KEY UPDATE` and `ON CONFLICT ... DO
  UPDATE` name no table and are ignored; an `UPDATE %s` with no `SET` is taken for a message, not
  SQL.
- Every file under `frontend/src`.

Run it with `cd backend && go test ./internal/archcheck/`. CI runs it in the Backend job and
`scripts/ci/require-ran.sh` makes sure the boundary test ran. It needs no database.

It fails when:

1. A package, table or frontend file has no owner, or the file names one that no longer exists.
2. A package imports a package of another module and that module call is not listed.
3. A listed call goes up or sideways in the layer order (a module may only call a lower layer),
   or the module calls form a cycle.
4. A package reads a table of another module that is not listed for that pair of modules.
5. A package writes a table of another module without a listed exception with a reason.
6. A package builds the table of a write at run time and is not listed as a dynamic writer.
7. A listed call, read or exception is no longer used, so the file cannot keep stale permissions.

`TestCheckCatchesViolations` proves each failure on a small made-up project (a forbidden edge
between two business modules, an upward call, a cycle, unowned and stale entries, unreviewed
reads and writes) and that the permitted dependencies pass. `TestScanReadsSource` proves the
scanner on a made-up source tree. `TestScanWriteForms` runs real Go source through `Scan` and
`Check`: quoted, schema-qualified, lowercase, `ONLY`, `MERGE`, multi-table `TRUNCATE` (also when
only the second table is another module's) and dynamic writes by format verb or concatenation
each fail, and the same forms on the package's own table, reads, row locks, upserts and an error
message pass.

Limits of a static scan. It reads only string literals, one at a time. It does not see SQL that
is joined from several constants or variables (beyond the dynamic forms above), read from a file
or built by a query builder; a table in a schema other than `public`; a write made inside a
database function, trigger or rule; or SQL hidden in a comment inside the literal. A literal that
is not SQL but reads like a write to a known table (`"update branches"`) counts as a write.
Review covers what the scan cannot: a new way of building SQL, a new function or trigger that
writes another module's table, or a new schema needs the same reviewed entry in the ownership file.

## Layers and allowed calls

| Layer | Modules |
|---|---|
| 0 | platform (config, db, httpx, audit, mail, testdb) |
| 1 | shared libraries (tax, pdfdoc, csvimport) |
| 2 | identity and access (auth, authz, opscope) |
| 3 | shared engines: ledger engine, stock engine, GST e-invoice and e-way bill, shared masters |
| 4 | business modules: organisation setup, accounting, inventory and manufacturing, sales and POS, purchase, orders and notes, HR and payroll, reports |
| 5 | operations (backup, release, readiness, dbroles, seed, recovery, regression, archcheck) |
| 6 | API composition (`cmd/api`) |

Business modules do not import each other. When two business modules work together today they
do it through a shared engine (journals through the ledger engine, stock through the stock
engine) or through reviewed table reads and writes listed below.

## Shared interfaces

These are the reusable services a module should call instead of writing another module's tables:

- **platform:** `db` (pool, transactions), `httpx` (JSON, errors, request helpers), `audit`
  (audit trail), `config`, `mail`.
- **shared libraries:** `tax` (money, GST maths), `pdfdoc` (document PDFs), `csvimport`.
- **identity:** `auth` (session and principal), `authz` (permission and scope checks, approval
  limits), `opscope` (company, branch and business type selection for an entry).
- **ledger engine:** `ledger` posting, voiding and chart setup.
- **stock engine:** `stock` moves, FIFO layers, costing method and costs.
- **tax compliance:** `einvoice` settings and generation of e-invoices and e-way bills.
- **shared masters:** `masters` units of measure.

## Reviewing a cross-module dependency

1. Prefer a call to a shared interface above. A new import between two business modules is not
   allowed; move the shared part into an engine or platform package instead.
2. If a read or write of another module's table is still needed, add it to `ownership.json` in
   the same pull request: a read goes under `reads` with the exact tables, a write under
   `write_exceptions` (or `dynamic_writers`) with the reason.
3. The reviewer checks that the owning module's rules (validation, audit, posting) still hold
   for the new access, and that it widens no one's rights. The check then stops anyone adding the
   same kind of access without the same review.
4. Regenerate this page with
   `go test ./internal/archcheck/ -run TestModulesDocDiagram -update`.

## Existing exceptions and new violations

Everything listed in `ownership.json` when F12 drew the boundaries is an existing dependency and
is marked "Existing, reviewed at F12" where it is an exception. F12 changes no behaviour, so
these stay as they are. The ones worth fixing later are:

- Every document module writes `number_series` itself instead of through one numbering service.
- `admin` writes user and role tables directly; `finance` writes ledger tables directly.
- `orders` creates invoices and bills; `finance` and `notes` update invoice and bill balances;
  `stock` writes costs onto documents and the costing method onto `companies`.
- The recycle bin restores and purges rows of many modules through one table list.
- Shared engines and `identity` read business and organisation tables (posting sources and scope
  resolution).
- `seed` writes demo data across modules; it is for local setup only.

Anything that is not in the file is a new violation and fails CI.

## Generated

<!-- archcheck:diagram:begin -->
```mermaid
flowchart TD
  subgraph L6["Layer 6"]
    composition["API composition"]
  end
  subgraph L5["Layer 5"]
    operations["Operations"]
  end
  subgraph L4["Layer 4"]
    accounting["Accounting"]
    hr["HR and payroll"]
    inventory["Inventory and manufacturing"]
    organisation["Organisation setup"]
    purchase["Purchase"]
    reports["Reports"]
    sales["Sales and point of sale"]
    trade_documents["Orders and notes"]
  end
  subgraph L3["Layer 3"]
    ledger_engine["Ledger engine"]
    masters["Shared masters"]
    stock_engine["Stock engine"]
    tax_compliance["GST e-invoice and e-way bill"]
  end
  subgraph L2["Layer 2"]
    identity["Identity and access"]
  end
  subgraph L1["Layer 1"]
    shared_libraries["Shared libraries"]
  end
  subgraph L0["Layer 0"]
    client_shell["Client shell"]
    platform["Platform services"]
  end
  accounting --> identity
  accounting --> ledger_engine
  accounting --> masters
  accounting --> platform
  accounting --> shared_libraries
  accounting --> tax_compliance
  composition --> accounting
  composition --> hr
  composition --> identity
  composition --> inventory
  composition --> masters
  composition --> operations
  composition --> organisation
  composition --> platform
  composition --> purchase
  composition --> reports
  composition --> sales
  composition --> shared_libraries
  composition --> tax_compliance
  composition --> trade_documents
  hr --> identity
  hr --> ledger_engine
  hr --> platform
  hr --> shared_libraries
  identity --> platform
  inventory --> identity
  inventory --> ledger_engine
  inventory --> masters
  inventory --> platform
  inventory --> shared_libraries
  inventory --> stock_engine
  inventory --> tax_compliance
  ledger_engine --> platform
  ledger_engine --> shared_libraries
  masters --> identity
  masters --> platform
  masters --> shared_libraries
  masters --> shared_libraries
  operations --> identity
  operations --> ledger_engine
  operations --> masters
  operations --> platform
  operations --> shared_libraries
  operations --> stock_engine
  organisation --> identity
  organisation --> ledger_engine
  organisation --> platform
  organisation --> shared_libraries
  organisation --> stock_engine
  organisation --> tax_compliance
  purchase --> identity
  purchase --> ledger_engine
  purchase --> masters
  purchase --> platform
  purchase --> shared_libraries
  purchase --> stock_engine
  reports --> identity
  reports --> ledger_engine
  reports --> platform
  reports --> shared_libraries
  reports --> stock_engine
  sales --> identity
  sales --> ledger_engine
  sales --> masters
  sales --> platform
  sales --> shared_libraries
  sales --> stock_engine
  sales --> tax_compliance
  stock_engine --> platform
  stock_engine --> shared_libraries
  tax_compliance --> identity
  tax_compliance --> platform
  tax_compliance --> shared_libraries
  trade_documents --> identity
  trade_documents --> ledger_engine
  trade_documents --> masters
  trade_documents --> platform
  trade_documents --> shared_libraries
  trade_documents --> stock_engine
  trade_documents --> tax_compliance
```

### Ownership

**Client shell** (`client-shell`, layer 0). Frontend only: the app frame, navigation, menus, shared UI and document widgets, the API client and the test harness. Not part of the Go call graph.

- Go packages: none
- Tables: none
- Frontend: `app/c/[companyId]/[module]`, `app/c/[companyId]/dashboard`, `app/c/[companyId]/layout.tsx`, `app/c/[companyId]/operations`, `app/favicon.ico`, `app/g/[groupId]/layout.tsx`, `app/globals.css`, `app/layout.tsx`, `app/page.tsx`, `app/providers.test.tsx`, `app/providers.tsx`, `components/documents`, `components/entry-forms.test.tsx`, `components/request-identity.test.tsx`, `components/shell`, `components/ui`, `components/views`, `lib/api-year.test.ts`, `lib/api.ts`, `lib/documents.ts`, `lib/download.test.ts`, `lib/f21-decision-path.test.ts`, `lib/f27-audit-time.test.ts`, `lib/fields.test.ts`, `lib/fields.ts`, `lib/fiscal-year.test.ts`, `lib/fiscal-year.ts`, `lib/list-dates.test.ts`, `lib/list-dates.ts`, `lib/menu.ts`, `lib/modules-build.test.ts`, `lib/modules-build.ts`, `lib/navigation.test.ts`, `lib/navigation.ts`, `lib/period.test.ts`, `lib/period.ts`, `lib/request-identity.ts`, `lib/tax-rules.ts`, `lib/types.ts`, `lib/unsaved.ts`, `lib/use-document-title.ts`, `lib/utils.ts`, `test`

**Platform services** (`platform`, layer 0). Configuration, database access, HTTP helpers, audit trail, mail and the test database helper. Used by every module; knows no business rules.

- Go packages: `internal/audit`, `internal/category`, `internal/config`, `internal/db`, `internal/exportcap`, `internal/httpx`, `internal/idem`, `internal/mail`, `internal/testdb`
- Tables: `audit_log`, `group_request_keys`, `migration_checksums`, `migration_history_archive`, `request_keys`, `security_incidents`
- Frontend: `app/c/[companyId]/admin/audit`

**Shared libraries** (`shared-libraries`, layer 1). Pure helpers shared by modules: money and GST calculation, PDF layout, CSV import parsing and the identity-code rules (CODE-LOCK-01). No tables.

- Go packages: `internal/attach`, `internal/codes`, `internal/csvimport`, `internal/listcols`, `internal/modguard`, `internal/partysnap`, `internal/pdfdoc`, `internal/plugin`, `internal/tax`
- Tables: none
- Frontend: none

**Identity and access** (`identity`, layer 2). Sign-in, sessions, passwords, MFA, roles, permissions and the operational scope check (company, branch and business type selection).

- Go packages: `internal/auth`, `internal/authz`, `internal/f20matrix`, `internal/f22access`, `internal/listbranch`, `internal/navigation`, `internal/opscope`
- Tables: `actions`, `mfa_challenges`, `mfa_recovery_codes`, `password_history`, `password_reset_tokens`, `resource_actions`, `resources`, `role_approval_limits`, `role_assignment_types`, `role_assignments`, `role_permissions`, `roles`, `sessions`, `user_permission_overrides`, `users`
- Frontend: `app/(auth)/change-password`, `app/(auth)/forgot-password`, `app/(auth)/layout.tsx`, `app/(auth)/login`, `app/(auth)/reset-password`, `app/(auth)/setup-two-step`, `app/c/[companyId]/account`, `app/c/[companyId]/admin/roles`, `app/c/[companyId]/admin/users`, `app/select-company`, `components/account`, `components/auth`, `lib/context-steps.ts`, `lib/context-views.test.ts`, `lib/entry-context.test.tsx`, `lib/form-context.ts`, `lib/operational-context.ts`, `lib/password-policy.ts`, `lib/permissions.ts`, `lib/preference-defaults.ts`, `lib/preferences.tsx`, `lib/session-change.test.ts`, `lib/session-change.ts`, `lib/session.tsx`, `proxy.ts`

**Ledger engine** (`ledger-engine`, layer 3). Posts balanced journals for every module and keeps the chart of accounts and journal tables.

- Go packages: `internal/ledger`
- Tables: `accounts`, `journal_entries`, `journal_lines`
- Frontend: none

**Shared masters** (`masters`, layer 3). Group-wide master definitions, starting with units of measure.

- Go packages: `internal/masters`, `internal/places`, `internal/taxref`
- Tables: `company_ledger_scopes`, `cost_centres`, `geography_import_rows`, `geography_imports`, `godown_bins`, `godowns`, `group_ledgers`, `identity_attachments`, `manufacturers`, `packing_sizes`, `parties`, `party_addresses`, `party_aliases`, `party_contacts`, `party_gstins`, `product_attribute_choices`, `product_attribute_values`, `product_attributes`, `product_categories`, `product_codes`, `product_groups`, `product_manufacturer_packs`, `product_manufacturers`, `product_sub_groups`, `product_units`, `products`, `reference_entries`, `tax_reference_rules`, `units_of_measure`
- Frontend: `app/c/[companyId]/masters/geography-import/page.tsx`, `app/c/[companyId]/masters`, `app/g/[groupId]/masters/geography-import/page.tsx`, `app/g/[groupId]/masters/ledgers/page.tsx`, `app/g/[groupId]/masters/manufacturers/page.tsx`, `app/g/[groupId]/masters/packing-sizes/page.tsx`, `app/g/[groupId]/masters/page.tsx`, `app/g/[groupId]/masters/product-categories/page.tsx`, `app/g/[groupId]/masters/product-groups/page.tsx`, `app/g/[groupId]/masters/product-sub-groups/page.tsx`, `app/g/[groupId]/masters/products/page.tsx`, `app/g/[groupId]/masters/ref/[key]/page.tsx`, `app/g/[groupId]/masters/units/page.tsx`, `components/masters`, `components/places`, `lib/geography-applied.test.ts`, `lib/geography-applied.ts`, `lib/masters.ts`, `lib/refcat.ts`

**Stock engine** (`stock-engine`, layer 3). Records stock moves, FIFO layers and costs for every module that moves stock.

- Go packages: `internal/stock`
- Tables: `stock_costs`, `stock_layers`, `stock_moves`
- Frontend: none

**GST e-invoice and e-way bill** (`tax-compliance`, layer 3). E-invoice and e-way bill settings and records for sales and stock documents.

- Go packages: `internal/einvoice`
- Tables: `einvoice_settings`, `einvoices`, `ewaybill_settings`, `ewaybills`
- Frontend: `app/c/[companyId]/sales/einvoices`, `app/c/[companyId]/sales/ewaybills`, `components/einvoice`, `components/ewaybill`, `lib/einvoice.ts`, `lib/ewaybill.ts`

**Accounting** (`accounting`, layer 4). Payments and allocations, bank reconciliation, manual journals, account maintenance, fiscal closing and GST credit opening.

- Go packages: `internal/finance`
- Tables: `bank_account_operators`, `bank_clearances`, `bank_reconciliations`, `company_financial_years`, `company_number_series`, `expense_allocation_lines`, `expense_allocations`, `fiscal_closings`, `gst_correction_applications`, `gst_correction_operations`, `gst_correction_targets`, `gst_corrections`, `gst_credit_opening`, `gst_filings`, `payment_allocation_events`, `payment_allocations`, `payments`, `vat_regime`
- Frontend: `app/c/[companyId]/finance`, `components/finance`, `lib/finance.ts`

**HR and payroll** (`hr`, layer 4). Employees, attendance, leave and payroll.

- Go packages: `internal/f19rehearsal`, `internal/hr`
- Tables: `attendance`, `employees`, `leave_requests`, `leave_types`, `payroll_runs`, `payroll_settings`, `payslips`
- Frontend: `app/c/[companyId]/hr`, `app/c/[companyId]/payroll`, `components/hr`, `components/payroll`, `lib/hr.ts`

**Inventory and manufacturing** (`inventory`, layer 4). Items, stock levels, stock documents, bills of materials and production orders.

- Go packages: `internal/intercompany`, `internal/inventory`, `internal/manufacturing`, `internal/pump`
- Tables: `bom_lines`, `boms`, `godown_transfer_lines`, `godown_transfers`, `intercompany_pairs`, `item_branch_levels`, `items`, `pack_buckets`, `pack_conversions`, `production_order_lines`, `production_order_outputs`, `production_orders`, `pump_adjustments`, `pump_branches`, `pump_cash_handovers`, `pump_cash_lines`, `pump_claims`, `pump_complaints`, `pump_compliance`, `pump_counter_sales`, `pump_credit_slips`, `pump_customer_discounts`, `pump_customer_vehicles`, `pump_day_corrections`, `pump_day_meters`, `pump_day_rates`, `pump_day_tanks`, `pump_days`, `pump_delivery_attempts`, `pump_densities`, `pump_dips`, `pump_dispensers`, `pump_expense_items`, `pump_fleet_cards`, `pump_fleet_lines`, `pump_handover_requests`, `pump_loss_limits`, `pump_measure_checks`, `pump_mops`, `pump_nozzle_tanks`, `pump_nozzles`, `pump_opening_allocations`, `pump_order_amendments`, `pump_orders`, `pump_rate_readings`, `pump_rates`, `pump_reading_handovers`, `pump_readings`, `pump_receipts`, `pump_resolutions`, `pump_return_links`, `pump_settlements`, `pump_shift_bills`, `pump_shift_corrections`, `pump_shift_declared`, `pump_shifts`, `pump_staff_roles`, `pump_tank_allocations`, `pump_tank_charts`, `pump_tanks`, `pump_tenders`, `pump_trips`, `stock_doc_lines`, `stock_docs`
- Frontend: `app/c/[companyId]/inventory`, `app/c/[companyId]/manufacturing`, `app/c/[companyId]/pump`, `components/inventory`, `components/manufacturing`, `components/pump`, `components/stockpick`, `lib/inventory.ts`, `lib/manufacturing.ts`, `lib/menu-pump.ts`, `lib/negative-stock.ts`

**Organisation setup** (`organisation`, layer 4). The six levels (group, category, sub-category, type of business, company, branch/location), module applicability, document numbering, user and role administration screens and the recycle bin.

- Go packages: `internal/admin`, `internal/g7rehearsal`, `internal/moduleadmin`, `internal/recyclebin`
- Tables: `branch_business_types`, `branches`, `business_categories`, `business_category_modules`, `business_sub_categories`, `business_sub_category_modules`, `business_type_modules`, `business_types`, `companies`, `company_business_types`, `company_groups`, `company_modules`, `g7_branch_moves`, `g7_conversions`, `g7_owned`, `g7_review`, `g7_splits`, `locations`, `modules`, `negative_stock_exemptions`, `number_series`, `plugin_backup_checks`, `plugin_branches`, `plugin_installs`, `voucher_number_rewrites`
- Frontend: `app/c/[companyId]/admin`, `components/admin`, `lib/admin.ts`, `lib/codes.test.ts`, `lib/codes.ts`, `lib/recyclebin.ts`

**Purchase** (`purchase`, layer 4). Suppliers, goods receipts and purchase bills.

- Go packages: `internal/purchase`, `internal/receipts`
- Tables: `goods_receipt_lines`, `goods_receipts`, `purchase_bill_lines`, `purchase_bills`, `suppliers`
- Frontend: `app/c/[companyId]/purchase`, `components/purchase`, `components/receipts`, `lib/purchase.ts`, `lib/receipts.ts`

**Reports** (`reports`, layer 4). Read-only financial, GST, sales, purchase and inventory reports.

- Go packages: `internal/reports`, `internal/xlsx`
- Tables: none
- Frontend: `app/c/[companyId]/reports`, `components/reports`, `lib/reports.ts`

**Sales and point of sale** (`sales`, layer 4). Customers, sales invoices, document mail and point-of-sale sessions, sales and returns.

- Go packages: `internal/handling`, `internal/pos`, `internal/sales`
- Tables: `customers`, `delivery_challan_lines`, `delivery_challans`, `document_emails`, `handling_admin_charges`, `handling_branches`, `handling_challan_wagons`, `handling_challans`, `handling_claims`, `handling_contract_rates`, `handling_contracts`, `handling_distances`, `handling_distribution_godowns`, `handling_distributions`, `handling_gang_types`, `handling_gangs`, `handling_hire_bills`, `handling_job_expenses`, `handling_job_extras`, `handling_job_files`, `handling_job_rates`, `handling_jobs`, `handling_labour_bills`, `handling_labour_rates`, `handling_loads`, `handling_parties`, `handling_railway_charges`, `handling_rake_lookups`, `handling_rake_papers`, `handling_rake_products`, `handling_services`, `handling_sites`, `handling_transporters`, `handling_truck_rates`, `handling_unloads`, `handling_vehicles`, `handling_wagons`, `pos_return_lines`, `pos_returns`, `pos_sale_lines`, `pos_sales`, `pos_sessions`, `sales_invoice_lines`, `sales_invoices`
- Frontend: `app/c/[companyId]/handling`, `app/c/[companyId]/pos`, `app/c/[companyId]/sales`, `components/handling`, `components/pos`, `components/sales`, `lib/menu-handling.test.ts`, `lib/menu-handling.ts`, `lib/pos-money.test.ts`, `lib/pos-receipt-parity.test.tsx`, `lib/pos-refund.test.ts`, `lib/pos.ts`, `lib/sales.ts`

**Orders and notes** (`trade-documents`, layer 4). Quotations, sales and purchase orders, and credit and debit notes against sales and purchase documents.

- Go packages: `internal/notes`, `internal/orders`
- Tables: `note_lines`, `notes`, `order_lines`, `orders`
- Frontend: `app/c/[companyId]/purchase/debit-notes`, `app/c/[companyId]/purchase/orders`, `app/c/[companyId]/sales/credit-notes`, `app/c/[companyId]/sales/orders`, `app/c/[companyId]/sales/quotations`, `components/notes`, `components/orders`, `lib/notes.ts`, `lib/orders.ts`

**Operations** (`operations`, layer 5). Backup and restore, release and upgrade checks, readiness, database roles, demo seed data, recovery and regression evidence, and this boundary check.

- Go packages: `cmd/petrodemo`, `internal/apicontract`, `internal/archcheck`, `internal/backup`, `internal/dbroles`, `internal/readiness`, `internal/recovery`, `internal/regression`, `internal/release`, `internal/sampleyard`, `internal/seed`
- Tables: `demo_installations`, `release_log`, `release_state`, `restore_pending`, `yard_notes`
- Frontend: `app/c/[companyId]/admin/backups`, `lib/backup.test.ts`, `lib/backup.ts`

**API composition** (`composition`, layer 6). The API binary: wires every module's handlers into the versioned router.

- Go packages: `cmd/api`
- Tables: none
- Frontend: none

### Allowed calls (Go imports between modules)

| From | To | For |
|---|---|---|
| accounting | masters | T40: dated GST and TDS references resolved on the document's date |
| trade-documents | masters | T40: dated GST and TDS references resolved on the document's date |
| sales | masters | T40: dated GST and TDS references resolved on the document's date |
| purchase | masters | T40: dated GST and TDS references resolved on the document's date |
| accounting | identity | sign-in, permission and operational scope checks |
| accounting | ledger-engine | journal posting |
| accounting | platform | database, HTTP, configuration and audit helpers |
| accounting | shared-libraries | money and GST maths, PDF and CSV helpers |
| accounting | tax-compliance | e-invoice and e-way bill settings and generation |
| composition | accounting | mounts the module's HTTP handlers |
| composition | hr | mounts the module's HTTP handlers |
| composition | identity | mounts the module's HTTP handlers |
| composition | inventory | mounts the module's HTTP handlers |
| composition | masters | mounts the module's HTTP handlers |
| composition | operations | health, readiness and backup handlers |
| composition | organisation | mounts the module's HTTP handlers |
| composition | platform | mounts the module's HTTP handlers |
| composition | purchase | mounts the module's HTTP handlers |
| composition | reports | mounts the module's HTTP handlers |
| composition | sales | mounts the module's HTTP handlers |
| composition | tax-compliance | mounts the module's HTTP handlers |
| composition | trade-documents | mounts the module's HTTP handlers |
| hr | identity | sign-in, permission and operational scope checks |
| hr | ledger-engine | journal posting |
| hr | platform | database, HTTP, configuration and audit helpers |
| hr | shared-libraries | money and GST maths, PDF and CSV helpers |
| identity | platform | database, HTTP, configuration and audit helpers |
| inventory | identity | sign-in, permission and operational scope checks |
| inventory | ledger-engine | journal posting |
| inventory | masters | unit of measure lookups |
| inventory | platform | database, HTTP, configuration and audit helpers |
| inventory | shared-libraries | money and GST maths, PDF and CSV helpers |
| inventory | stock-engine | stock moves and costing |
| inventory | tax-compliance | e-invoice and e-way bill settings and generation |
| ledger-engine | platform | database, HTTP, configuration and audit helpers |
| ledger-engine | shared-libraries | money and GST maths, PDF and CSV helpers |
| masters | identity | sign-in, permission and operational scope checks |
| masters | platform | database, HTTP, configuration and audit helpers |
| masters | shared-libraries | identity photo and paper checks |
| operations | identity | backup handlers' permission checks and demo users |
| operations | ledger-engine | release backfill and demo chart of accounts |
| operations | masters | demo seed data |
| operations | platform | database, HTTP, configuration and audit helpers |
| operations | shared-libraries | money and GST maths, PDF and CSV helpers |
| operations | stock-engine | release backfill and demo stock adjustments |
| organisation | identity | sign-in, permission and operational scope checks |
| organisation | ledger-engine | recycle restore of a draft voucher checks the closed-year lock |
| organisation | platform | database, HTTP, configuration and audit helpers |
| organisation | shared-libraries | money and GST maths, PDF and CSV helpers |
| organisation | stock-engine | company costing method setting (stock.SetCostingMethod) |
| organisation | tax-compliance | company e-invoice and e-way bill settings screen |
| purchase | identity | sign-in, permission and operational scope checks |
| purchase | ledger-engine | journal posting |
| purchase | platform | database, HTTP, configuration and audit helpers |
| purchase | shared-libraries | money and GST maths, PDF and CSV helpers |
| purchase | stock-engine | stock moves and costing |
| reports | identity | sign-in, permission and operational scope checks |
| reports | ledger-engine | what approved refund vouchers paid back from an advance, for receivable and payable ageing (DUET-FIX 03) |
| reports | platform | database, HTTP, configuration and audit helpers |
| reports | shared-libraries | money and GST maths, PDF and CSV helpers |
| reports | stock-engine | stock moves and costing |
| sales | identity | sign-in, permission and operational scope checks |
| sales | ledger-engine | journal posting |
| sales | platform | database, HTTP, configuration and audit helpers |
| sales | shared-libraries | money and GST maths, PDF and CSV helpers |
| sales | stock-engine | stock moves and costing |
| sales | tax-compliance | e-invoice and e-way bill settings and generation |
| stock-engine | platform | database, HTTP, configuration and audit helpers |
| stock-engine | shared-libraries | money and GST maths, PDF and CSV helpers |
| tax-compliance | identity | sign-in, permission and operational scope checks |
| tax-compliance | platform | database, HTTP, configuration and audit helpers |
| tax-compliance | shared-libraries | money and GST maths, PDF and CSV helpers |
| trade-documents | identity | sign-in, permission and operational scope checks |
| trade-documents | ledger-engine | journal posting |
| trade-documents | platform | database, HTTP, configuration and audit helpers |
| trade-documents | shared-libraries | money and GST maths, PDF and CSV helpers |
| trade-documents | stock-engine | stock moves and costing |
| trade-documents | tax-compliance | e-invoice and e-way bill settings and generation |
| masters | shared-libraries | PM-01: GST rate list and HSN pattern for group products |
| composition | shared-libraries | Duet D3: mounts the plug-in business modules this build carries |

### Allowed reads of another module's tables

| From | To | Tables | For |
|---|---|---|---|
| masters | accounting | fiscal_closings, gst_filings | T40: a dated tax reference cannot change a closed year or a filed GST period |
| inventory | masters | godowns | Cursor #122: godown stock and godown transfer name the Duet godown masters |
| stock-engine | masters | godowns | Cursor #122: a stock move placed in a godown checks the godown master |
| masters | ledger-engine | accounts | Duet D2.6: the company account linked to a group ledger |
| platform | organisation | companies, number_series | F36 read-only baseline: company, branch and numbering counters |
| platform | ledger-engine | journal_entries, journal_lines | F36 read-only baseline: posted balances and journal sources |
| platform | stock-engine | stock_moves | F36 read-only baseline: stock quantity and move sources |
| platform | sales | pos_returns, pos_sales, pos_sessions, sales_invoices | F36 read-only baseline: invoice and POS source links |
| platform | purchase | goods_receipts, purchase_bills | F36 read-only baseline: bill and goods-receipt source links |
| platform | inventory | production_orders, stock_docs | F36 read-only baseline: stock document and production source links |
| platform | accounting | fiscal_closings, payments | F36 read-only baseline: payment and closing source links |
| platform | trade-documents | notes | F36 read-only baseline: note source links |
| platform | hr | payroll_runs | F36 read-only baseline: payroll source links |
| accounting | hr | payroll_runs | party balances, allocations and GST credit from source documents |
| accounting | identity | role_assignments, users | user names on documents and audit views, and the users who may operate a bank account |
| accounting | inventory | items, production_orders, stock_doc_lines, stock_docs | party balances, allocations and GST credit from source documents |
| accounting | ledger-engine | accounts, journal_entries, journal_lines | journal and account balances |
| accounting | organisation | branches, companies, voucher_number_rewrites | company, branch and business type context |
| accounting | purchase | goods_receipts, purchase_bill_lines, purchase_bills, suppliers | party balances, allocations and GST credit from source documents |
| accounting | sales | customers, pos_return_lines, pos_returns, pos_sale_lines, pos_sales, pos_sessions, sales_invoice_lines, sales_invoices | party balances, allocations and GST credit from source documents |
| accounting | trade-documents | note_lines, notes, orders | party balances, allocations and GST credit from source documents; posted orders in the Day Book |
| hr | identity | users | user names on documents and audit views |
| hr | masters | reference_entries | employee form suggests active department and designation names from the group catalogues |
| hr | ledger-engine | journal_entries | journal and account balances |
| hr | organisation | branches, companies | company, branch and business type context |
| identity | organisation | branch_business_types, branches, business_categories, business_sub_categories, business_types, companies, company_business_types, company_groups, locations, modules | scope resolution: grants by group, category, sub-category, type, company and branch; branch locations for operational view 08 |
| inventory | identity | role_assignments, users | user names on documents and audit views, and who may take a pump shift's cash |
| inventory | ledger-engine | accounts, journal_entries, journal_lines | journal and account balances |
| inventory | organisation | branches, business_types, companies, plugin_branches, voucher_number_rewrites | company, branch and business type context |
| inventory | stock-engine | stock_costs, stock_layers, stock_moves | stock quantities and costs |
| ledger-engine | accounting | company_financial_years, fiscal_closings, payment_allocations, payments | posting sources: reads the documents it turns into journals |
| ledger-engine | hr | payroll_runs, payslips | posting sources: reads the documents it turns into journals |
| ledger-engine | inventory | items, production_orders, stock_doc_lines, stock_docs | posting sources: reads the documents it turns into journals |
| ledger-engine | organisation | branches, companies | company, branch and business type context |
| ledger-engine | purchase | goods_receipt_lines, goods_receipts, purchase_bill_lines, purchase_bills | posting sources: reads the documents it turns into journals |
| ledger-engine | sales | pos_return_lines, pos_returns, pos_sale_lines, pos_sales, pos_sessions, delivery_challans, sales_invoice_lines, sales_invoices | posting sources: reads the documents it turns into journals |
| ledger-engine | stock-engine | stock_moves | posting sources: reads the documents it turns into journals |
| ledger-engine | trade-documents | note_lines, notes | posting sources: reads the documents it turns into journals |
| platform | identity | users | B05 F27: a security alert names the user an incident is about |
| masters | identity | actions, resources, role_assignments, role_permissions, users | who may edit shared masters |
| masters | inventory | items | units in use by items before a unit is closed; a used HSN cannot go to the recycle bin |
| masters | hr | employees | a used department or designation cannot go to the recycle bin |
| masters | ledger-engine | journal_entries, journal_lines | PARTY-03: a party's posted balance per linked account, company by company, for users who may read that company's ledgers |
| masters | organisation | branches, companies, company_groups | company, branch and business type context |
| masters | platform | audit_log | audit history |
| masters | purchase | suppliers | PARTY-02/03: a company's suppliers offered for and linked to a group party, and their balances |
| masters | sales | customers | PARTY-02/03: a company's customers offered for and linked to a group party, and their balances |
| operations | identity | actions, resource_actions, resources, roles, users | user names on documents and audit views |
| operations | inventory | boms, items, stock_docs, pump_days, pump_nozzles, pump_orders, pump_resolutions, pump_tanks, pump_tenders | release backfill and demo seed checks |
| operations | ledger-engine | accounts, journal_entries | release backfill and demo seed checks |
| operations | organisation | branches, business_categories, business_sub_categories, business_types, companies, company_groups, locations, modules, plugin_branches, plugin_installs | company, branch and business type context |
| operations | purchase | suppliers | release backfill and demo seed checks |
| operations | stock-engine | stock_moves | release backfill and demo seed checks |
| organisation | accounting | payments | read-only voucher rewrite preflight |
| organisation | hr | payroll_runs | read-only voucher rewrite preflight |
| organisation | identity | actions, password_reset_tokens, resource_actions, resources, role_approval_limits, role_assignment_types, role_assignments, role_permissions, roles, user_permission_overrides, users | user and role administration screens |
| organisation | inventory | boms, items, production_orders, stock_docs | recycle bin lists deleted documents and masters |
| organisation | ledger-engine | journal_entries | read-only voucher rewrite preflight |
| organisation | platform | audit_log | audit history |
| organisation | purchase | goods_receipts, purchase_bills | recycle bin lists deleted documents and masters |
| organisation | sales | pos_returns, pos_sales, pos_sessions, sales_invoices | recycle bin lists deleted documents and masters |
| organisation | trade-documents | notes, orders | recycle bin lists deleted documents and masters |
| purchase | identity | users | user names on documents and audit views |
| purchase | inventory | items | item details and stock documents |
| purchase | organisation | branches, business_types, companies, voucher_number_rewrites | company, branch and business type context |
| purchase | trade-documents | order_lines, orders | goods receipts and bills created from purchase orders |
| reports | accounting | payment_allocations, payments | receipts and payments not set against bills, for receivable and payable ageing |
| reports | inventory | item_branch_levels, items | report data |
| reports | ledger-engine | accounts, journal_entries | report data |
| reports | organisation | branches, business_types, companies | company, branch and business type context |
| reports | sales | sales_invoices | report data |
| reports | stock-engine | stock_moves | report data |
| reports | trade-documents | note_lines, notes | report data |
| sales | identity | users | user names on documents and audit views |
| sales | inventory | items | item details and stock documents |
| stock-engine | inventory | godown_transfer_lines, godown_transfers, item_branch_levels, items, production_order_lines, production_order_outputs, production_orders, stock_doc_lines, stock_docs | stock sources: reads the documents it turns into stock moves |
| stock-engine | organisation | branch_business_types, branches, companies, negative_stock_exemptions | company, branch and business type context |
| stock-engine | purchase | goods_receipt_lines, goods_receipts, purchase_bill_lines, purchase_bills | stock sources: reads the documents it turns into stock moves |
| stock-engine | sales | pos_return_lines, pos_returns, pos_sale_lines, pos_sales, delivery_challan_lines, delivery_challans, sales_invoice_lines, sales_invoices | stock sources: reads the documents it turns into stock moves |
| stock-engine | trade-documents | note_lines, notes | stock sources: reads the documents it turns into stock moves |
| tax-compliance | identity | users | user names on documents and audit views |
| tax-compliance | inventory | items, stock_doc_lines, stock_docs | source documents for e-invoices and e-way bills |
| tax-compliance | organisation | branches, companies | company, branch and business type context |
| tax-compliance | sales | customers, pos_sale_lines, pos_sales, sales_invoice_lines, sales_invoices | source documents for e-invoices and e-way bills |
| tax-compliance | trade-documents | note_lines, notes | source documents for e-invoices and e-way bills |
| trade-documents | identity | users | user names on documents and audit views |
| trade-documents | inventory | items | item details and stock documents |
| trade-documents | organisation | branches, business_types, companies, voucher_number_rewrites | company, branch and business type context |
| trade-documents | purchase | goods_receipt_lines, goods_receipts, purchase_bills | order conversion and notes against invoices and bills |
| trade-documents | sales | sales_invoices | order conversion and notes against invoices and bills |
| inventory | masters | packing_sizes, products, units_of_measure | PM-01: the group product an item is linked to |
| stock-engine | masters | packing_sizes, products | loose-sale hold reads the linked product and its packing size |
| stock-engine | inventory | pack_buckets | loose-sale hold reads the confirmed packed quantity |
| reports | accounting | payment_allocation_events | earlier ageing reads dated allocation events |
| hr | masters | identity_attachments | employee papers use the shared identity attachment table |
| inventory | sales | customers, sales_invoice_lines, sales_invoices | Duet D3: the Fixed Pump counts approved sales invoice lines toward a shift once, and bills its summary sales to the branch's cash party |
| inventory | accounting | payment_allocations, payments | Duet D3: a closed Fixed Pump shift shows the receipt each cash, UPI or card tender posted as; taking back a closed shift reads its receipts' allocations (adapter C-REV-1) |
| inventory | hr | employees | Duet D3: a Fuel station shift charges a cash shortage or an employee payment to an employee of the company |
| inventory | purchase | purchase_bill_lines, purchase_bills, suppliers | Duet D3 (demo): a fuel station tanker receipt is recorded against an approved purchase bill line, and Payment Made names the party (supplier) paid |
| shared-libraries | organisation | companies, modules, plugin_branches, plugin_installs | Duet D3: the plug-in module registry reads and records which modules are installed; the module state check under its lock reads company modules and branch switches |
| shared-libraries | platform | migration_checksums, migration_history_archive | Duet D3: the plug-in registry adopts a demo database from an earlier Duet build (its registry record at an older number, by file name and checksum) |
| operations | hr | employees | Duet D3 Petroleum demo tool (cmd/petrodemo): checks a synthetic _demo database stands where the walkthrough needs it |
| operations | accounting | payments | Duet D3 Petroleum demo tool (cmd/petrodemo): checks a synthetic _demo database stands where the walkthrough needs it |
| shared-libraries | identity | actions, resources | Common #131 plug-in registry: Install adds a business module's screens and actions to the catalogue (internal/plugin is shared so business modules can register on it) |
| operations | sales | customers, handling_jobs, sales_invoices | release backfill and demo seed checks |
| sales | ledger-engine | accounts, journal_entries | journal and account balances |
| sales | organisation | branches, business_types, companies, plugin_branches, voucher_number_rewrites | company, branch and business type context |
| sales | purchase | purchase_bills, suppliers | H&T (local demo): gang, truck and railway expense bills and their party ledgers |
| sales | tax-compliance | ewaybill_settings | H&T (local demo): the company's e-way bill limit for trucks and deliveries |
| sales | accounting | payment_allocations, payments | H&T (local demo): gang weekly settlement lists the Common payments allocated to each gang wage bill |
| sales | masters | manufacturers, packing_sizes, parties, party_addresses, party_contacts, reference_entries, units_of_measure | Duet H&T Rack Receive: a rake product line names the item master's manufacturer and pack, and its alternate quantity (MT) comes from the pack's weight unit; the Rack Movement party pickers read a linked group Party's code, PAN, current address (State, District, Block, PIN from the geography catalogue) and main contact, PAN and contact only with the Party master's view right |

### Existing cross-module writes (reviewed exceptions)

| Package | Table | Owner | Reason |
|---|---|---|---|
| internal/masters | accounts | ledger-engine | Duet D2.6: opening a group ledger in a company links, or once makes, the company account that carries its postings (accounts.group_ledger_id), in the same transaction as the company's choice; the ledger engine keeps every posting rule. |
| internal/seed | company_financial_years | accounting | Demo seed starts the demo companies' financial years before it posts demo documents. A real first setup starts no year. |
| internal/plugin | resources | identity | Installing a business module adds its screens to the identity catalogue; identity still decides every right. |
| internal/plugin | resource_actions | identity | Installing a business module adds the actions of its screens; a module switch still grants none of them. |
| internal/admin | role_approval_limits | identity | User and role administration screens write identity tables directly; identity keeps the rules that read them (auth, authz). Existing, reviewed at F12. |
| internal/admin | role_assignment_types | identity | B05 F24: the grant screen stores the types that narrow a company or branch grant, in the same transaction as the grant; identity keeps the rules that read them (authz). |
| internal/admin | role_assignments | identity | User and role administration screens write identity tables directly; identity keeps the rules that read them (auth, authz). Existing, reviewed at F12. |
| internal/admin | role_permissions | identity | User and role administration screens write identity tables directly; identity keeps the rules that read them (auth, authz). Existing, reviewed at F12. |
| internal/admin | roles | identity | User and role administration screens write identity tables directly; identity keeps the rules that read them (auth, authz). Existing, reviewed at F12. |
| internal/admin | user_permission_overrides | identity | User and role administration screens write identity tables directly; identity keeps the rules that read them (auth, authz). Existing, reviewed at F12. |
| internal/admin | users | identity | User and role administration screens write identity tables directly; identity keeps the rules that read them (auth, authz). Existing, reviewed at F12. |
| internal/finance | accounts | ledger-engine | Manual journals, voiding and account maintenance write the ledger tables directly instead of through the ledger engine. Existing, reviewed at F12. |
| internal/finance | journal_entries | ledger-engine | Manual journals, voiding and account maintenance write the ledger tables directly instead of through the ledger engine. Existing, reviewed at F12. |
| internal/finance | journal_lines | ledger-engine | Manual journals, voiding and account maintenance write the ledger tables directly instead of through the ledger engine. Existing, reviewed at F12. |
| internal/orders | sales_invoices | sales | Converting an order creates the invoice or bill in the same transaction. Existing, reviewed at F12. |
| internal/orders | sales_invoice_lines | sales | Converting an order creates the invoice or bill in the same transaction. Existing, reviewed at F12. |
| internal/orders | purchase_bills | purchase | Converting an order creates the invoice or bill in the same transaction. Existing, reviewed at F12. |
| internal/orders | purchase_bill_lines | purchase | Converting an order creates the invoice or bill in the same transaction. Existing, reviewed at F12. |
| internal/stock | companies | organisation | Costing method change (stock.SetCostingMethod) updates companies.costing_method. Existing, reviewed at F12. |
| internal/stock | production_orders | inventory | Costing writes computed unit costs back onto stock and production documents. Existing, reviewed at F12. |
| internal/stock | production_order_lines | inventory | Costing writes computed unit costs back onto stock and production documents. Existing, reviewed at F12. |
| internal/stock | production_order_outputs | inventory | Costing writes computed unit costs back onto stock and production documents. Existing, reviewed at F12. |
| internal/stock | stock_doc_lines | inventory | Costing writes computed unit costs back onto stock and production documents. Existing, reviewed at F12. |
| internal/finance | number_series | organisation | Shared numbering table owned by organisation; each module reserves its own document numbers in the same transaction. Existing pattern, reviewed at F12. |
| internal/hr | number_series | organisation | Shared numbering table owned by organisation; each module reserves its own document numbers in the same transaction. Existing pattern, reviewed at F12. |
| internal/inventory | number_series | organisation | Shared numbering table owned by organisation; each module reserves its own document numbers in the same transaction. Existing pattern, reviewed at F12. |
| internal/manufacturing | number_series | organisation | Shared numbering table owned by organisation; each module reserves its own document numbers in the same transaction. Existing pattern, reviewed at F12. |
| internal/notes | number_series | organisation | Shared numbering table owned by organisation; each module reserves its own document numbers in the same transaction. Existing pattern, reviewed at F12. |
| internal/orders | number_series | organisation | Shared numbering table owned by organisation; each module reserves its own document numbers in the same transaction. Existing pattern, reviewed at F12. |
| internal/pump | sales_invoices | sales | Duet D3 (Rajan, 27 Dec): closing a Fixed Pump shift posts each authorised summary sale as an approved sales invoice to the branch's cash party in the same transaction, numbered in the shared sales invoice series; the stock and ledger engines keep every posting rule. A tender receipt raises amount_paid on the invoices it settles. |
| internal/pump | sales_invoice_lines | sales | Duet D3 (Rajan, 27 Dec): closing a Fixed Pump shift posts each authorised summary sale as an approved sales invoice to the branch's cash party in the same transaction, numbered in the shared sales invoice series; the stock and ledger engines keep every posting rule. |
| internal/pos | number_series | organisation | Shared numbering table owned by organisation; each module reserves its own document numbers in the same transaction. Existing pattern, reviewed at F12. |
| internal/purchase | number_series | organisation | Shared numbering table owned by organisation; each module reserves its own document numbers in the same transaction. Existing pattern, reviewed at F12. |
| internal/receipts | number_series | organisation | Shared numbering table owned by organisation; each module reserves its own document numbers in the same transaction. Existing pattern, reviewed at F12. |
| internal/sales | number_series | organisation | Shared numbering table owned by organisation; each module reserves its own document numbers in the same transaction. Existing pattern, reviewed at F12. |
| internal/seed | audit_log | platform | Demo seed data for local setup only; never run on a live database. Existing, reviewed at F12. |
| internal/seed | bom_lines | inventory | Demo seed data for local setup only; never run on a live database. Existing, reviewed at F12. |
| internal/seed | boms | inventory | Demo seed data for local setup only; never run on a live database. Existing, reviewed at F12. |
| internal/seed | branches | organisation | Demo seed data for local setup only; never run on a live database. Existing, reviewed at F12. |
| internal/seed | business_categories | organisation | Demo seed data for local setup only; never run on a live database. Existing, reviewed at F12. |
| internal/seed | business_category_modules | organisation | Demo seed data for local setup only; never run on a live database. Existing, reviewed at F12. |
| internal/seed | business_sub_categories | organisation | Demo seed data for local setup only; never run on a live database. Existing, reviewed at F12. |
| internal/seed | business_type_modules | organisation | Demo seed data for local setup only; never run on a live database. Existing, reviewed at F12. |
| internal/seed | business_types | organisation | Demo seed data for local setup only; never run on a live database. Existing, reviewed at F12. |
| internal/seed | companies | organisation | Demo seed data for local setup only; never run on a live database. Existing, reviewed at F12. |
| internal/seed | company_business_types | organisation | Demo seed data for local setup only; never run on a live database. Existing, reviewed at F12. |
| internal/seed | company_groups | organisation | Demo seed data for local setup only; never run on a live database. Existing, reviewed at F12. |
| internal/seed | customers | sales | Demo seed data for local setup only; never run on a live database. Existing, reviewed at F12. |
| internal/seed | items | inventory | Demo seed data for local setup only; never run on a live database. Existing, reviewed at F12. |
| internal/seed | journal_entries | ledger-engine | Demo seed data for local setup only; never run on a live database. Existing, reviewed at F12. |
| internal/seed | journal_lines | ledger-engine | Demo seed data for local setup only; never run on a live database. Existing, reviewed at F12. |
| internal/seed | locations | organisation | Demo seed data for local setup only; never run on a live database. Existing, reviewed at F12. |
| internal/seed | number_series | organisation | Demo seed data for local setup only; never run on a live database. Existing, reviewed at F12. |
| internal/pump | number_series | organisation | Shared numbering table owned by organisation; each module reserves its own document numbers in the same transaction. Duet D3: the Fixed Pump numbers the summary sale invoices and dip stock adjustments it posts. |
| internal/pump | payments | accounting | Duet D3 (Rajan, 27 Dec): closing a Fixed Pump shift posts each cash, UPI and card tender as an approved receipt from the summary sale party, allocated to the shift's summary sale invoices, in the same transaction; the ledger engine keeps every posting rule (ledger.Payment). |
| internal/pump | payment_allocations | accounting | Duet D3 (Rajan, 27 Dec): closing a Fixed Pump shift posts each cash, UPI and card tender as an approved receipt from the summary sale party, allocated to the shift's summary sale invoices, in the same transaction; the ledger engine keeps every posting rule (ledger.Payment). |
| internal/pump | payment_allocation_events | accounting | Duet D3 (Rajan, 27 Dec): closing a Fixed Pump shift posts each cash, UPI and card tender as an approved receipt from the summary sale party, allocated to the shift's summary sale invoices, in the same transaction; the ledger engine keeps every posting rule (ledger.Payment). |
| internal/seed | production_order_lines | inventory | Demo seed data for local setup only; never run on a live database. Existing, reviewed at F12. |
| internal/seed | production_orders | inventory | Demo seed data for local setup only; never run on a live database. Existing, reviewed at F12. |
| internal/seed | role_assignments | identity | Demo seed data for local setup only; never run on a live database. Existing, reviewed at F12. |
| internal/seed | role_permissions | identity | Demo seed data for local setup only; never run on a live database. Existing, reviewed at F12. |
| internal/seed | roles | identity | Demo seed data for local setup only; never run on a live database. Existing, reviewed at F12. |
| internal/seed | stock_doc_lines | inventory | Demo seed data for local setup only; never run on a live database. Existing, reviewed at F12. |
| internal/seed | stock_docs | inventory | Demo seed data for local setup only; never run on a live database. Existing, reviewed at F12. |
| internal/seed | suppliers | purchase | Demo seed data for local setup only; never run on a live database. Existing, reviewed at F12. |
| internal/seed | users | identity | Demo seed data for local setup only; never run on a live database. Existing, reviewed at F12. |
| internal/hr | identity_attachments | masters | Employee papers use the same identity attachment table as parties. The file check stays in shared attach. |
| internal/masters | items | inventory | PM-01: linking a company item to a group product sets items.product_id and the item's name in one audited step; inventory keeps the item rules and refuses identity changes of a linked item (items.go). |
| internal/masters | customers | sales | PARTY-02/05: linking a company customer to a group party sets customers.party_id, and making one from a party inserts it with the party's name and registration, each in one audited step; sales keeps every customer rule, and a trigger keeps a linked customer's GSTIN carrying the party's PAN. |
| internal/masters | suppliers | purchase | PARTY-02/05: linking a company supplier to a group party sets suppliers.party_id, and making one from a party inserts it with the party's name, PAN and registration, each in one audited step; purchase keeps every supplier rule, and a trigger keeps a linked supplier's GSTIN carrying the party's PAN. |
| internal/plugin | audit_log | platform | Duet D3: adopting an earlier Duet demo database records one module.legacy_adopted audit row in the same transaction |
| internal/plugin | migration_checksums | platform | Duet D3: adopting an earlier Duet demo database moves its old version 104 checksum to migration_history_archive (nothing else) |
| internal/plugin | migration_history_archive | platform | Duet D3: adopting an earlier Duet demo database archives its old version 104 migration record with the reason |
| cmd/petrodemo | branch_business_types | organisation | Duet D3 Petroleum demo stage (cmd/petrodemo stage): synthetic fuel company, branches, roles, users and employees on a development database whose name ends in _demo, as the Common demo seed does; never runs elsewhere. |
| cmd/petrodemo | branches | organisation | Duet D3 Petroleum demo stage (cmd/petrodemo stage): synthetic fuel company, branches, roles, users and employees on a development database whose name ends in _demo, as the Common demo seed does; never runs elsewhere. |
| cmd/petrodemo | business_categories | organisation | Duet D3 Petroleum demo stage (cmd/petrodemo stage): synthetic fuel company, branches, roles, users and employees on a development database whose name ends in _demo, as the Common demo seed does; never runs elsewhere. |
| cmd/petrodemo | business_category_modules | organisation | Duet D3 Petroleum demo stage (cmd/petrodemo stage): synthetic fuel company, branches, roles, users and employees on a development database whose name ends in _demo, as the Common demo seed does; never runs elsewhere. |
| cmd/petrodemo | business_sub_categories | organisation | Duet D3 Petroleum demo stage (cmd/petrodemo stage): synthetic fuel company, branches, roles, users and employees on a development database whose name ends in _demo, as the Common demo seed does; never runs elsewhere. |
| cmd/petrodemo | business_types | organisation | Duet D3 Petroleum demo stage (cmd/petrodemo stage): synthetic fuel company, branches, roles, users and employees on a development database whose name ends in _demo, as the Common demo seed does; never runs elsewhere. |
| cmd/petrodemo | companies | organisation | Duet D3 Petroleum demo stage (cmd/petrodemo stage): synthetic fuel company, branches, roles, users and employees on a development database whose name ends in _demo, as the Common demo seed does; never runs elsewhere. |
| cmd/petrodemo | company_business_types | organisation | Duet D3 Petroleum demo stage (cmd/petrodemo stage): synthetic fuel company, branches, roles, users and employees on a development database whose name ends in _demo, as the Common demo seed does; never runs elsewhere. |
| cmd/petrodemo | company_financial_years | accounting | Duet D3 Petroleum demo stage (cmd/petrodemo stage): synthetic fuel company, branches, roles, users and employees on a development database whose name ends in _demo, as the Common demo seed does; never runs elsewhere. |
| cmd/petrodemo | company_modules | organisation | Duet D3 Petroleum demo stage (cmd/petrodemo stage): synthetic fuel company, branches, roles, users and employees on a development database whose name ends in _demo, as the Common demo seed does; never runs elsewhere. |
| cmd/petrodemo | employees | hr | Duet D3 Petroleum demo stage (cmd/petrodemo stage): synthetic fuel company, branches, roles, users and employees on a development database whose name ends in _demo, as the Common demo seed does; never runs elsewhere. |
| cmd/petrodemo | locations | organisation | Duet D3 Petroleum demo stage (cmd/petrodemo stage): synthetic fuel company, branches, roles, users and employees on a development database whose name ends in _demo, as the Common demo seed does; never runs elsewhere. |
| cmd/petrodemo | role_assignments | identity | Duet D3 Petroleum demo stage (cmd/petrodemo stage): synthetic fuel company, branches, roles, users and employees on a development database whose name ends in _demo, as the Common demo seed does; never runs elsewhere. |
| cmd/petrodemo | role_permissions | identity | Duet D3 Petroleum demo stage (cmd/petrodemo stage): synthetic fuel company, branches, roles, users and employees on a development database whose name ends in _demo, as the Common demo seed does; never runs elsewhere. |
| cmd/petrodemo | roles | identity | Duet D3 Petroleum demo stage (cmd/petrodemo stage): synthetic fuel company, branches, roles, users and employees on a development database whose name ends in _demo, as the Common demo seed does; never runs elsewhere. |
| cmd/petrodemo | users | identity | Duet D3 Petroleum demo stage (cmd/petrodemo stage): synthetic fuel company, branches, roles, users and employees on a development database whose name ends in _demo, as the Common demo seed does; never runs elsewhere. |
| internal/plugin | company_modules | organisation | Common #131: Install and reinstall leave every company off until an admin turns the module on; a new company is held off |
| internal/plugin | modules | organisation | Common #131: Install puts the business module's row in the module list |
| internal/plugin | plugin_installs | organisation | Common #131 and Duet: Install and Remove change the module's install state; the release step marks a module with its own schema installed once it has applied that schema |
| internal/handling | number_series | organisation | Shared numbering table owned by organisation; each module reserves its own document numbers in the same transaction. Handling services (local demo): billing a closed rake numbers its sales invoice in the shared series. |
| internal/handling | purchase_bills | purchase | H&T (local demo, Handling & Transporting): closing a rake books gang wages and truck hire, and a railway demurrage or wharfage entry books its charge, as purchase bills to the party's ledger, inserted and posted in the same transaction through the shared ledger and stock engines as the purchase module does. |
| internal/handling | purchase_bill_lines | purchase | H&T (local demo, Handling & Transporting): closing a rake books gang wages and truck hire, and a railway demurrage or wharfage entry books its charge, as purchase bills to the party's ledger, inserted and posted in the same transaction through the shared ledger and stock engines as the purchase module does. |
| cmd/petrodemo | manufacturers | masters | H&T demo walkthrough (synthetic data only): seeds one synthetic manufacturer, 50 kg bag and approved cement product for the Rack Receive product line, as the product tests do; never run on a real database. |
| cmd/petrodemo | packing_sizes | masters | H&T demo walkthrough (synthetic data only): seeds one synthetic manufacturer, 50 kg bag and approved cement product for the Rack Receive product line, as the product tests do; never run on a real database. |
| cmd/petrodemo | product_groups | masters | H&T demo walkthrough (synthetic data only): seeds one synthetic manufacturer, 50 kg bag and approved cement product for the Rack Receive product line, as the product tests do; never run on a real database. |
| cmd/petrodemo | products | masters | H&T demo walkthrough (synthetic data only): seeds one synthetic manufacturer, 50 kg bag and approved cement product for the Rack Receive product line, as the product tests do; never run on a real database. |
| cmd/petrodemo | parties | masters | H&T demo walkthrough (synthetic data only): seeds approved synthetic group Parties for the Rack Movement party pickers to link, as the party tests do; their addresses and contacts go through the Party master API; never run on a real database. |

### Writes whose table is chosen at run time

| Package | Table | Owner | Reason |
|---|---|---|---|
| internal/admin | business_categories | organisation | One handler serves the three classification levels and their module lists; the table comes from a fixed map in group.go and recyclebin.go. Same module. |
| internal/admin | business_sub_categories | organisation | One handler serves the three classification levels and their module lists; the table comes from a fixed map in group.go and recyclebin.go. Same module. |
| internal/admin | business_types | organisation | One handler serves the three classification levels and their module lists; the table comes from a fixed map in group.go and recyclebin.go. Same module. |
| internal/admin | business_category_modules | organisation | One handler serves the three classification levels and their module lists; the table comes from a fixed map in group.go and recyclebin.go. Same module. |
| internal/admin | business_sub_category_modules | organisation | One handler serves the three classification levels and their module lists; the table comes from a fixed map in group.go and recyclebin.go. Same module. |
| internal/admin | business_type_modules | organisation | One handler serves the three classification levels and their module lists; the table comes from a fixed map in group.go and recyclebin.go. Same module. |
| internal/admin | locations | organisation | One handler serves the three classification levels and their module lists; the table comes from a fixed map in group.go and recyclebin.go. Same module. |
| internal/finance | sales_invoices | sales | Payment allocation updates amount_paid on the invoice or bill; the table comes from a fixed map in payments.go. Existing cross-module write, reviewed at F12. |
| internal/finance | purchase_bills | purchase | Payment allocation updates amount_paid on the invoice or bill; the table comes from a fixed map in payments.go. Existing cross-module write, reviewed at F12. |
| internal/notes | sales_invoices | sales | A note updates amount_credited on the invoice or bill it is against; the table comes from the note kind. Existing cross-module write, reviewed at F12. |
| internal/notes | purchase_bills | purchase | A note updates amount_credited on the invoice or bill it is against; the table comes from the note kind. Existing cross-module write, reviewed at F12. |
| internal/recyclebin | orders | trade-documents | Restore and purge of deleted records; the table comes from the fixed kinds list in recyclebin.go. Existing cross-module write, reviewed at F12. |
| internal/recyclebin | sales_invoices | sales | Restore and purge of deleted records; the table comes from the fixed kinds list in recyclebin.go. Existing cross-module write, reviewed at F12. |
| internal/recyclebin | notes | trade-documents | Restore and purge of deleted records; the table comes from the fixed kinds list in recyclebin.go. Existing cross-module write, reviewed at F12. |
| internal/recyclebin | goods_receipts | purchase | Restore and purge of deleted records; the table comes from the fixed kinds list in recyclebin.go. Existing cross-module write, reviewed at F12. |
| internal/recyclebin | purchase_bills | purchase | Restore and purge of deleted records; the table comes from the fixed kinds list in recyclebin.go. Existing cross-module write, reviewed at F12. |
| internal/recyclebin | payments | accounting | Restore and purge of deleted records; the table comes from the fixed kinds list in recyclebin.go. Existing cross-module write, reviewed at F12. |
| internal/recyclebin | journal_entries | ledger-engine | Restore and purge of deleted records; the table comes from the fixed kinds list in recyclebin.go. Existing cross-module write, reviewed at F12. |
| internal/recyclebin | stock_docs | inventory | Restore and purge of deleted records; the table comes from the fixed kinds list in recyclebin.go. Existing cross-module write, reviewed at F12. |
| internal/recyclebin | payroll_runs | hr | Restore and purge of deleted records; the table comes from the fixed kinds list in recyclebin.go. Existing cross-module write, reviewed at F12. |
| internal/recyclebin | production_orders | inventory | Restore and purge of deleted records; the table comes from the fixed kinds list in recyclebin.go. Existing cross-module write, reviewed at F12. |
| internal/recyclebin | customers | sales | Restore and purge of deleted records; the table comes from the fixed kinds list in recyclebin.go. Existing cross-module write, reviewed at F12. |
| internal/recyclebin | suppliers | purchase | Restore and purge of deleted records; the table comes from the fixed kinds list in recyclebin.go. Existing cross-module write, reviewed at F12. |
| internal/recyclebin | items | inventory | Restore and purge of deleted records; the table comes from the fixed kinds list in recyclebin.go. Existing cross-module write, reviewed at F12. |
| internal/recyclebin | accounts | ledger-engine | Restore and purge of deleted records; the table comes from the fixed kinds list in recyclebin.go. Existing cross-module write, reviewed at F12. |
| internal/recyclebin | boms | inventory | Restore and purge of deleted records; the table comes from the fixed kinds list in recyclebin.go. Existing cross-module write, reviewed at F12. |
| internal/recyclebin | roles | identity | Restore and purge of deleted records; the table comes from the fixed kinds list in recyclebin.go. Existing cross-module write, reviewed at F12. |
<!-- archcheck:diagram:end -->
