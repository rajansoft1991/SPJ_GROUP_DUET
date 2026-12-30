# SPJ_GROUP_DUET: Master completion register (MASTER-01)

Status: register and plan only. Nothing in this file has been built unless its status says so. No data, database
ownership, posting logic, permission grant, OPERATIONAL_SCOPE or rollout setting was changed by MASTER-01.

The six locked levels (Group > Business Category > Business Sub-Category > Type of Business > Company > Branch/Location)
are not changed here. Rajan's decisions G1 to G7 and the Head Office rule stand as written in `docs/ARCHITECTURE.md`.

## 1. How to read this register

- **One row per master.** IDs are stable (MR-<category>-<number>); never reuse an ID. Round 1 of PR 34 added 12 IDs
  (MR-PTY-09, PTY-10, PRD-09, PRD-10, PRD-11, ACC-06, TAX-09, TAX-10, INV-06, COM-07, COM-08, PPL-10) after checking
  the MASTER-01 minimum checklist; every earlier ID is unchanged. Section 4.11 maps each checklist entry to an ID.
- **Acceptance tests** start with *Executed:* (tests that exist on `main` and pass in CI, named by file) or
  *Planned (not run):* (checks to write when that master is built). No planned check has been run.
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
| Party | 0 | 3 | 7 | 0 | 0 | 0 | 10 |
| Products and items | 1 | 2 | 6 | 2 | 0 | 0 | 11 |
| Accounting and banking | 0 | 4 | 2 | 0 | 0 | 0 | 6 |
| Tax and geography | 0 | 5 | 4 | 0 | 0 | 1 | 10 |
| Inventory and logistics | 0 | 1 | 3 | 0 | 0 | 2 | 6 |
| Commercial | 0 | 3 | 5 | 0 | 0 | 0 | 8 |
| People and production | 0 | 3 | 5 | 0 | 0 | 2 | 10 |
| Business-specific (one path per business category, later) | 0 | 0 | 15 | 0 | 0 | 0 | 15 |
| Universal data transition | 0 | 0 | 0 | 0 | 1 | 0 | 1 |
| **All** | **5** | **24** | **47** | **3** | **1** | **5** | **85** |

## 4. Register

### 4.1 Organisation and system

The six locked levels are not changed by this register.

| ID | Master | Purpose | Evidence (code today) | Classification | Actual scope | Target scope | Key fields | Depends on | Affected screens | Access (target) | Priority | Proposed PR | Acceptance tests | Status |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| MR-ORG-01 | Group of companies | Privacy boundary; owns every universal master | `company_groups`; Group Business > Group; group admin tests | Org record | Group | Group (unchanged) | name, code | - | Group Business | AP: group admin | - | - | Executed: `backend/internal/opscope/round2_test.go` and `frontend/src/components/shell/context-selector.test.tsx` use the group and its hierarchy; no dedicated test of the Group create/edit screen yet (follow-up) | Complete and verified |
| MR-ORG-02 | Business category, sub-category, type | Classification levels 2-4 | `business_categories`, `business_sub_categories`, `business_types`; Group Business pages; ARCHITECTURE.md | Org record | Group | Group (unchanged) | code, name, parent, modules | ORG-01 | Group Business, selector | AP: group admin | - | - | Executed: `backend/internal/opscope/round2_test.go`, `rules_test.go` (grants at category, sub-category and type); `context-selector.test.tsx`; no dedicated test of the category/sub-category/type screens yet (follow-up) | Complete and verified |
| MR-ORG-03 | Company | Legal entity; accounts stay separate per company | `companies` (legal_name, short_name, tax_id, base_currency, fiscal_year_start, costing_method); no address, state, PAN or contact fields | Org record | Group | Group | + registered address, state, PAN, GSTIN per registration, contacts | ORG-01 | Group Companies, Company | AP | P2 | MASTER-06 | Planned (not run): Address and state saved; reports unchanged | Partial |
| MR-ORG-04 | Branch / location | Where work happens; one company's own record (G7) | `branches` + company-owned `locations` (`00071`, `00076`); `branches.gstin`, `kind` | Org record | Company | Company-owned location (G7), no sync between companies | code, name, address, GSTIN, kind, business types | ORG-03 | Branches, Group Branches, selector | AP / CO admin.branch | P2 | G7-01 | Executed: `backend/cmd/api/f47_locations_db_test.go` | Built |
| MR-ORG-05 | Head Office (optional) | At most one active HO, only by explicit choice | PR 33 (ORG-01) merged 15 Dec. `branches.kind` is `head_office` or `branch` on the company's own branch row; `branches.is_active` is open or closed. Unique partial index `branches_one_active_head_office` (migration `00038_one_head_office.sql`) allows at most one row per company with `kind = head_office AND is_active`; zero is allowed. Closing or unmapping an open head office needs a confirmation naming it and makes it an ordinary branch; reopening never restores the designation; nothing is promoted automatically. Code: `backend/internal/admin/headoffice.go` | Org record | Company | Company (unchanged) | `branches.kind`, `branches.is_active` (company's own row) | ORG-04 | Branches | Ordinary branch work: CO `admin.branch` VIEW (list), CREATE (add; adding it as head office also needs the designation right), EDIT (edit; closing or reopening a head office also needs it). Designate, move or remove the head office: `admin.company` EDIT at that company, or at the group node (group administrator), checked by `canDesignate()` in `headoffice.go`; company route `PUT /branches/{id}/classification` needs `admin.company` EDIT, group route goes through group admin EDIT. Group review `GET /group/head-offices`: group admin VIEW (`admin.company` VIEW at the group); its canEdit = `admin.company` EDIT at the group | - | - | Executed: `backend/internal/admin/headoffice_test.go`, `headoffice_race_test.go`, `headoffice_setup_test.go`; `frontend/src/components/admin/head-office.test.tsx`, `branch-dialog.test.tsx`, `branch-pending.test.tsx` (PR 33) | Complete and verified |
| MR-ORG-06 | Financial year and periods | Year-end closing and locking; never part of a master's identity | `companies.fiscal_year_start`, `fiscal_closings`; no FY or period master | Setting | Company | Company | start month, closed periods, lock dates | ORG-03 | Year-end closing, all vouchers | CO finance.closing | P2 | MASTER-06 | Planned (not run): Closed period refuses posting; masters unaffected by FY | Partial |
| MR-ORG-07 | Document number series | Voucher numbering per company, branch, document, FY | `number_series` counters only; no prefix/format screen | Setting | Company + branch + FY | Company + branch + FY | prefix, padding, next number, reset rule | ORG-04, ORG-06 | All vouchers | CO admin.company | P3 | MASTER-06 | Planned (not run): Format change never renumbers saved documents | Partial |
| MR-ORG-08 | Users, roles, permissions, approval limits | Who may do what, where | `users`, `roles`, `role_permissions`, `role_assignments`, `role_approval_limits`, overrides; admin pages and tests | Access | Company (+ branch/type scope) | Unchanged; master rights added by MASTER-02 | role, resource, action, scope | ORG-01..04 | Users, Roles | CO admin.user / admin.role | - | - | Executed: `backend/internal/authz/scoped_test.go`, `backend/internal/opscope/*_test.go`, `frontend/src/lib/navigation.test.ts` (menus follow rights); no dedicated test of the user and role screens yet (follow-up) | Complete and verified |

