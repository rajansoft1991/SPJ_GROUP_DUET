# SPJ_GROUP_DUET: Master completion register (MASTER-01)

Status: register and plan only. Nothing in this file has been built unless its status says so. No data, database
ownership, posting logic, permission grant, OPERATIONAL_SCOPE or rollout setting was changed by MASTER-01.

The six locked levels (Group > Business Category > Business Sub-Category > Type of Business > Company > Branch/Location)
are not changed here. Rajan's decisions G1 to G7 and the Head Office rule stand as written in `docs/ARCHITECTURE.md`.

## 1. How to read this register

- **One row per master.** IDs are stable (MR-<category>-<number>); never reuse an ID.
- **Evidence** names the code or table as it is on `main` today, so anyone can check the status.
- **Classification**
  - *Reusable definition*: the same thing for every company in a group (a Party, an Item, a Unit). Target owner: the group.
  - *Company fact* / *Operational fact*: true only for one company, branch or period (opening balance, price, credit limit, tank). Target owner: that company.
  - *Reference data*: lists set by law or a portal (GST state codes, GST rates, HSN, TDS sections). Read-only for most users.
  - *Org record*: one of the six levels.
  - *Setting*: options of a company.
- **Scope**: *Actual* = what the server does today. *Target* = where it should live after the plan in section 5.
- **Access (target)**: MD = right on the master in the Master Dashboard (new resources, added only by MASTER-02 with
  Rajan's approval); AP = Admin Panel (group administrator); CO = today's company right, unchanged.
- **Priority**: P0 first, P4 last.
- **No financial year in a master's identity.** A Party, Item or Ledger is the same across years; only facts such as
  opening balances or price lists carry dates or a year.
- **The group is the privacy boundary.** Nothing is shared between groups.

## 2. Statuses

| Status | Meaning |
| --- | --- |
| Complete and verified | Built, in use, with automated tests on `main` |
| Partial | Something exists, but fields, scope or a screen is missing (the gap is named in Evidence) |
| Missing | Nothing exists yet |
| Planned | Designed or decided, build waiting (for example in a PR under review) |
| Blocked | Needs a separate approval from Rajan before any work |
| Covered elsewhere | Handled well enough by another screen or by an official fixed list; no separate master needed now |

## 3. Counts

| Category | Complete and verified | Partial | Missing | Planned | Blocked | Covered elsewhere | Total |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| Organisation and system | 4 | 3 | 0 | 1 | 0 | 0 | 8 |
| Party | 0 | 2 | 6 | 0 | 0 | 0 | 8 |
| Products and items | 0 | 1 | 7 | 0 | 0 | 0 | 8 |
| Accounting and banking | 0 | 4 | 1 | 0 | 0 | 0 | 5 |
| Tax and geography | 0 | 4 | 3 | 0 | 0 | 1 | 8 |
| Inventory and logistics | 0 | 1 | 2 | 0 | 0 | 2 | 5 |
| Commercial | 0 | 3 | 3 | 0 | 0 | 0 | 6 |
| People and production | 0 | 3 | 4 | 0 | 0 | 2 | 9 |
| Business-specific (one path per business category, later) | 0 | 0 | 15 | 0 | 0 | 0 | 15 |
| Universal data transition | 0 | 0 | 0 | 0 | 1 | 0 | 1 |
| **All** | **4** | **21** | **41** | **1** | **1** | **5** | **73** |

## 4. Register

### 4.1 Organisation and system

The six locked levels are not changed by this register.

| ID | Master | Purpose | Evidence (code today) | Classification | Actual scope | Target scope | Key fields | Depends on | Affected screens | Access (target) | Priority | Proposed PR | Acceptance tests | Status |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| MR-ORG-01 | Group of companies | Privacy boundary; owns every universal master | `company_groups`; Group Business > Group; group admin tests | Org record | Group | Group (unchanged) | name, code | - | Group Business | AP: group admin | - | - | Existing admin tests | Complete and verified |
| MR-ORG-02 | Business category, sub-category, type | Classification levels 2-4 | `business_categories`, `business_sub_categories`, `business_types`; Group Business pages; ARCHITECTURE.md | Org record | Group | Group (unchanged) | code, name, parent, modules | ORG-01 | Group Business, selector | AP: group admin | - | - | Existing tests | Complete and verified |
| MR-ORG-03 | Company | Legal entity; accounts stay separate per company | `companies` (legal_name, short_name, tax_id, base_currency, fiscal_year_start, costing_method); no address, state, PAN or contact fields | Org record | Group | Group | + registered address, state, PAN, GSTIN per registration, contacts | ORG-01 | Group Companies, Company | AP | P2 | MASTER-06 | Address and state saved; reports unchanged | Partial |
| MR-ORG-04 | Branch / location | Where work happens; one company's own record (G7) | `branches` + group-level `locations` (old shared design still running); `branches.gstin`, `kind` | Org record | Company branch on a group location | Company-owned location (G7), no sync between companies | code, name, address, GSTIN, kind, business types | ORG-03 | Branches, Group Branches, selector | AP / CO admin.branch | P2 | Separate ORG PR (needs approval) | Two companies at one address stay independent | Planned |
| MR-ORG-05 | Head Office (optional) | At most one active HO, only by explicit choice | PR 33 (ORG-01) merged 15 Dec: migration `00038_one_head_office.sql`, `backend/internal/admin/headoffice*_test.go`, `frontend/src/components/admin/head-office.test.tsx` | Org record | Company | Company (unchanged) | head office choice per company | ORG-04 | Branches | CO admin.branch | - | - | PR 33 tests | Complete and verified |
| MR-ORG-06 | Financial year and periods | Year-end closing and locking; never part of a master's identity | `companies.fiscal_year_start`, `fiscal_closings`; no FY or period master | Setting | Company | Company | start month, closed periods, lock dates | ORG-03 | Year-end closing, all vouchers | CO finance.closing | P2 | MASTER-06 | Closed period refuses posting; masters unaffected by FY | Partial |
| MR-ORG-07 | Document number series | Voucher numbering per company, branch, document, FY | `number_series` counters only; no prefix/format screen | Setting | Company + branch + FY | Company + branch + FY | prefix, padding, next number, reset rule | ORG-04, ORG-06 | All vouchers | CO admin.company | P3 | MASTER-06 | Format change never renumbers saved documents | Partial |
| MR-ORG-08 | Users, roles, permissions, approval limits | Who may do what, where | `users`, `roles`, `role_permissions`, `role_assignments`, `role_approval_limits`, overrides; admin pages and tests | Access | Company (+ branch/type scope) | Unchanged; master rights added by MASTER-02 | role, resource, action, scope | ORG-01..04 | Users, Roles | CO admin.user / admin.role | - | - | Existing tests | Complete and verified |

### 4.2 Party

Target: one Party identity per group with roles (customer, supplier, transporter, agent...). Company-specific facts (opening balance, credit limit, ledger link) stay per company.

| ID | Master | Purpose | Evidence (code today) | Classification | Actual scope | Target scope | Key fields | Depends on | Affected screens | Access (target) | Priority | Proposed PR | Acceptance tests | Status |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| MR-PTY-01 | Party (one identity, many roles) | Stop entering the same business twice as customer and supplier | None: `customers` and `suppliers` are separate company-scoped tables | Reusable definition | - | Group | legal name, trade name, PAN, GSTINs, roles, status | MASTER-02, TAX-01 | Customers, Suppliers, all vouchers | MD master.party | P1 | MASTER-04 | Same PAN never duplicated in a group; roles added without a copy | Missing |
| MR-PTY-02 | Customer role | Selling terms | `customers` (code, name, gstin, state_code, address, email, phone, credit_days); no PAN, credit limit, price list | Reusable definition + company facts | Company | Group identity + company terms | credit days, credit limit, price list, ledger | PTY-01 | Customers, invoices, orders, receipts | MD master.party; CO sales.customer | P1 | MASTER-04 | Existing invoices keep their customer after mapping | Partial |
| MR-PTY-03 | Supplier role | Buying terms | `suppliers` (as customers + pan) | Reusable definition + company facts | Company | Group identity + company terms | payment days, TDS section, ledger | PTY-01, TAX-04 | Suppliers, bills, POs, payments | MD master.party; CO purchase.supplier | P1 | MASTER-04 | Existing bills keep their supplier after mapping | Partial |
| MR-PTY-04 | Party addresses and contacts | Several bill-to / ship-to addresses and people | One `address` jsonb per customer/supplier; orders keep a free `party` jsonb | Reusable definition | Company | Group | type, address, state, PIN, GSTIN, contact person, phone | PTY-01, TAX-01 | Invoices, e-way bills | MD master.party | P1 | MASTER-04 | Ship-to state drives place of supply | Missing |
| MR-PTY-05 | Party bank details | Pay suppliers and refund customers safely | None (payments keep free-text party name and instrument) | Reusable definition | - | Group, verified change log | bank, account, IFSC, verified by | PTY-01 | Payments | MD master.party (change needs approval) | P2 | MASTER-04 | A bank change is logged and needs a second person | Missing |
| MR-PTY-06 | Transporter | E-way bill transporter id and freight | Free text `transporter_id`, `transporter_name` on `ewaybills` | Reusable definition (Party role) | Document | Group | GSTIN/transporter id, name, vehicles | PTY-01 | E-way bills | MD master.party | P2 | MASTER-04 | E-way bill picks a transporter; free text still accepted | Missing |
| MR-PTY-07 | Agent / broker / salesman | Commission and sales tracking | None | Reusable definition (Party role) | - | Group | name, commission %, area | PTY-01 | Invoices, orders | MD master.party | P3 | MASTER-04 | - | Missing |
| MR-PTY-08 | Party opening balances | Start each company's books with what is owed | None for parties; ledger opening is computed from earlier entries | Operational fact | - | Company + FY | party, company, amount, Dr/Cr, as-on date | PTY-01, ACC-01 | Party ledger | CO finance.journal | P2 | MASTER-06 | Opening posts once, reversible, audited | Missing |

### 4.3 Products and items

| ID | Master | Purpose | Evidence (code today) | Classification | Actual scope | Target scope | Key fields | Depends on | Affected screens | Access (target) | Priority | Proposed PR | Acceptance tests | Status |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| MR-PRD-01 | Item | What is bought, sold, stocked or made | `items` (code, name, hsn_code free text, unit free text, sale/purchase price, gst_rate, kind goods/service, reorder_level) | Reusable definition + company facts | Company | Group definition; company prices and ledgers | code, name, kind, UoM, HSN/SAC, GST rate, category, brand | PRD-02, TAX-02, TAX-03 | Items, all vouchers, POS | MD master.item; CO inventory.item | P1 | MASTER-05 | Existing documents keep their item after mapping | Partial |
| MR-PRD-02 | Unit of Measure | Correct quantities everywhere (BAG, KGS, TON, QTL, LTR...) | Fixed list in `backend/internal/inventory/items.go` (NOS, PCS, ..., OTH); items store the text | Reusable definition (reference) | Code | Group (seeded with today's codes) | code, name, decimals, GST UQC code, active | MASTER-02 | Items (first consumer), all lines | MD master.uom | P0 | MASTER-02 | Today's codes seeded 1:1; items keep their unit; an inactive unit is refused on new items only | Missing |
| MR-PRD-03 | Unit conversion | Bag to kg, ton to quintal, per item | None | Reusable definition | - | Group (per item or global) | from unit, to unit, factor, item (optional) | PRD-02 | Items, lines, stock | MD master.uom | P1 | MASTER-05 | Conversion never changes saved quantities | Missing |
| MR-PRD-04 | Item category and brand | Grouping for reports and rules | None | Reusable definition | - | Group | name, parent, brand | PRD-01 | Items, reports | MD master.item | P1 | MASTER-05 | - | Missing |
| MR-PRD-05 | Price list / rate card | Different rates by party, branch or date | Single `sale_price`/`purchase_price` on item | Operational fact | Company | Company (+ branch, date range) | list, item, UoM, rate, from/to | PRD-01, PTY-02 | Invoices, orders, POS | CO sales.price | P2 | MASTER-05 | Rate picked by date; saved documents unchanged | Missing |
| MR-PRD-06 | Discount scheme | Trade and cash discounts | Line discount only on documents | Operational fact | Document | Company | scheme, basis, %, validity | PRD-05 | Invoices | CO sales.price | P3 | MASTER-05 | - | Missing |
| MR-PRD-07 | Batch / lot / expiry | Traceability (needed for fertilizer, rice, petroleum) | None | Operational fact | - | Company + branch | batch no, mfg/expiry, item | PRD-01 | Receipts, invoices, stock | CO inventory | P2 | MASTER-05 | - | Missing |
| MR-PRD-08 | Serial number | Individual units | None | Operational fact | - | Company | serial, item | PRD-01 | Stock | CO inventory | P4 | Later | - | Missing |

### 4.4 Accounting and banking

| ID | Master | Purpose | Evidence (code today) | Classification | Actual scope | Target scope | Key fields | Depends on | Affected screens | Access (target) | Priority | Proposed PR | Acceptance tests | Status |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| MR-ACC-01 | Ledger (chart of accounts) | Where money is recorded | `accounts` company-scoped; `system_key` for postings; Accounts page | Reusable definition + company facts | Company | Group ledger definitions; company balances stay separate | code, name, group, nature, system key | ACC-02 | Accounts, journals, reports | MD master.ledger; CO finance.account | P2 | MASTER-06 | Posting logic unchanged; balances per company | Partial |
| MR-ACC-02 | Account groups | Custom grouping under the fixed natures | Fixed CHECK list of 15 `group_code`s on `accounts` | Reusable definition (reference) | Code | Group | code, name, parent, nature | MASTER-02 | Accounts, Trial balance | MD master.ledger | P2 | MASTER-06 | Existing 15 groups seeded; reports unchanged | Partial |
| MR-ACC-03 | Bank account | Company and branch banks (G6b) | Ledgers in `cash_bank` group only; no bank, account no or IFSC fields | Company fact | Company | Company or branch (G6b) | bank, account no, IFSC, branch link, ledger | ACC-01 | Payments, bank reconciliation | CO finance.bank | P2 | MASTER-06 | Company and branch accounts coexist | Partial |
| MR-ACC-04 | Cost centre / allocation | Common HO expense with optional branch allocation (G6a Option C) | None | Company fact | - | Company | centre, branch, allocation rule | ACC-01, ORG-05 | Journals, reports | CO finance.journal | P3 | MASTER-06 | Allocation auditable and reversible | Missing |
| MR-ACC-05 | Payment mode | How money moves | Fixed `paymentModeOrder` in `backend/internal/finance/payments.go` (transfer, upi, cheque, cash, card) | Reusable definition (reference) | Code | Group (seeded 1:1) | code, name, needs instrument no | MASTER-02 | Payments, POS | MD master.reference | P1 | MASTER-03 | Saved payments keep their mode | Partial |

### 4.5 Tax and geography

| ID | Master | Purpose | Evidence (code today) | Classification | Actual scope | Target scope | Key fields | Depends on | Affected screens | Access (target) | Priority | Proposed PR | Acceptance tests | Status |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| MR-TAX-01 | State / UT with GST code | Place of supply | Fixed `STATES` in `frontend/src/lib/documents.ts` and `backend/internal/finance/gst.go` | Reference data | Code | Group reference (read-only, from law) | code, name, GST state code | - | Parties, branches, invoices | MD read; edit by super admin | P1 | MASTER-03 | Codes match the GST list | Partial |
| MR-TAX-02 | GST rate | Rates allowed on items | Fixed `tax.RateList` (`backend/internal/tax/gst.go`), India rates | Reference data | Code | Group reference with effective dates | rate, effective from/to | - | Items, lines | MD read; super admin edit | P1 | MASTER-03 | Saved lines keep their rate | Partial |
| MR-TAX-03 | HSN / SAC code | Classify goods and services | Free text `items.hsn_code` | Reference data | Item text | Group reference | code, description, default rate | TAX-02 | Items, e-invoice | MD master.reference | P1 | MASTER-03 | Existing codes kept; unknown codes flagged, not changed | Missing |
| MR-TAX-04 | TDS section | Tax deducted at source | Fixed list in `backend/internal/finance/tds.go` (194C, 194J, 194H, 194I, 194Q) | Reference data | Code | Group reference with rates and dates | section, rate, threshold | - | Bills, payments, TDS | MD read; super admin edit | P2 | MASTER-03 | Saved deductions unchanged | Partial |
| MR-TAX-05 | TCS section | Tax collected at source | None | Reference data | - | Group reference | section, rate, threshold | - | Invoices | MD | P3 | MASTER-03 | - | Missing |
| MR-TAX-06 | Professional tax rules (Jharkhand, Bihar) | Payroll PT for Rajan's two states | `payroll_settings.pt_state` defaults to Maharashtra; `pt_rules` jsonb | Setting | Company | Company, state rules from a group table | state, slabs | TAX-01 | Payroll settings, payslips | CO payroll.settings | P2 | MASTER-08 | Jharkhand and Bihar slabs available | Partial |
| MR-TAX-07 | District / city / PIN | Addresses and reports | Free address jsonb | Reference data | - | Group reference | PIN, district, state | TAX-01 | Addresses | MD | P4 | Later | - | Missing |
| MR-TAX-08 | e-invoice and e-way bill settings | Portal credentials and options per company | `einvoice_settings`, `ewaybill_settings` | Setting | Company | Company (unchanged) | - | - | Sales > e-invoices / e-way bills | CO | - | - | - | Covered elsewhere |

### 4.6 Inventory and logistics

| ID | Master | Purpose | Evidence (code today) | Classification | Actual scope | Target scope | Key fields | Depends on | Affected screens | Access (target) | Priority | Proposed PR | Acceptance tests | Status |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| MR-INV-01 | Godown / storage location inside a branch | Stock by store or shed | Stock kept per branch only; branch `kind` can be 'warehouse' | Company fact | Branch | Company + branch | code, name, branch, capacity | ORG-04 | Stock moves, transfers | CO inventory | P2 | MASTER-05 | Branch totals unchanged | Missing |
| MR-INV-02 | Vehicle | Own and hired vehicles | Free text `ewaybills.vehicle_no` | Reusable definition | Document | Group | number, type, owner, documents and expiry | PTY-06 | E-way bills, transport | MD master.vehicle | P2 | BIZ-TRN | Free text still accepted | Missing |
| MR-INV-03 | Stock adjustment reason | Why stock was changed | Fixed list in `backend/internal/inventory/docs.go` | Reference data | Code | Group (seeded 1:1) | code, name, direction | MASTER-02 | Adjustments | MD master.reference | P2 | MASTER-03 | Saved adjustments keep their reason | Partial |
| MR-INV-04 | Reorder level per branch | When to buy | `item_branch_levels` + `items.reorder_level` | Company fact | Company + branch | Company + branch (unchanged) | item, branch, level | PRD-01 | Items, dashboard | CO inventory.item | - | - | - | Covered elsewhere |
| MR-INV-05 | E-way bill codes (transport mode, vehicle reason, cancel reason) | Official portal codes | Fixed lists in `frontend/src/lib/ewaybill.ts` | Reference data (official) | Code | Code (stay fixed: set by the portal) | - | - | E-way bills | - | - | - | - | Covered elsewhere |

### 4.7 Commercial

| ID | Master | Purpose | Evidence (code today) | Classification | Actual scope | Target scope | Key fields | Depends on | Affected screens | Access (target) | Priority | Proposed PR | Acceptance tests | Status |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| MR-COM-01 | Payment terms | Due dates | `customers.credit_days` only | Reusable definition | Customer | Group terms; company choice per party | name, days, basis | PTY-02 | Invoices, bills, ageing | MD master.reference | P2 | MASTER-04 | Due dates of saved documents unchanged | Partial |
| MR-COM-02 | Credit limit | Stop selling past a limit | None | Company fact | - | Company per party | amount, action (warn/block) | PTY-02 | Invoices, orders | CO sales.customer | P2 | MASTER-04 | Warn or block as set | Missing |
| MR-COM-03 | Terms and conditions text | Printed on documents | None | Company fact | - | Company per document type | text, document type | - | Print pages | CO admin.company | P3 | MASTER-06 | - | Missing |
| MR-COM-04 | Credit / debit note reason | Why a note was raised | Fixed list in `backend/internal/notes/handler.go` (return, price, other) | Reference data | Code | Group (seeded 1:1) | code, name, affects stock | MASTER-02 | Credit and debit notes | MD master.reference | P2 | MASTER-03 | Saved notes keep their reason | Partial |
| MR-COM-05 | Sales area / territory | Sales reports by area | None | Reusable definition | - | Group | name, parent | - | Reports | MD | P4 | Later | - | Missing |
| MR-COM-06 | POS tender types | Cash, UPI, card, split | Fixed in POS code | Reference data | Code | Group (with ACC-05) | code, name | ACC-05 | POS | MD master.reference | P2 | MASTER-03 | - | Partial |

### 4.8 People and production

| ID | Master | Purpose | Evidence (code today) | Classification | Actual scope | Target scope | Key fields | Depends on | Affected screens | Access (target) | Priority | Proposed PR | Acceptance tests | Status |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| MR-PPL-01 | Employee | People on payroll | `employees` (branch-scoped; designation, department, bank as free text) | Company fact | Company + branch | Company + branch (person record) | code, name, branch, joining, statutory ids, salary | PPL-02 | Employees, attendance, payroll | CO hr.employee | P3 | MASTER-08 | Payroll results unchanged | Partial |
| MR-PPL-02 | Designation and department | Consistent titles and reports | Free text on `employees` | Reusable definition | Text | Group | name, parent | - | Employees, reports | MD master.reference | P3 | MASTER-08 | Existing text mapped, not changed | Missing |
| MR-PPL-03 | Leave type | Kinds of leave | `leave_types`; managed inside the Leave page (Add a leave type) | Company fact | Company | Company (unchanged) | name, days, paid | - | Leave | CO hr.leave EDIT | - | - | - | Covered elsewhere |
| MR-PPL-04 | Holiday calendar | Holidays per branch or state | None (attendance has a 'holiday' status only) | Company fact | - | Company + branch, by year | date, name, branches | ORG-04 | Attendance, payroll | CO hr.attendance | P3 | MASTER-08 | - | Missing |
| MR-PPL-05 | Shift | Working hours | None | Company fact | - | Company + branch | name, start, end | - | Attendance | CO hr | P4 | Later | - | Missing |
| MR-PPL-06 | Salary components | Earnings and deductions | Fixed columns basic, hra, special on `employees` | Reusable definition | Code | Group components; company structures | component, type, taxable, formula | - | Payroll | MD; CO payroll.settings | P3 | MASTER-08 | Existing payslips unchanged | Partial |
| MR-PPL-07 | PF / ESI / PT settings | Statutory payroll rates | `payroll_settings` per company | Setting | Company | Company | rates, ceilings, PT state | TAX-06 | Payroll settings | CO payroll.settings | - | - | Existing payroll tests | Covered elsewhere |
| MR-PPL-08 | Bill of materials | What a product is made of | `boms`, `bom_lines` company-scoped; BOMs page | Reusable definition | Company | Group definition; company use | item, output qty, lines, overhead | PRD-01, PRD-02 | BOMs, production | MD master.item; CO manufacturing.bom | P3 | MASTER-05 | Production cost unchanged | Partial |
| MR-PPL-09 | Work centre / machine | Where production happens | None | Company fact | - | Company + branch | name, branch, capacity | ORG-04 | Production | CO manufacturing | P4 | Later | - | Missing |

### 4.9 Business-specific (one path per business category, later)

Each needs Rajan's approval of its field list before any build. Fields named here are a starting list, not a decision.

| ID | Master | Purpose | Evidence (code today) | Classification | Actual scope | Target scope | Key fields | Depends on | Affected screens | Access (target) | Priority | Proposed PR | Acceptance tests | Status |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| MR-BIZ-PET-01 | Petroleum: tank | Storage per product with dip chart | None | Company fact | - | Company + branch | tank no, product, capacity, dip chart | PRD-01, PRD-02 | Stock, daily sales | CO (new resource) | P4 | BIZ-PET | - | Missing |
| MR-BIZ-PET-02 | Petroleum: pump and nozzle | Meter readings per nozzle | None | Company fact | - | Company + branch | pump, nozzle, tank, product | PET-01 | Daily sales | CO | P4 | BIZ-PET | - | Missing |
| MR-BIZ-PET-03 | Petroleum: dealer / OMC code | Oil company reference | None | Company fact | - | Company + branch | OMC, dealer code | PTY-03 | Purchases | CO | P4 | BIZ-PET | - | Missing |
| MR-BIZ-FER-01 | Fertilizer: licence and iFMS / MFMS ids | Legal sale of fertilizer per branch | None (business types such as 'Fertilizer Wholesale MFMS' exist; ids do not) | Company fact | - | Company + branch | licence no, validity, iFMS/MFMS id, POS device id | ORG-04 | Sales, purchase | CO | P3 | BIZ-FER | Expired licence warns before sale | Missing |
| MR-BIZ-FER-02 | Fertilizer: product MRP and subsidy | Fixed MRP and subsidy per product | None | Reference data | - | Group with effective dates | product, MRP, subsidy, from | PRD-01 | Invoices | MD | P3 | BIZ-FER | - | Missing |
| MR-BIZ-CEM-01 | Cement: brand and grade | OPC/PPC and brands | None (would use PRD-04) | Reusable definition | - | Group | brand, grade | PRD-04 | Items | MD | P4 | BIZ-CEM | - | Missing |
| MR-BIZ-CEM-02 | Cement: freight / destination rates | Delivered price by place | None | Company fact | - | Company | destination, rate | PRD-05 | Invoices | CO | P4 | BIZ-CEM | - | Missing |
| MR-BIZ-TRN-01 | Transport: vehicle documents | RC, permit, insurance, fitness expiry | None (see INV-02) | Company fact | - | Company | document, number, expiry | INV-02 | Transport | CO | P4 | BIZ-TRN | Expiry reminders | Missing |
| MR-BIZ-TRN-02 | Transport: driver | Licence and assignment | None | Company fact | - | Company | name, licence, expiry | PPL-01 | Transport | CO | P4 | BIZ-TRN | - | Missing |
| MR-BIZ-TRN-03 | Transport: route and freight rate | Trip billing | None | Company fact | - | Company | from, to, rate basis, rate | TAX-07 | Transport billing | CO | P4 | BIZ-TRN | - | Missing |
| MR-BIZ-WH-01 | Warehousing: chamber / stack / slot | Space for depositors | None (would extend INV-01) | Company fact | - | Company + branch | chamber, capacity | INV-01 | Warehousing | CO | P4 | BIZ-WH | - | Missing |
| MR-BIZ-WH-02 | Warehousing: storage tariff | Rent per bag or ton per period | None | Company fact | - | Company | commodity, unit, rate, period | PRD-02 | Billing | CO | P4 | BIZ-WH | - | Missing |
| MR-BIZ-RM-01 | Rice milling: paddy variety and grade | Buying and yield | None (would use PRD-04) | Reusable definition | - | Group | variety, grade | PRD-04 | Purchase, production | MD | P4 | BIZ-RM | - | Missing |
| MR-BIZ-RM-02 | Rice milling: out-turn norm | Expected rice, bran, husk, broken from paddy | None | Reusable definition | - | Group | input, outputs, % | PPL-08 | Production | MD | P4 | BIZ-RM | - | Missing |
| MR-BIZ-RM-03 | Rice milling: procurement agency / society | Government custom milling | None (would be a Party role) | Reusable definition (Party role) | - | Group | agency, society code | PTY-01 | Purchase, delivery | MD | P4 | BIZ-RM | - | Missing |

### 4.10 Universal data transition

Changing who owns a master is a separate step with its own approval.

| ID | Master | Purpose | Evidence (code today) | Classification | Actual scope | Target scope | Key fields | Depends on | Affected screens | Access (target) | Priority | Proposed PR | Acceptance tests | Status |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| MR-MIG-01 | Move company masters to group definitions | Share one Party, Item and Ledger list across a group's companies | Not started. Customers, suppliers, items, accounts are company-scoped today | Data transition | Company | Group (definitions) + company facts | ID map old→new, decision per duplicate | MASTER-02..06 | All | Super admin + Rajan's written approval | P2 | MASTER-07 (separate approval) | Dry run report; no auto-merge; rollback restores old ids | Blocked |

## 5. Completion plan (one PR at a time, each with its own review)

| Order | PR | What it delivers | Why in this order |
| --- | --- | --- | --- |
| 1 | **MASTER-02: universal access foundation + Unit of Measure** | Master Dashboard shell (group-scoped, design in `docs/MASTER_DASHBOARD_DESIGN.md`), new master resources and actions (view, create, edit, deactivate, approve change) given to no one by default, audit and recycle bin for masters, and the first real master: Unit of Measure (MR-PRD-02) seeded 1:1 from today's fixed list, used by the Item form as its first consumer | Every later master reuses the same access, audit and screens. UoM is small, has no money effect and has a real consumer |
| 2 | MASTER-03: reference data | States (TAX-01), GST rates (TAX-02), HSN/SAC (TAX-03), TDS (TAX-04), payment modes (ACC-05), note and adjustment reasons (COM-04, INV-03), POS tenders (COM-06) | Parties and items depend on them |
| 3 | MASTER-04: Party | Party identity with roles, addresses and contacts, bank details with change approval, payment terms, credit limit (PTY-*, COM-01, COM-02) for new records | Biggest duplication today |
| 4 | MASTER-05: Items | Group item definitions, conversions, categories, brands, price lists, batches, godowns (PRD-*, INV-01, PPL-08) | Needs UoM and HSN |
| 5 | MASTER-06: Accounting | Ledger definitions, account groups, bank accounts (G6b), cost centres (G6a Option C), FY and number series screens, company address fields | Needs Party for party ledgers |
| 6 | MASTER-07: conversion (separate approval) | Move existing company masters to group definitions, as in section 6 | Only after the new masters work for new records |
| 7 | MASTER-08: people | Designations, departments, holidays, salary components, Jharkhand/Bihar PT | Independent of money posting |
| 8+ | BIZ-FER, BIZ-CEM, BIZ-PET, BIZ-TRN, BIZ-WH, BIZ-RM | One business category path at a time, starting with what Rajan runs today (fertilizer, cement) | Needs the common masters first |

## 6. Universal data transition (design only; not executed)

Moving a master from company ownership to group ownership changes no money, but it changes which record a document
points to, so it is done only after Rajan approves MASTER-07 separately.

1. **Inventory.** Export every customer, supplier, item and ledger per company with its document counts. Nothing is changed.
2. **Candidate matching (report only).** Suggest possible duplicates by PAN, GSTIN, exact code or exact name. A match
   is a suggestion; **nothing is merged automatically**.
3. **Decision sheet.** For each candidate a person chooses: same party (map to one group record) or different
   (keep separate). Undecided rows stay as they are.
4. **Dry run.** On a copy of the database (using the backup/restore from PR 28), create group records and an ID map
   table (`old_company_id, old_record_id → new_group_record_id`), then compare: every document total, ledger balance,
   stock quantity and GST report must be identical before and after.
5. **Apply.** In one transaction per company, add the new links; old ids stay readable (no row is deleted, no document
   is rewritten); documents keep their saved party name, GSTIN and address as printed.
6. **Verify.** Same comparisons as the dry run on the live data, plus spot checks by Rajan.
7. **Rollback.** The ID map is kept; rollback removes the new links and group records and restores the backup taken
   in step 4 if anything differs. Old screens keep working until the switch is approved.

## 7. Acceptance tests to add when each PR is built (planned, not run)

- A user of group A never sees group B's masters, by menu, search, API or export.
- A master right never grants a voucher right, and the reverse.
- Deactivating a master hides it from new entries only; saved documents still show it.
- Every master change is in the audit log with before and after values; bank detail changes need a second person.
- Seeded reference data matches today's fixed lists exactly (same codes), so no saved document changes.
- Company facts (opening balance, credit limit, price list) stay separate per company.