### 4.2 Party

Target: one Party identity per group with roles (customer, supplier, transporter, agent...). Company-specific facts (opening balance, credit limit, ledger link) stay per company.

| ID | Master | Purpose | Evidence (code today) | Classification | Actual scope | Target scope | Key fields | Depends on | Affected screens | Access (target) | Priority | Proposed PR | Acceptance tests | Status |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| MR-PTY-01 | Party (one identity, many roles) | Stop entering the same business twice as customer and supplier | None: `customers` and `suppliers` are separate company-scoped tables | Reusable definition | - | Group | legal name, trade name, PAN, GSTINs, roles, status | MASTER-02, TAX-01 | Customers, Suppliers, all vouchers | MD master.party | P1 | MASTER-04 | Planned (not run): Same PAN never duplicated in a group; roles added without a copy | Missing |
| MR-PTY-02 | Customer role | Selling terms | `customers` (code, name, gstin, state_code, address, email, phone, credit_days); no PAN, credit limit, price list | Reusable definition + company facts | Company | Group identity + company terms | credit days, credit limit, price list, ledger | PTY-01 | Customers, invoices, orders, receipts | MD master.party; CO sales.customer | P1 | MASTER-04 | Planned (not run): Existing invoices keep their customer after mapping | Partial |
| MR-PTY-03 | Supplier role | Buying terms | `suppliers` (as customers + pan) | Reusable definition + company facts | Company | Group identity + company terms | payment days, TDS section, ledger | PTY-01, TAX-04 | Suppliers, bills, POs, payments | MD master.party; CO purchase.supplier | P1 | MASTER-04 | Planned (not run): Existing bills keep their supplier after mapping | Partial |
| MR-PTY-04 | Party addresses and contacts | Several bill-to / ship-to addresses and people | One `address` jsonb per customer/supplier; orders keep a free `party` jsonb | Reusable definition | Company | Group | type, address, state, PIN, GSTIN, contact person, phone | PTY-01, TAX-01 | Invoices, e-way bills | MD master.party | P1 | MASTER-04 | Planned (not run): Ship-to state drives place of supply | Missing |
| MR-PTY-05 | Party bank details | Pay suppliers and refund customers safely | None (payments keep free-text party name and instrument) | Reusable definition | - | Group, verified change log | bank, account, IFSC, verified by | PTY-01 | Payments | MD master.party (change needs approval) | P2 | MASTER-04 | Planned (not run): A bank change is logged and needs a second person | Missing |
| MR-PTY-06 | Transporter | E-way bill transporter id and freight | Free text `transporter_id`, `transporter_name` on `ewaybills` | Reusable definition (Party role) | Document | Group | GSTIN/transporter id, name, vehicles | PTY-01 | E-way bills | MD master.party | P2 | MASTER-04 | Planned (not run): E-way bill picks a transporter; free text still accepted | Missing |
| MR-PTY-07 | Agent / broker / salesman | Commission and sales tracking | None | Reusable definition (Party role) | - | Group | name, commission %, area | PTY-01 | Invoices, orders | MD master.party | P3 | MASTER-04 | Planned (not run): agent is a role on the same Party, not a copy; commission % saved per company; naming an agent on an invoice never changes its totals | Missing |
| MR-PTY-08 | Party opening balances | Start each company's books with what is owed | None for parties; ledger opening is computed from earlier entries | Operational fact | - | Company + FY | party, company, amount, Dr/Cr, as-on date | PTY-01, ACC-01 | Party ledger | CO finance.journal | P2 | MASTER-06 | Planned (not run): Opening posts once, reversible, audited | Missing |
| MR-PTY-09 | Party group | Group parties for reports and ledgers (dealers, farmers, institutions) | None: customers and suppliers have no group field | Reusable definition | - | Group | name, parent | PTY-01 | Parties, ageing, sales reports | MD master.party | P3 | MASTER-04 | Planned (not run): group tree has no cycles; a report by party group totals to the all-party figure; a party without a group shows under No group | Missing |
| MR-PTY-10 | Party registrations (GSTIN per state, PAN) | One party registered in several states | One `gstin` + `state_code` per customer; suppliers add `pan` | Reusable definition | Company | Group (on the Party identity) | type, number, state, valid from | PTY-01, TAX-01 | Invoices, bills, e-invoice | MD master.party | P2 | MASTER-04 | Planned (not run): GSTIN format and state code checked; the GSTIN chosen on a document drives place of supply; saved documents keep the GSTIN they printed | Partial |

### 4.3 Products and items

| ID | Master | Purpose | Evidence (code today) | Classification | Actual scope | Target scope | Key fields | Depends on | Affected screens | Access (target) | Priority | Proposed PR | Acceptance tests | Status |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| MR-PRD-01 | Item | What is bought, sold, stocked or made | `items` (code, name, hsn_code free text, unit free text, sale/purchase price, gst_rate, kind goods/service, reorder_level) | Reusable definition + company facts | Company | Group definition; company prices and ledgers | code, name, kind, UoM, HSN/SAC, GST rate, category, brand | PRD-02, TAX-02, TAX-03 | Items, all vouchers, POS | MD master.item; CO inventory.item | P1 | MASTER-05 | Planned (not run): Existing documents keep their item after mapping | Partial |
| MR-PRD-02 | Unit of Measure | Correct quantities everywhere (BAG, KGS, TON, QTL, LTR...) | MASTER-02: table `units_of_measure` (migration `00039_units_of_measure.sql`), one list per group, seeded 1:1 with the 24 codes of the old fixed list in the same order (each new group gets them too), plus any code an item already used; Masters > Units of measure screen; the Item form and the item import accept only active units (`backend/internal/inventory/items.go`, `item_import.go`); an item keeps its saved unit | Reusable definition (reference) | Group | Group (unchanged) | code, name, active, order, version; still to add: decimals and a configurable GST UQC per unit (MASTER-05); today e-invoices map the code with `einvoice.UQC` (PKT as PAC, unlisted codes as OTH) | MASTER-02 | Items (first consumer), all lines | MD master.uom (VIEW, CREATE, EDIT; given to no one by default; adding or changing needs the right given at the group) | P0 | MASTER-02 | Executed on PostgreSQL: `backend/internal/masters/masters_db_test.go` (seeded 1:1, rights at the group, shared in one group only, item form and import use active units, row policy), `masters_shared_db_test.go` (F17, [SHARED_MASTERS.md](SHARED_MASTERS.md): one definition across two companies, two financial years and a later branch, use separate from edit rights, local settings per company, isolated from another group), `masters_round1_db_test.go` (changes made from an older view refused with 409 in both orders and from two companies, retry on purpose, no-op saves, Hindi and long-name search, codes items already use), `backend/internal/seed/demo_units_db_test.go` (demo group has the codes its items use, other groups the standard 24, no default grants); `frontend/src/components/masters/masters.test.tsx` (dashboard, buttons follow rights, rename, inactive, history, code refused not cut, conflict shown and retried). Desktop 1280 px and mobile 375 px not yet checked in a real browser (to do before this status is final) | Complete and verified |
| MR-PRD-03 | Unit conversion | Bag to kg, ton to quintal, per item | None | Reusable definition | - | Group (per item or global) | from unit, to unit, factor, item (optional) | PRD-02 | Items, lines, stock | MD master.uom | P1 | MASTER-05 | Planned (not run): Conversion never changes saved quantities | Missing |
| MR-PRD-04 | Product classification | Grouping for reports and rules | [UM-01](UM-01.md) definitions in #56, item integration pending | Reusable definition | - | Group | group, sub-group, independent category | PRD-01 for item links | Items, reports | MD per catalogue | P1 | UM-01, then MASTER-05 | Planned (not run): reuse UM-01. Selecting a sub-group fills its parent. Allow group alone or neither. Category stays independent. Grouped totals match the original report. Brand is deferred. | Planned |
| MR-PRD-05 | Price list / rate card | Different rates by party, branch or date | Single `sale_price`/`purchase_price` on item | Operational fact | Company | Company (+ branch, date range) | list, item, UoM, rate, from/to | PRD-01, PTY-02 | Invoices, orders, POS | CO sales.price | P2 | MASTER-05 | Planned (not run): Rate picked by date; saved documents unchanged | Missing |
| MR-PRD-06 | Discount scheme | Trade and cash discounts | Line discount only on documents | Operational fact | Document | Company | scheme, basis, %, validity | PRD-05 | Invoices | CO sales.price | P3 | MASTER-05 | Planned (not run): a scheme applies only inside its validity dates; its discount equals the line discount a user would type; saved invoices unchanged | Missing |
| MR-PRD-07 | Batch / lot / expiry | Traceability (needed for fertilizer, rice, petroleum) | None | Operational fact | - | Company + branch | batch no, mfg/expiry, item | PRD-01 | Receipts, invoices, stock | CO inventory | P2 | MASTER-05 | Planned (not run): a receipt records batch and expiry; a sale can pick only a batch with stock; an expired batch warns; batch totals equal branch stock | Missing |
| MR-PRD-08 | Serial number | Individual units | None | Operational fact | - | Company | serial, item | PRD-01 | Stock | CO inventory | P4 | Later | Planned (not run): a serial number is in stock at most once; sale and return move it; a duplicate is refused | Missing |
| MR-PRD-09 | Manufacturer and future marketer | Identify who makes a product for reports and MFMS | [UM-01](UM-01.md) directory in #56, item integration pending | Reusable definition | - | Group | manufacturer reference | PRD-01 for item links | Items, purchase reports | MD master.manufacturer | P3 | UM-01, then MASTER-05 | Planned (not run): reuse the independent Manufacturer directory. Require selection only when the product requires it. Never auto-create a Party, supplier or operating Company. A future Party link requires verified matching. Marketer is deferred. | Planned |
| MR-PRD-10 | Item attributes (grade, variety, specification) | Grade, variety and specification without a separate master for each field | None: only the item name | Dependent values (controlled list per category) | - | Group | attribute, allowed values, category | PRD-04 | Items, reports; used by BIZ-CEM-01, BIZ-RM-01, fuel grades | MD master.item | P3 | MASTER-05 | Planned (not run): a value comes from its list; reports group by attribute; no item is copied per grade | Missing |
| MR-PRD-11 | Barcode and alternate codes | Scan at POS; supplier, oil company or MFMS product codes | POS finds an item by its own code or name only (`frontend/src/components/pos/billing.tsx`); a barcode works only if it equals the item code | Dependent values of an item | Item code only | Group (code types); codes per item | code type, code, item, unit | PRD-01, PRD-02 | POS, purchase import, items | MD master.item | P2 | MASTER-05 | Planned (not run): a code belongs to one item in a group; scanning adds that item with its unit; a duplicate code is refused | Partial |

### 4.4 Accounting and banking

| ID | Master | Purpose | Evidence (code today) | Classification | Actual scope | Target scope | Key fields | Depends on | Affected screens | Access (target) | Priority | Proposed PR | Acceptance tests | Status |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| MR-ACC-01 | Ledger (chart of accounts) | Where money is recorded | `accounts` company-scoped; `system_key` for postings; Accounts page | Reusable definition + company facts | Company | Group ledger definitions; company balances stay separate | code, name, group, nature, system key | ACC-02 | Accounts, journals, reports | MD master.ledger; CO finance.account | P2 | MASTER-06 | Planned (not run): Posting logic unchanged; balances per company | Partial |
| MR-ACC-02 | Account groups | Custom grouping under the fixed natures | Fixed CHECK list of 15 `group_code`s on `accounts` | Reusable definition (reference) | Code | Group | code, name, parent, nature | MASTER-02 | Accounts, Trial balance | MD master.ledger | P2 | MASTER-06 | Planned (not run): Existing 15 groups seeded; reports unchanged | Partial |
| MR-ACC-03 | Bank account | Company and branch banks (G6b) | `accounts.owner_branch_id` and operator list (`00074`); bank, account no and IFSC fields are still absent | Company fact | Company or branch | Company or branch (G6b) | bank, account no, IFSC, branch link, ledger | ACC-01 | Payments, bank reconciliation | CO finance.bank | P2 | MASTER-06 | Executed: `backend/cmd/api/f67_f70_db_test.go` for owner and operators. Bank identity fields stay planned. | Partial |
| MR-ACC-04 | Cost centre / allocation | Common HO expense with optional branch allocation (G6a Option C) | `expense_allocations` for an approved Company Common journal (`00075`) | Company fact | Company | Company | centre, branch, allocation rule | ACC-01, ORG-05 | Journals, reports | CO finance.journal | P3 | MASTER-06 | Executed: `TestF69AllocationMethods`. Branch profitability after allocation stays partial. | Partial |
| MR-ACC-05 | Payment mode | How money moves | Fixed `paymentModeOrder` in `backend/internal/finance/payments.go` (transfer, upi, cheque, cash, card) | Reusable definition (reference) | Code | Group (seeded 1:1) | code, name, needs instrument no | MASTER-02 | Payments, POS | MD master.reference | P1 | MASTER-03 | Planned (not run): Saved payments keep their mode | Partial |
| MR-ACC-06 | Bank and bank branch reference (IFSC) | Pick a bank and branch instead of typing them | None: bank details are free text where they exist | Reference data | - | Group reference | bank, branch, IFSC, MICR | - | Bank accounts (ACC-03), party bank details (PTY-05), employees | MD master.reference | P3 | MASTER-06 | Planned (not run): an IFSC has 11 characters and one bank branch; data loaded only from a source Rajan approves; saved free text unchanged | Missing |

### 4.5 Tax and geography

| ID | Master | Purpose | Evidence (code today) | Classification | Actual scope | Target scope | Key fields | Depends on | Affected screens | Access (target) | Priority | Proposed PR | Acceptance tests | Status |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| MR-TAX-01 | State / UT with GST code | Place of supply | Fixed `STATES` in `frontend/src/lib/documents.ts` and `backend/internal/finance/gst.go` | Reference data | Code | Group reference (read-only, from law) | code, name, GST state code | - | Parties, branches, invoices | MD read; edit by super admin | P1 | MASTER-03 | Planned (not run): Codes match the GST list | Partial |
| MR-TAX-02 | GST rate | Rates allowed on items | Fixed `tax.RateList` (`backend/internal/tax/gst.go`), India rates | Reference data | Code | Group reference with effective dates | rate, effective from/to | - | Items, lines | MD read; super admin edit | P1 | MASTER-03 | Planned (not run): Saved lines keep their rate | Partial |
| MR-TAX-03 | HSN / SAC code | Classify goods and services | Free text `items.hsn_code` | Reference data | Item text | Group reference | code, description, default rate | TAX-02 | Items, e-invoice | MD master.reference | P1 | MASTER-03 | Planned (not run): Existing codes kept; unknown codes flagged, not changed | Missing |
| MR-TAX-04 | TDS section | Tax deducted at source | Fixed list in `backend/internal/finance/tds.go` (194C, 194J, 194H, 194I, 194Q) | Reference data | Code | Group reference with rates and dates | section, rate, threshold | - | Bills, payments, TDS | MD read; super admin edit | P2 | MASTER-03 | Planned (not run): Saved deductions unchanged | Partial |
| MR-TAX-05 | TCS section | Tax collected at source | None | Reference data | - | Group reference | section, rate, threshold | - | Invoices | MD | P3 | MASTER-03 | Planned (not run): no rate is entered except from a source Rajan approves; TCS shows on an invoice only when its section applies; saved invoices unchanged | Missing |
| MR-TAX-06 | Professional tax rules (Jharkhand, Bihar) | Payroll PT for Rajan's two states | `payroll_settings.pt_state` defaults to Maharashtra; `pt_rules` jsonb | Setting | Company | Company, state rules from a group table | state, slabs | TAX-01 | Payroll settings, payslips | CO payroll.settings | P2 | MASTER-08 | Planned (not run): Jharkhand and Bihar slabs available | Partial |
| MR-TAX-07 | District / city / PIN | Addresses and reports | Free address jsonb | Reference data | - | Group reference | PIN, district, state | TAX-01 | Addresses | MD | P4 | Later | Planned (not run): a PIN maps to one state; an address whose PIN is in another state is flagged, never changed | Missing |
| MR-TAX-08 | e-invoice and e-way bill settings | Portal credentials and options per company | `einvoice_settings`, `ewaybill_settings` | Setting | Company | Company (unchanged) | - | - | Sales > e-invoices / e-way bills | CO | - | - | - | Covered elsewhere |
| MR-TAX-09 | Country | Export and import parties and addresses | None: India assumed everywhere | Reference data | - | Group reference | ISO code, name | - | Parties (later), addresses | MD | P4 | Later | Planned (not run): Indian parties unaffected; a foreign party needs no GSTIN or state | Missing |
| MR-TAX-10 | Currency | Base currency of a company; foreign currency later | `companies.base_currency` char(3) set at setup; no list or rates | Reference data | Company field | Group reference; company base currency unchanged | ISO code, name, decimals | - | Company, (later) documents | MD | P4 | Later | Planned (not run): every existing company keeps its base currency; no rate is used on INR documents | Partial |

### 4.6 Inventory and logistics

| ID | Master | Purpose | Evidence (code today) | Classification | Actual scope | Target scope | Key fields | Depends on | Affected screens | Access (target) | Priority | Proposed PR | Acceptance tests | Status |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| MR-INV-01 | Godown / storage location inside a branch | Stock by store or shed | Stock kept per branch only; branch `kind` can be 'warehouse' | Company fact | Branch | Company + branch | code, name, branch, capacity | ORG-04 | Stock moves, transfers | CO inventory | P2 | MASTER-05 | Planned (not run): Branch totals unchanged | Missing |
| MR-INV-02 | Vehicle | Own and hired vehicles | Free text `ewaybills.vehicle_no` | Reusable definition | Document | Group | number, type, owner, documents and expiry | PTY-06 | E-way bills, transport | MD master.vehicle | P2 | BIZ-TRN | Planned (not run): Free text still accepted | Missing |
| MR-INV-03 | Stock adjustment reason | Why stock was changed | Fixed list in `backend/internal/inventory/docs.go` | Reference data | Code | Group (seeded 1:1) | code, name, direction | MASTER-02 | Adjustments | MD master.reference | P2 | MASTER-03 | Planned (not run): Saved adjustments keep their reason | Partial |
| MR-INV-04 | Reorder level per branch | When to buy | `item_branch_levels` + `items.reorder_level` | Company fact | Company + branch | Company + branch (unchanged) | item, branch, level | PRD-01 | Items, dashboard | CO inventory.item | - | - | - | Covered elsewhere |
| MR-INV-05 | E-way bill codes (transport mode, vehicle reason, cancel reason) | Official portal codes | Fixed lists in `frontend/src/lib/ewaybill.ts` | Reference data (official) | Code | Code (stay fixed: set by the portal) | - | - | E-way bills | - | - | - | - | Covered elsewhere |
| MR-INV-06 | Bin / rack inside a godown | Exact place of stock inside a store | None | Company fact | - | Company + branch (inside INV-01) | code, godown, capacity | INV-01 | Stock moves | CO inventory | P4 | Later | Planned (not run): bin totals equal the godown total; stock without a bin is still allowed | Missing |

### 4.7 Commercial

| ID | Master | Purpose | Evidence (code today) | Classification | Actual scope | Target scope | Key fields | Depends on | Affected screens | Access (target) | Priority | Proposed PR | Acceptance tests | Status |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| MR-COM-01 | Payment terms | Due dates | `customers.credit_days` only | Reusable definition | Customer | Group terms; company choice per party | name, days, basis | PTY-02 | Invoices, bills, ageing | MD master.reference | P2 | MASTER-04 | Planned (not run): Due dates of saved documents unchanged | Partial |
| MR-COM-02 | Credit limit | Stop selling past a limit | None | Company fact | - | Company per party | amount, action (warn/block) | PTY-02 | Invoices, orders | CO sales.customer | P2 | MASTER-04 | Planned (not run): Warn or block as set | Missing |
| MR-COM-03 | Terms and conditions text | Printed on documents | None | Company fact | - | Company per document type | text, document type | - | Print pages | CO admin.company | P3 | MASTER-06 | Planned (not run): each document type prints its own text; an issued document keeps printing the text it was issued with | Missing |
| MR-COM-04 | Credit / debit note reason | Why a note was raised | Fixed list in `backend/internal/notes/handler.go` (return, price, other) | Reference data | Code | Group (seeded 1:1) | code, name, affects stock | MASTER-02 | Credit and debit notes | MD master.reference | P2 | MASTER-03 | Planned (not run): Saved notes keep their reason | Partial |
| MR-COM-05 | Sales area / territory | Sales reports by area | None | Reusable definition | - | Group | name, parent | - | Reports | MD | P4 | Later | Planned (not run): area tree has no cycles; a sales report by area totals to the all-area figure; a customer without an area shows under No area | Missing |
| MR-COM-06 | POS tender types | Cash, UPI, card, split | Fixed in POS code | Reference data | Code | Group (with ACC-05) | code, name | ACC-05 | POS | MD master.reference | P2 | MASTER-03 | Planned (not run): today's tender codes seeded 1:1; split tenders sum to the bill; saved sales keep their tenders; an inactive tender is refused on new sales only | Partial |
| MR-COM-07 | Freight and delivery terms | Who pays freight and where goods are delivered (ex-works, FOR destination); the delivery condition on a document | None: free notes only | Reference data (controlled list) | - | Group list; chosen per document | code, name, who pays freight | - | Orders, invoices, bills, e-way bills | MD master.reference | P3 | MASTER-03 | Planned (not run): a document keeps the term it was saved with; an inactive term is refused on new documents only | Missing |
| MR-COM-08 | Additional charges (freight, loading, packing) | Charges added to a document outside item lines | None: documents carry item lines and line discounts only | Reusable definition | - | Group definition; company ledger per charge | name, ledger, GST rate, taxable or not | ACC-01, TAX-02 | Invoices, bills | MD master.reference | P3 | MASTER-06 | Planned (not run): a charge posts to its own ledger; GST on a charge follows its rate; saved documents unchanged | Missing |

### 4.8 People and production

| ID | Master | Purpose | Evidence (code today) | Classification | Actual scope | Target scope | Key fields | Depends on | Affected screens | Access (target) | Priority | Proposed PR | Acceptance tests | Status |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| MR-PPL-01 | Employee | People on payroll | `employees` (branch-scoped; designation, department, bank as free text) | Company fact | Company + branch | Company + branch (person record) | code, name, branch, joining, statutory ids, salary | PPL-02 | Employees, attendance, payroll | CO hr.employee | P3 | MASTER-08 | Planned (not run): Payroll results unchanged | Partial |
| MR-PPL-02 | Designation and department | Consistent titles and reports | Free text on `employees` | Reusable definition | Text | Group | name, parent | - | Employees, reports | MD master.reference | P3 | MASTER-08 | Planned (not run): Existing text mapped, not changed | Missing |
| MR-PPL-03 | Leave type | Kinds of leave | `leave_types`; managed inside the Leave page (Add a leave type) | Company fact | Company | Company (unchanged) | name, days, paid | - | Leave | CO hr.leave EDIT | - | - | - | Covered elsewhere |
| MR-PPL-04 | Holiday calendar | Holidays per branch or state | None (attendance has a 'holiday' status only) | Company fact | - | Company + branch, by year | date, name, branches | ORG-04 | Attendance, payroll | CO hr.attendance | P3 | MASTER-08 | Planned (not run): a holiday marks attendance only at its branches; payroll for a month with no holiday is unchanged; a new year's list never edits last year's | Missing |
| MR-PPL-05 | Shift | Working hours | None | Company fact | - | Company + branch | name, start, end | - | Attendance | CO hr | P4 | Later | Planned (not run): late or early marks follow the shift times; employees without a shift behave as today | Missing |
| MR-PPL-06 | Salary components | Earnings and deductions | Fixed columns basic, hra, special on `employees` | Reusable definition | Code | Group components; company structures | component, type, taxable, formula | - | Payroll | MD; CO payroll.settings | P3 | MASTER-08 | Planned (not run): Existing payslips unchanged | Partial |
| MR-PPL-07 | PF / ESI / PT settings | Statutory payroll rates | `payroll_settings` per company | Setting | Company | Company | rates, ceilings, PT state | TAX-06 | Payroll settings | CO payroll.settings | - | - | Planned (not run): Existing payroll tests | Covered elsewhere |
| MR-PPL-08 | Bill of materials | What a product is made of | `boms`, `bom_lines` company-scoped; BOMs page | Reusable definition | Company | Group definition; company use | item, output qty, lines, overhead | PRD-01, PRD-02 | BOMs, production | MD master.item; CO manufacturing.bom | P3 | MASTER-05 | Planned (not run): Production cost unchanged | Partial |
| MR-PPL-09 | Work centre / machine | Where production happens | None | Company fact | - | Company + branch | name, branch, capacity | ORG-04 | Production | CO manufacturing | P4 | Later | Planned (not run): a production order names a work centre of its own branch only; production cost unchanged | Missing |
| MR-PPL-10 | Production process / route | Steps a product goes through (for example milling, polishing, grading) | None: a production order has a BOM and by-products (`00029_production_byproducts.sql`) but no steps | Reusable definition | - | Group definition; company use | steps, work centre, expected time | PPL-08, PPL-09 | Production | MD master.item | P4 | Later | Planned (not run): a production order without a process works as today; cost unchanged | Missing |

### 4.9 Business-specific (one path per business category, later)

Each needs Rajan's approval of its field list before any build. Fields named here are a starting list, not a decision.

| ID | Master | Purpose | Evidence (code today) | Classification | Actual scope | Target scope | Key fields | Depends on | Affected screens | Access (target) | Priority | Proposed PR | Acceptance tests | Status |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| MR-BIZ-PET-01 | Petroleum: tank | Storage per product with dip chart | None | Company fact | - | Company + branch | tank no, product, capacity, dip chart | PRD-01, PRD-02 | Stock, daily sales | CO (new resource) | P4 | BIZ-PET | Planned (not run): a dip reading converts to litres by the tank's chart; tank stock reconciles with the book stock of its product at the branch; one product per tank | Missing |
| MR-BIZ-PET-02 | Petroleum: pump and nozzle | Meter readings per nozzle | None | Company fact | - | Company + branch | pump, nozzle, tank, product | PET-01 | Daily sales | CO | P4 | BIZ-PET | Planned (not run): closing minus opening meter equals litres sold per nozzle; a lower reading is refused unless a meter reset is recorded | Missing |
| MR-BIZ-PET-03 | Petroleum: dealer / OMC code | Oil company reference | None | Company fact | - | Company + branch | OMC, dealer code | PTY-03 | Purchases | CO | P4 | BIZ-PET | Planned (not run): one dealer code per branch and oil company; bills from that oil company show it | Missing |
| MR-BIZ-FER-01 | Fertilizer: licence and iFMS / MFMS ids | Legal sale of fertilizer per branch | None (business types such as 'Fertilizer Wholesale MFMS' exist; ids do not) | Company fact | - | Company + branch | licence no, validity, iFMS/MFMS id, POS device id | ORG-04 | Sales, purchase | CO | P3 | BIZ-FER | Planned (not run): Expired licence warns before sale | Missing |
| MR-BIZ-FER-02 | Fertilizer: product MRP and subsidy | Fixed MRP and subsidy per product | None | Reference data | - | Group with effective dates | product, MRP, subsidy, from | PRD-01 | Invoices | MD | P3 | BIZ-FER | Planned (not run): an invoice rate above the MRP in force on its date is refused; values come only from a notified source entered by an authorised user; saved invoices unchanged | Missing |
| MR-BIZ-CEM-01 | Cement: brand and grade | OPC/PPC and brands | None (would use PRD-04) | Reusable definition | - | Group | brand, grade | PRD-04 | Items | MD | P4 | BIZ-CEM | Planned (not run): brand and grade are item attributes (PRD-04, PRD-10), never one item copy per grade; items list together by brand and grade | Missing |
| MR-BIZ-CEM-02 | Cement: freight / destination rates | Delivered price by place | None | Company fact | - | Company | destination, rate | PRD-05 | Invoices | CO | P4 | BIZ-CEM | Planned (not run): delivered rate = item rate + freight for the destination in force on the date; invoices without a destination unchanged | Missing |
| MR-BIZ-TRN-01 | Transport: vehicle documents | RC, permit, insurance, fitness expiry | None (see INV-02) | Company fact | - | Company | document, number, expiry | INV-02 | Transport | CO | P4 | BIZ-TRN | Planned (not run): Expiry reminders | Missing |
| MR-BIZ-TRN-02 | Transport: driver | Licence and assignment | None | Company fact | - | Company | name, licence, expiry | PPL-01 | Transport | CO | P4 | BIZ-TRN | Planned (not run): an expired licence warns before a trip is assigned; one driver record per person in a company | Missing |
| MR-BIZ-TRN-03 | Transport: route and freight rate | Trip billing | None | Company fact | - | Company | from, to, rate basis, rate | TAX-07 | Transport billing | CO | P4 | BIZ-TRN | Planned (not run): trip bill = rate x basis for the route in force on the trip date; saved bills unchanged | Missing |
| MR-BIZ-WH-01 | Warehousing: chamber / stack / slot | Space for depositors | None (would extend INV-01) | Company fact | - | Company + branch | chamber, capacity | INV-01 | Warehousing | CO | P4 | BIZ-WH | Planned (not run): stock in chambers sums to the branch total; exceeding capacity warns | Missing |
| MR-BIZ-WH-02 | Warehousing: storage tariff | Rent per bag or ton per period | None | Company fact | - | Company | commodity, unit, rate, period | PRD-02 | Billing | CO | P4 | BIZ-WH | Planned (not run): a storage bill = quantity x rate x period for the tariff in force; depositor balances stay per company | Missing |
| MR-BIZ-RM-01 | Rice milling: paddy variety and grade | Buying and yield | None (would use PRD-04) | Reusable definition | - | Group | variety, grade | PRD-04 | Purchase, production | MD | P4 | BIZ-RM | Planned (not run): paddy purchases record variety and grade as attributes (PRD-10); the yield report groups by variety | Missing |
| MR-BIZ-RM-02 | Rice milling: out-turn norm | Expected rice, bran, husk, broken from paddy | None | Reusable definition | - | Group | input, outputs, % | PPL-08 | Production | MD | P4 | BIZ-RM | Planned (not run): actual outputs against the norm show a variance; changing a norm never alters completed production | Missing |
| MR-BIZ-RM-03 | Rice milling: procurement agency / society | Government custom milling | None (would be a Party role) | Reusable definition (Party role) | - | Group | agency, society code | PTY-01 | Purchase, delivery | MD | P4 | BIZ-RM | Planned (not run): an agency is a Party role; custom-milling receipts and deliveries reconcile per agency and season | Missing |

### 4.10 Universal data transition

Changing who owns a master is a separate step with its own approval.

| ID | Master | Purpose | Evidence (code today) | Classification | Actual scope | Target scope | Key fields | Depends on | Affected screens | Access (target) | Priority | Proposed PR | Acceptance tests | Status |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| MR-MIG-01 | Move company masters to group definitions | Share one Party, Item and Ledger list across a group's companies | Not started. Customers, suppliers, items, accounts are company-scoped today | Data transition | Company | Group (definitions) + company facts | ID map old→new, decision per duplicate | MASTER-02..06 | All | Super admin + Rajan's written approval | P2 | MASTER-07 (separate approval) | Planned (not run): Dry run report; no auto-merge; rollback restores old ids | Blocked |

### 4.11 Checklist reconciliation (MASTER-01 minimum checklist)

Every entry of the MASTER-01 checklist has its own ID, or is combined into one, or is deferred or excluded with a reason.
"Combined" means one master covers it, so there is no second list to keep in step.

| Checklist entry | Register ID | Decision and reason |
| --- | --- | --- |
| Party, party roles | PTY-01 | Own ID |
| Party group | PTY-09 | Own ID (new) |
| Address and registration records | PTY-04, PTY-10 | Addresses and contacts in PTY-04; GSTIN per state and PAN in PTY-10 (new) |
| Contact person | PTY-04 | Combined: a contact belongs to a party address |
| Payment terms | COM-01 | Own ID |
| Customer, supplier, transporter | PTY-02, PTY-03, PTY-06 | Own IDs (roles on the Party) |
| Broker, agent | PTY-07 | Combined: one role master for brokers and agents (commission) |
| Goods and service items | PRD-01 | Combined: `items.kind` goods or service already |
| Category, group, brand | PRD-04 | [UM-01](UM-01.md) separates Product Group, linked Sub-Group and independent Product Category. Brand stays deferred. |
| Manufacturer | PRD-09 | [UM-01](UM-01.md) gives manufacturers a separate shared directory. Future verified Party linkage stays separate from ERP company and supplier records. |
| Grade, variety, specification | PRD-10 | Own ID (new); controlled attributes, not a master per field |
| Packaging, pack | PRD-03 | [UM-01](UM-01.md) owns separate Packing Size definitions with existing UoM. Item-specific conversion stays deferred. |
| Unit of measure, precision | PRD-02 | Combined: precision is a field of the unit |
| Item-specific conversions | PRD-03 | Own ID |
| Barcode, alternate code | PRD-11 | Own ID (new) |
| Account group, ledger definition | ACC-02, ACC-01 | Own IDs |
| Income and expense heads | ACC-01 | Combined: ledgers under income and expense groups |
| Cost centre | ACC-04 | Own ID |
| Cost category | ACC-04 | Combined: category is the parent level of a centre |
| Payment mode | ACC-05 | Own ID |
| Bank and bank branch references | ACC-06 | Own ID (new) |
| Bank account ownership | ACC-03 | Own ID (G6b) |
| Voucher types | - | Excluded: each document kind has its own form, numbering, posting and rights; a user-defined voucher type would bypass them |
| Numbering settings | ORG-07 | Own ID |
| Country | TAX-09 | Own ID (new), deferred (later: export and import) |
| State | TAX-01 | Own ID |
| District, city, postal references | TAX-07 | Combined: one place reference (PIN, district, city) |
| Currency | TAX-10 | Own ID (new), deferred; base currency per company stays as it is |
| HSN/SAC | TAX-03 | Own ID |
| Tax categories, rate history | TAX-02 | Combined: GST rate with effective dates |
| GST, TDS, TCS | TAX-02, TAX-04, TAX-05 | Own IDs |
| Warehouse and storage types | INV-01 | Combined: type is a field of the godown |
| Warehouse | INV-01 | Own ID |
| Bin, rack | INV-06 | Own ID (new), deferred |
| Stock movement reasons | INV-03 | Own ID |
| Lot or batch handling | PRD-07 | Own ID |
| Vehicle class | INV-02 | Combined: a controlled field of the vehicle |
| Vehicle, driver, route | INV-02, BIZ-TRN-02, BIZ-TRN-03 | Own IDs (vehicle documents in BIZ-TRN-01) |
| Freight terms, delivery terms | COM-07 | Own ID (new) |
| Price list definitions | PRD-05 | Own ID |
| Discounts | PRD-06 | Own ID |
| Charges | COM-08 | Own ID (new) |
| Payment and delivery conditions | COM-01, COM-07 | Combined |
| Reason codes | COM-04, INV-03, INV-05 | Combined per use (notes, stock adjustment, returns) |
| Document terms | COM-03 | Own ID |
| Department, designation | PPL-02 | Combined: one master with both |
| Shift, leave type, pay heads | PPL-05, PPL-03, PPL-06 | Own IDs |
| Employee records | PPL-01 | Own ID |
| Process | PPL-10 | Own ID (new), deferred |
| Work centre | PPL-09 | Own ID |
| Machine type | PPL-09 | Combined: a field of the work centre |
| Bill of materials | PPL-08 | Own ID |
| By-product definitions | PPL-08, BIZ-RM-02 | Combined: by-products already sit on production orders (`00029_production_byproducts.sql`); norms in BIZ-RM-02 |
| Petroleum: fuel grades | PRD-01, PRD-10 | Combined: a fuel grade is an item with a grade attribute; a tank names its item |
| Petroleum: tanks, pumps, nozzles | BIZ-PET-01, BIZ-PET-02 | Own IDs |
| Fertilizer: grade | PRD-10 | Combined |
| Fertilizer: pack | PRD-03 | Combined |
| Fertilizer: MFMS references | BIZ-FER-01, PRD-11 | Combined: MFMS codes are alternate codes of the item |
| Cement: grade, brand, pack | BIZ-CEM-01, PRD-03 | Combined |
| Transport: H&T routes | BIZ-TRN-03 | Own ID (route and freight rate) |
| Transport: services | PRD-01 | Combined: service items |
| Transport: contract rates | BIZ-TRN-03, PRD-05 | Combined: rate per route in BIZ-TRN-03; customer rate cards in PRD-05 |
| Warehousing: storage classes, chambers, stacks | BIZ-WH-01 | Combined: one storage layout master |
| Warehousing: tariffs | BIZ-WH-02 | Own ID |
| Rice milling: grades | BIZ-RM-01 | Own ID |
| Rice milling: processes | PPL-10 | Combined |
| Rice milling: outputs | BIZ-RM-02 | Own ID |

## 5. Completion plan (one PR at a time, each with its own review)

**23 December 2026 amendment.** Rajan separately assigned [UM-01](UM-01.md) on `duet` ahead of the
remaining master sequence. That assignment controls the five definitions only and supersedes earlier
grouping and sequencing proposals for those definitions. MR-PRD-03, 04 and 09 remain open for their
remaining integration work. Reuse any delivered catalogue. Do not convert old data, create an Item,
merge Parties or mark MASTER-05 complete through this assignment.

| Order | PR | What it delivers | Why in this order |
| --- | --- | --- | --- |
| 1 | **MASTER-02: universal access foundation + Unit of Measure** | Master Dashboard shell (group-scoped, design in `docs/MASTER_DASHBOARD_DESIGN.md`), new master resources and actions (view, create, edit, deactivate, approve change) given to no one by default, audit and recycle bin for masters, and the first real master: Unit of Measure (MR-PRD-02) seeded 1:1 from today's fixed list, used by the Item form as its first consumer. **Built in the MASTER-02 draft PR:** Master Dashboard, resource `master.uom` (view, create, edit; given to no one), audit of every change with before and after, and Unit of Measure with the Item form. Not built, on purpose: deactivate and approve-change as separate actions (deactivating needs EDIT; no approval step yet), and the Recycle Bin, because units are never deleted, only made inactive. | Every later master reuses the same access, audit and screens. UoM is small, has no money effect and has a real consumer |
| 2 | MASTER-03: reference data | States (TAX-01), GST rates (TAX-02), HSN/SAC (TAX-03), TDS (TAX-04), payment modes (ACC-05), note and adjustment reasons (COM-04, INV-03), POS tenders (COM-06), freight and delivery terms (COM-07) | Parties and items depend on them |
| 3 | MASTER-04: Party | Party identity with roles, addresses and contacts, bank details with change approval, payment terms, credit limit (PTY-*, including party groups PTY-09 and registrations PTY-10, COM-01, COM-02) for new records | Biggest duplication today |
| 4 | MASTER-05: Items | Group item definitions, conversions, categories, brands, price lists, batches, godowns, manufacturer, attributes and alternate codes (PRD-*, INV-01, PPL-08) | Needs UoM and HSN |
| 5 | MASTER-06: Accounting | Ledger definitions, account groups, bank accounts (G6b), cost centres (G6a Option C), bank references (ACC-06), additional charges (COM-08), FY and number series screens, company address fields | Needs Party for party ledgers |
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
- A master can be set up before any company exists in the group, and a new company sees it without copying.
- One group master used by two companies across two financial years: each company's documents, balances and reports stay separate.
- A new branch with no business type mapping can see masters but cannot post a business entry until mapped (G2).
- Deactivating a master that saved documents use is allowed and hides it from new entries only; deleting it is refused.
- A user of group A cannot find group B's masters by search, API, export or a typed address.
- Printing a document saved before a master changed shows the values it was saved with.

## 8. Dated GST and TDS references (T40)

MR-TAX-02, MR-TAX-03 and MR-TAX-04 have an effective-dated workflow on draft #124 (`tax_reference_rules`). No opening rates are seeded. Behaviour and the tax policy still awaiting owner or accountant approval are in [F56_ALIAS_TAX_SNAPSHOT.md](F56_ALIAS_TAX_SNAPSHOT.md).
