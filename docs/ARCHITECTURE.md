# SPJ_GROUP_DUET: permanent organisation architecture

**Status: final and locked.** The six levels were approved by the project owner on 14 December
2026. The code was checked against them on 14 December 2026 (Step 00-A). The owner then decided
the policies inside Level 6 (decisions G1 to G7, recorded in Section G on 14 December 2026).

SPJ_GROUP_DUET is an independent ERP platform. All development must be based exclusively on its
own approved business requirements and architecture.

This file is the baseline for all future work. Every AI agent and developer reads it before
changing the database, backend, frontend, sign-in, permissions, accounting, inventory, taxation,
reporting, business processes, industry modules or navigation.

How to read it:

- **Sections A, B and H** are the owner's permanent decisions. They change only with the owner's
  explicit prior approval.
- **Section G** is the owner's decision register for the policies inside the six levels. For each
  decision it separates the **owner's decision** (target policy), **proposed details** (written by
  the developer, not decided by the owner), the **current code**, the **remaining gap** and an
  **acceptance example**. A decision is a target: it does not change today's software.
- **Sections C, D and E** describe the code as it is today. They are facts to check, not rules. A
  limitation in Section E is not a business rule. Where today's code differs from a decision in
  Section G, the code is labelled **current implementation**.
- **Section F** lists improvements that are needed but **not built**.

No change to today's runtime behaviour is authorised by this file. Each item of Section F needs its
own approved scope before work starts.

Code references point to files on the `main` branch as of 14 December 2026 (after PR 30).

---

## Section A. Permanent owner-approved business architecture

The six-level organisation architecture is **final and permanently locked**:

| Level | Name |
|---|---|
| Level 1 | Group of Companies |
| Level 2 | Business Category |
| Level 3 | Business Sub-Category |
| Level 4 | Type of Business |
| Level 5 | Company |
| Level 6 | Branch / Location |

The names, the order and the approved business relationships of these six levels are preserved
exactly. There is no seventh level.

### Diagram A1. The six levels and how they relate

```mermaid
flowchart TD
    L1["Level 1: Group of Companies"]
    L2["Level 2: Business Category"]
    L3["Level 3: Business Sub-Category"]
    L4["Level 4: Type of Business"]
    L5["Level 5: Company"]
    L6["Level 6: Branch / Location"]

    L1 -->|"one Group has many Categories"| L2
    L2 -->|"one Category has many Sub-Categories"| L3
    L3 -->|"one Sub-Category has many Types"| L4
    L4 <-->|"many-to-many: a Type serves many Companies,
    a Company has many Types, exactly one of them Primary"| L5
    L1 -->|"one Group has many Companies"| L5
    L5 -->|"one Company has many Branches / Locations
    (none required until they are configured)"| L6
```

Levels 1 to 4 form a classification tree: each Category belongs to one Group, each Sub-Category
to one Category, each Type of Business to one Sub-Category. **The whole model is not a
single-parent tree.** A Company is linked to Types of Business many-to-many, so one Company can
sit under several Types, Sub-Categories and Categories of its Group at the same time.

### Three separate things: business activity, functional module, permission

These are not levels and none of them grants another:

| Term | Meaning | Example |
|---|---|---|
| **Business activity** | A Type of Business (Level 4) that a Company runs, and that a Branch of that Company is mapped to | Fertilizer Wholesale |
| **Functional module** | A reusable software capability, switched on for a Company | Sales, Purchase, Stock, Finance |
| **Permission** | What a person may do, and where | view, enter, approve, report |

A business mapping, a module switch, a menu choice or a Primary Type never grants a permission
(decisions G1 and G6).

### Long-term multi-industry vision

SPJ_GROUP_DUET must be able to serve many industries through this same architecture, including:

- Trading
- Manufacturing
- Petroleum
- Fertilizer
- Cement
- Transport
- Warehousing
- Agriculture
- Retail
- Services
- Construction
- Hospitality
- Export
- Import
- Future additional industries

Industry-specific functionality must stay independently extensible within the approved
organisation architecture. Business Categories, Sub-Categories and Types of Business stay
**configurable business classifications** (data that users maintain), never hardcoded industry
lists that the code depends on.

---

## Section B. Permanent business rules and relationships

1. One Group can have multiple Business Categories.
2. One Business Category can have multiple Business Sub-Categories.
3. One Business Sub-Category can have multiple Types of Business.
4. One Type of Business can be associated with multiple Companies.
5. One Company can be associated with multiple Types of Business.
6. The relationship between Companies and Types of Business is **many-to-many**.
7. One Company can operate across multiple Business Sub-Categories within its Group.
8. One Company can operate across multiple Business Categories within its Group.
9. Every Company must have **exactly one** Primary Business Type.
10. One Company can have multiple Branches / Locations.
11. A Company may be created before its Branches are configured.
12. Hierarchy-based access control is preserved.
13. Business-type-based module applicability is preserved.
14. Company-level module configuration is preserved.

### Company-owned Locations (owner decision G7, inside Level 6)

This replaces the earlier target of a Location shared by the Group (approved 13 December 2026 and
built in PR 24). The code still runs that earlier design; see Section C2, labelled current
implementation.

15. Each Company owns and manages its own Location identity, code, name and address.
16. Two Companies can operate at the same physical address. Each keeps its own independent
    records there.
17. Nothing is synchronised between Companies: not edits, identity, status, branch settings or
    access.
18. Locations are never deduplicated or merged by matching address or name.
19. A separate business activity uses a separate operating Branch, even at one physical address
    (decision G5).
20. Each Company's accounting, inventory, taxation, transactions, ownership, reporting and
    permissions stay separate.
21. A future Location Wise view respects Company ownership.
22. Branch / Location stays Level 6. A Location is not a seventh level.

### Head Office (permanent owner rule, Step ORG-01, 15 December 2026, inside Level 6)

23. Head Office is an optional company-specific classification within Branch / Location. A company may operate with zero or one active Head Office. No branch or location shall automatically become a Head Office because of creation, mapping order, reactivation or absence of another Head Office. Head Office designation requires an explicit authorised user action.
24. A new or mapped location is an ordinary Branch by default. The first location, the mapping
    order, reopening a closed branch and a Company having no Head Office never make one.
25. A Company has at most one **active** Head Office. Converting the only Head Office to a Branch
    leaves the Company with none; no other branch is promoted.
26. Moving the Head Office to another location is one explicit, confirmed action that makes the
    previous Head Office an ordinary Branch in the same transaction.
27. Plant, Warehouse, Store and Office classifications are never converted automatically.
28. Head Office stays a classification of a Branch / Location record of one Company: not a
    seventh level and not a separate entity. Correcting it keeps every id, code, GSTIN, address,
    mapping, module setting, permission and transaction of the branch.

The owner's other policies inside Level 6 (access, branch readiness, empty mappings, entry versus
reporting, business configuration, expense treatment and bank accounts) are decisions G1 to G6 in
Section G.

### Diagram B1. Company and Type of Business, many-to-many

Placeholders only; these are not real records.

```mermaid
flowchart LR
    subgraph G["Group of Companies: Group G"]
        subgraph C1["Category C1"]
            subgraph S1["Sub-Category S1"]
                T1["Type T1"]
                T2["Type T2"]
            end
        end
        subgraph C2["Category C2"]
            subgraph S2["Sub-Category S2"]
                T3["Type T3"]
            end
        end
        CA["Company A"]
        CB["Company B"]
    end
    T1 ---|"Primary"| CA
    T3 --- CA
    T1 --- CB
    T2 ---|"Primary"| CB
```

Company A works under two Categories (C1 and C2) and has one Primary Type (T1). Type T1 serves two
Companies (A and B). Each Company appears once.

### Diagram B2. Target: two Companies and two businesses at one address (G5, G7)

Placeholders only. Each box at the bottom is one operating Branch with its own code.

```mermaid
flowchart TB
    ADDR["One street address (not a record; nothing is matched or merged on it)"]
    subgraph CA["Company A"]
        A1["Branch A-P1: own Location code, name, address
        mapped to business T1"]
        A2["Branch A-P2: own Location code, name, address
        mapped to business T2"]
        AH["Head Office A, only if Company A has one: admin only, may stay unmapped"]
    end
    subgraph CB["Company B"]
        B1["Branch B-P1: own Location code, name, address
        mapped to Company B's business"]
    end
    ADDR -.- A1
    ADDR -.- A2
    ADDR -.- B1
```

Company A runs two businesses at the address through two Branches. Company B is at the same
address with its own record. No edit, status, setting or access passes between them.

---

## Section C. Current implementation and database mapping

### C1. Tables for each level

| Level | Table | Parent link | Code reference |
|---|---|---|---|
| 1 Group of Companies | `company_groups` | none | [00002_organisation.sql:4](../backend/internal/db/migrations/00002_organisation.sql#L4) |
| 2 Business Category | `business_categories` | `group_id` | [00002_organisation.sql:12](../backend/internal/db/migrations/00002_organisation.sql#L12) |
| 3 Business Sub-Category | `business_sub_categories` | `category_id` | [00002_organisation.sql:21](../backend/internal/db/migrations/00002_organisation.sql#L21) |
| 4 Type of Business | `business_types` | `sub_category_id` | [00002_organisation.sql:30](../backend/internal/db/migrations/00002_organisation.sql#L30) |
| 5 Company | `companies` | `group_id` | [00002_organisation.sql:39](../backend/internal/db/migrations/00002_organisation.sql#L39) |
| Company to Type (many-to-many) | `company_business_types` (`is_primary`) | `company_id`, `business_type_id` | [00002_organisation.sql:54-62](../backend/internal/db/migrations/00002_organisation.sql#L54-L62) |
| 6 Branch / Location: physical Location (current implementation: owned by the Group) | `locations` | `group_id` | [00035_shared_locations.sql:6-16](../backend/internal/db/migrations/00035_shared_locations.sql#L6-L16) |
| 6 Branch / Location: Company Branch | `branches` | `company_id`, `location_id` | [00002_organisation.sql:88-98](../backend/internal/db/migrations/00002_organisation.sql#L88-L98), [00035_shared_locations.sql:18-37](../backend/internal/db/migrations/00035_shared_locations.sql#L18-L37) |
| Branch to Type | `branch_business_types` | `branch_id`, `company_id`, `business_type_id` | [00036_branch_business_types.sql](../backend/internal/db/migrations/00036_branch_business_types.sql) |

The names in the code (`company_groups`, `locations`, `branches`) differ from the level names, but
each maps to exactly one approved level. They are not renamed.

Integrity the database enforces today:

- Codes are unique per parent: Category per Group, Sub-Category per Category, Type per
  Sub-Category, Company per Group, Branch per Company (`UNIQUE (company_id, code)`,
  [00002_organisation.sql:97](../backend/internal/db/migrations/00002_organisation.sql#L97)).
  Since PR 30 the first three are partial unique indexes that ignore deleted rows
  ([00037_recycle_bin.sql:44-51](../backend/internal/db/migrations/00037_recycle_bin.sql#L44-L51)).
- A Company can only be linked to Types of Business of its own Group (trigger
  `company_business_types_same_group`,
  [00002_organisation.sql:64-86](../backend/internal/db/migrations/00002_organisation.sql#L64-L86)).
- At most one Primary Business Type per Company (unique index `one_primary_type`,
  [00002_organisation.sql:61](../backend/internal/db/migrations/00002_organisation.sql#L61)).
  Exactly one valid Primary is also required at commit for every Company a transaction touches
  (constraint `company_primary_business_type`,
  [00044_primary_business_type.sql](../backend/internal/db/migrations/00044_primary_business_type.sql)).
  See D2.
- One Branch per Company at one `location_id` (`UNIQUE (company_id, location_id)`,
  [00035_shared_locations.sql:36](../backend/internal/db/migrations/00035_shared_locations.sql#L36)).
- A Branch can only carry Types of Business that its own Company has (composite foreign keys in
  [00036_branch_business_types.sql:6-13](../backend/internal/db/migrations/00036_branch_business_types.sql#L6-L13)).

### C2. Current implementation: Location shared by the Group

**Historical current implementation, superseded by decision G7.** The table below is the
14 December 2026 code. Locations are now company-owned (`00071`). View 08 stays
future.

A `locations` row is the physical place, kept once for the Group. Each Company that works there has
its own `branches` row pointing to it. All business records (sales, purchases, stock, journals,
payroll, POS and so on) reference the **Company's own branch row**, never the Location.

| Field | Where it is kept | Behaviour today | Code reference |
|---|---|---|---|
| Location Code | `locations.code`, copied to `branches.code` | **Shared and synchronised.** Changing it updates every linked branch row of every Company. Unique within the Group for new codes (application check). | [locations.go:111-127](../backend/internal/admin/locations.go#L111-L127), [locations.go:292-306](../backend/internal/admin/locations.go#L292-L306) |
| Location Name | `locations.name`, copied to `branches.name` | **Shared and synchronised**, like the code. | same as above |
| Address | `locations.address`, copied to `branches.address` | **Shared and synchronised**, like the code. | same as above |
| Who may change code, name or address | | From a Company's branch screen, only a Group administrator can change them when another Company also uses the Location, because the change reaches every Company there. | [company.go:331-336](../backend/internal/admin/company.go#L331-L336) |
| Branch Identity | `branches.id` | **Company-specific.** Stock, document numbers, vouchers, payroll and branch-level grants all hang on this id. | [00035_shared_locations.sql:1-5](../backend/internal/db/migrations/00035_shared_locations.sql#L1-L5) |
| Branch Kind | `branches.kind` (head office, branch, plant, warehouse, store, office) | **Independent per Company.** New and mapped locations are `branch`. A head office is optional; at most one active head office per Company, enforced by a partial unique index and checked under a company lock. Only a Company or Group administrator sets it (Section B, rules 23 to 28). | [00038_one_head_office.sql](../backend/internal/db/migrations/00038_one_head_office.sql), [headoffice.go:153](../backend/internal/admin/headoffice.go#L153), [company.go:209](../backend/internal/admin/company.go#L209) |
| GSTIN | `branches.gstin` | **Independent per Company.** Blank means the Company's own GSTIN is used. Its state code must match the Location's state. | [00019_einvoice.sql:14](../backend/internal/db/migrations/00019_einvoice.sql#L14), [company.go:127-150](../backend/internal/admin/company.go#L127-L150) |
| Branch Status | `branches.is_active` | **Independent per Company.** Taking a Company off a Location closes only its branch row; its records stay. Closing or unmapping the head office needs an explicit confirmation of that exact Company, branch and change, checked again under the company lock when saved; the row then becomes a closed ordinary branch and no other branch is promoted. Reopening never restores the head office designation. | [locations.go:140-200](../backend/internal/admin/locations.go#L140) |
| Business Type Mapping | `branch_business_types` | **Independent per Company branch row.** Limits entries only with `OPERATIONAL_SCOPE=enforce`; with `off` (the default) it is descriptive (Section D4). A head office is not needed for it. | [company.go:153-180](../backend/internal/admin/company.go#L153-L180) |
| Location deletion | `locations.deleted_at` | A Location can be deleted (soft delete, restorable from the Recycle Bin) only if no Company has ever had a branch there. | [locations.go:345-376](../backend/internal/admin/locations.go#L345-L376) |

History, not a rule: when migration 00035 created `locations`, it **merged existing branches of
different Companies that had the same code and name** into one shared Location and gave them one
address ([00035_shared_locations.sql:20-33](../backend/internal/db/migrations/00035_shared_locations.sql#L20-L33)).
Decision G7 forbids merging by address or name in future.

### Diagram C1. Current implementation: one Group Location, two Company Branches

Placeholders only. **Current implementation, superseded as a target by G7** (see Diagram B2).

```mermaid
flowchart TB
    subgraph G["Group of Companies: Group G"]
        L["Group Location X (current implementation)
        shared: code, name, address"]
        subgraph CA["Company A"]
            BA["Branch A-X
            own id, kind, GSTIN, status, type mapping"]
            DA["Company A records at A-X:
            accounts, stock, tax, documents, grants"]
        end
        subgraph CB["Company B"]
            BB["Branch B-X
            own id, kind, GSTIN, status, type mapping"]
            DB["Company B records at B-X:
            accounts, stock, tax, documents, grants"]
        end
    end
    L -->|"code, name, address copied and kept the same"| BA
    L -->|"code, name, address copied and kept the same"| BB
    BA --- DA
    BB --- DB
```

Business records are not linked across Companies through the Location. Only the code, name and
address copies are.

### C3. Branch business type mapping

`branch_business_types` stores which of its Company's Types of Business a branch row runs.

```mermaid
erDiagram
    COMPANY ||--|{ COMPANY_BUSINESS_TYPE : "has one or more, one Primary"
    BUSINESS_TYPE ||--o{ COMPANY_BUSINESS_TYPE : "used by zero or more"
    COMPANY ||--o{ BRANCH : "has zero or more"
    LOCATION ||--o{ BRANCH : "current implementation: group location hosts company branches"
    BRANCH ||--o{ BRANCH_BUSINESS_TYPE : "carries zero or more"
    COMPANY_BUSINESS_TYPE ||--o{ BRANCH_BUSINESS_TYPE : "carried by zero or more branches"
```

What the mapping limits today depends on the operational scope rule (`OPERATIONAL_SCOPE`, default
off). With the rule off it is shown on the branch screens and checked when saved, but it limits no
menu, module, document or permission. With the rule enforced it also decides which Types sales
invoices, quotations, orders, purchase bills, credit/debit notes and goods receipts can be entered
and approved with at the branch, and a branch with no mapping takes none of them; it still limits
no menu, module, report or other document (Section D4).

What the data model supports:

| Question | Answer | Why |
|---|---|---|
| One Branch with several Types of Business | Yes | Primary key `(branch_id, business_type_id)` |
| One Type of Business at several Branches | Yes | Same key; any branch of a Company that has the Type |
| A Branch carrying only its own Company's Types | Yes, enforced by the database | Foreign key to `company_business_types (company_id, business_type_id)` |
| When a Company drops a Type | Its branches drop it too | `ON DELETE CASCADE` on that foreign key |
| A Branch with no Types | Allowed | No rule requires a row |

### C4. Module tables

| Table or view | Meaning | Code reference |
|---|---|---|
| `business_category_modules` | A Category's default module list (a row means "in the list") | [00003_access.sql:31-35](../backend/internal/db/migrations/00003_access.sql#L31-L35) |
| `business_sub_category_modules` (`enabled`) | A Sub-Category's change: add (true) or remove (false); no row means "follow the Category" | [00003_access.sql:37-42](../backend/internal/db/migrations/00003_access.sql#L37-L42) |
| `business_type_modules` (`enabled`) | A Type's change: add or remove; no row means "follow the Sub-Category" | [00003_access.sql:44-49](../backend/internal/db/migrations/00003_access.sql#L44-L49) |
| `company_modules` (`enabled`) | The Company's own switch: on or off; no row means "follow the Company's Types" | [00003_access.sql:51-58](../backend/internal/db/migrations/00003_access.sql#L51-L58) |
| view `business_type_enabled_modules` | Each Type's list: Type change, else Sub-Category change, else Category default | [00003_access.sql:60-72](../backend/internal/db/migrations/00003_access.sql#L60-L72) |
| view `company_enabled_modules` | Company switch, else on when **any** of the Company's Types has the module | [00003_access.sql:74-86](../backend/internal/db/migrations/00003_access.sql#L74-L86) |

### C5. Access tables

| Table | Meaning | Code reference |
|---|---|---|
| `roles`, `role_permissions` | A role is a set of actions on screens, each for all records or own records | [00003_access.sql:88-110](../backend/internal/db/migrations/00003_access.sql#L88-L110) |
| `role_assignments` | A role given to a user at **exactly one** of: Group, Category, Sub-Category, Type, Company, Branch (`CHECK num_nonnulls(...) = 1`) | [00003_access.sql:112-129](../backend/internal/db/migrations/00003_access.sql#L112-L129) |
| `user_permission_overrides` | Allow or deny one action on one screen for one user in one Company (no branch column) | [00003_access.sql:133-144](../backend/internal/db/migrations/00003_access.sql#L133-L144) |
| Report screens | `reports.sales`, `reports.purchase`, `reports.inventory`, `reports.finance` are screens of their own, granted by roles like any other screen | [00004_catalogue.sql:53-56](../backend/internal/db/migrations/00004_catalogue.sql#L53-L56) |

### C6. Business Type on transactions

These documents carry a required `business_type_id`, which must be one of the Company's Types
(database foreign key). How the Type is set (after Step 00-B,
[OPERATIONAL_VIEWS.md](OPERATIONAL_VIEWS.md)):

- **Older standalone entry, rule off (the default).** When a new invoice, bill or order is saved
  without a Type, the server still uses the Company's Primary Type, as before. The forms now start
  from the working context, so the Type is usually chosen or derived before saving.
- **Rule on (`OPERATIONAL_SCOPE=enforce`).** No Primary default: the Branch's only mapped Type is
  used, and a Branch with several mapped Types needs a choice.
- **Linked documents** (made from a quotation, an order or a goods receipt, and credit/debit notes)
  **inherit the source document's Branch and Type** and cannot change either, in both modes. The
  Primary is never used for them.
- **Draft edits** keep the draft's own Type when none is sent (before Step 00-B they were reset to
  the Primary).

The rule is in [opscope.go](../backend/internal/opscope/opscope.go) (`ResolveType`). Documents:

- sales invoices ([00005_sales.sql:66](../backend/internal/db/migrations/00005_sales.sql#L66), [00005_sales.sql:97-98](../backend/internal/db/migrations/00005_sales.sql#L97-L98))
- quotations and sales and purchase orders (`orders`, [00010_orders.sql:11](../backend/internal/db/migrations/00010_orders.sql#L11))
- credit and debit notes (`notes`, [00011_notes.sql:13](../backend/internal/db/migrations/00011_notes.sql#L13))
- purchase bills ([00006_purchase.sql:31](../backend/internal/db/migrations/00006_purchase.sql#L31))
- goods receipts ([00012_receipts.sql:14](../backend/internal/db/migrations/00012_receipts.sql#L14))

These records do **not** carry a Business Type: journals, payments and receipts, stock adjustments
and transfers, POS sales and returns, payroll and HR records, production orders, and the masters
(customers, suppliers, items, accounts). They are kept per Company and, where it applies, per
branch.

### C7. Finance: bank accounts, payments, expenses and branch reporting

Checked in the code on 14 December 2026, for decisions G6a and G6b. G6a and G6b rows below
were updated on 25 December 2026 for this branch.

| Capability | Behaviour today | Code reference |
|---|---|---|
| Ledger accounts, including bank and cash | Kept per **Company** (`accounts.company_id`). A cash or bank account may also name one owner Branch (`accounts.owner_branch_id`); blank means Company Common. | [00008_finance.sql:11-35](../backend/internal/db/migrations/00008_finance.sql#L11-L35), [00074_bank_ownership.sql](../backend/internal/db/migrations/00074_bank_ownership.sql) |
| Who can use a bank account at a branch | A Branch-owned account is usable only at that Branch. A Company Common account is usable at any authorised Branch of the same Company. An empty operator list keeps the payment or bank right. Once operators are set, only those users operate the account. Another Company's account cannot be chosen. | [bank_access.go](../backend/internal/finance/bank_access.go), [payments.go](../backend/internal/finance/payments.go) |
| Cross-company use of an account | Not possible: accounts are company rows under row-level security, and the payment checks the account is in the Company's chart. | [00008_finance.sql:98-110](../backend/internal/db/migrations/00008_finance.sql#L98-L110), [payments.go:337-338](../backend/internal/finance/payments.go#L337-L338) |
| Bank reconciliation | A Company Common account still needs a company-wide right. A Branch-owned account is reconciled at its owner Branch. Operators, once set, apply here too. | [bank.go](../backend/internal/finance/bank.go), [bank_access.go](../backend/internal/finance/bank_access.go) |
| Payments and receipts | Only to a supplier or from a customer. Booked at one branch; the branch is the one that paid or received. | [00009_finance_settlement.sql:10-43](../backend/internal/db/migrations/00009_finance_settlement.sql#L10-L43), [payments.go:20-29](../backend/internal/finance/payments.go#L20-L29) |
| **Payment settlement** (a payment against invoices or bills) | `payment_allocations` settles invoices or bills **of the payment's own branch** only. This is settlement, not expense allocation. | [00009_finance_settlement.sql:48-57](../backend/internal/db/migrations/00009_finance_settlement.sql#L48-L57), [payments.go:286-289](../backend/internal/finance/payments.go#L286-L289) |
| An expense paid straight from the bank (salary, rent) | A manual journal voucher (for example Dr expense, Cr bank). A Branch voucher books at that Branch. A Company Common voucher books at the Head Office, or at company level with no branch when the Company has none. A voucher carries no Business Type. | [journals.go](../backend/internal/finance/journals.go), [00075_common_expenses.sql](../backend/internal/db/migrations/00075_common_expenses.sql) |
| Payroll expense | A payroll run covers one branch and posts salaries at that branch. | [00015_hr_payroll.sql:10](../backend/internal/db/migrations/00015_hr_payroll.sql#L10), [ledger.go:611-639](../backend/internal/ledger/ledger.go#L611-L639) |
| Expense on a supplier bill | A purchase bill's service and expense lines post at the bill's branch, with a Business Type (Primary if none chosen). | [ledger.go:704-706](../backend/internal/ledger/ledger.go#L704-L706), [opscope.go](../backend/internal/opscope/opscope.go) (`ResolveType`, rule off) |
| Moving amounts between branches | Stock transfers and Company Common expense allocation use the inter-branch account. Allocation changes attribution only. | [ledger.go](../backend/internal/ledger/ledger.go), [allocations.go](../backend/internal/finance/allocations.go) |
| **Expense allocation among branches** | Built for an approved Company Common journal. Amount, percent or equal. Residual paise stay common. Reverse restores the common balance. | [allocations.go](../backend/internal/finance/allocations.go), [00075_common_expenses.sql](../backend/internal/db/migrations/00075_common_expenses.sql) |
| Branch profitability | The financial statements can be run for one branch or all branches. | [handler.go:224-232](../backend/internal/finance/handler.go#L224-L232), [statements.go:46-53](../backend/internal/finance/statements.go#L46-L53) |

---

## Section D. Current application behaviour

### D1. Organisation setup

- Group administrators maintain Categories, Sub-Categories and Types of Business from the Group
  Business menu. These are data, not code. `api -setup` loads a starter set
  (Manufacturing, Trading, Services) that can be renamed, extended or deleted
  ([seed.go:63-82](../backend/internal/seed/seed.go#L63-L82)). No code path depends on a particular
  industry name.
- Creating a Company, and saving its Types later, requires at least one Type of its Group and one
  chosen Primary Type ([group.go:687-714](../backend/internal/admin/group.go#L687-L714)).
- A Company can be created with no branch and with no head office. Mapping Locations to it, in
  any order, adds ordinary branches; a head office exists only after an administrator chooses one
  (Step ORG-01, which removed PR 29's "first Location mapped becomes the head office"). Group
  administrators see every current head office and how it was set under *Head offices to review*
  ([headoffice.go:296](../backend/internal/admin/headoffice.go#L296)).
- The first Company made by `api -setup` follows the same rule (ORG-01 correction round 1): by
  default it has no head office, no Location and no branch; a head office is made only when the
  person answers yes (`-head-office yes`, or yes at the terminal question). A city or address is
  never taken as that answer. Its first branch, added from the admin screens, is an ordinary
  branch ([setup.go](../backend/internal/seed/setup.go)). A yes is audited in the same
  transaction as `settings.branch_classification` with `source: setup` and no user (none exists
  yet); *Head offices to review* shows it as chosen at first setup. A no writes no designation
  event. Head offices with no record stay "unknown" (correction round 2).
- Every change of a branch's kind or open state (create, edit, close, reopen, mapping in either
  direction, and Make head office / Convert to branch) first locks the Companies concerned in id
  order, then reads the stored state and checks it before writing. A confirmation to take away a
  head office names the exact Company, branch and change, and is refused if what the change would
  take away is different when it is saved (ORG-01 correction round 1).
- A Category, Sub-Category or Type can be deleted only when nothing is under it, no Company uses
  it, and no role or grant is tied to it
  ([group.go:541-600](../backend/internal/admin/group.go#L541-L600)). Deleting marks the row
  deleted; a Group administrator can restore it from the Recycle Bin.
- Companies and Branches are not deleted. A Company is closed or reopened (`status`); a Branch is
  closed or reopened (`is_active`). Their records stay.

### D2. Primary Business Type

| Check | Where | What it guarantees |
|---|---|---|
| Company create and type save | Backend validation, [group.go:687-714](../backend/internal/admin/group.go#L687-L714) | The chosen list has at least one Type, and the Primary is in the list |
| Saving the types | [group.go:716-732](../backend/internal/admin/group.go#L716-L732) | In one transaction: removes dropped Types, clears every primary flag, then sets exactly one |
| First Company from `api -setup` | [setup.go:127-132](../backend/internal/seed/setup.go#L127-L132) | The first chosen Type is Primary |
| Database | unique index `one_primary_type`; deferred constraint `company_primary_business_type` ([00044](../backend/internal/db/migrations/00044_primary_business_type.sql)) | The index allows **at most one** Primary. At commit, every Company the transaction touches must have **exactly one valid** Primary: the Type, its Sub-Category and Category are not deleted, and the Category is in the Company's Group. A transaction that would leave none, or an invalid link, is rolled back. A Company that was already inconsistent is left unchanged and listed by `api -org-check`. |

Behaviour when Types change:

- Changing the Primary: the save replaces it in the same transaction.
- Removing a Type that no document uses: allowed; branch mappings for that Type are removed with it.
- Removing a Type that documents use (even a deleted draft): the database refuses it through the
  foreign key from those documents, the whole save is rolled back, and the screen says the type
  cannot be removed because documents use it.

### D3. Hierarchy-based access control

How a grant is resolved ([engine.go:50-203](../backend/internal/authz/engine.go#L50-L203)):

| Grant level | What it opens |
|---|---|
| Group | Every active Company of the Group, **all their branches** |
| Business Category | Every Company of the Group that has at least one Type under that Category, **all its branches** |
| Business Sub-Category | Every Company that has at least one Type under that Sub-Category, **all its branches** |
| Type of Business | Every Company that has that Type (primary or not), **all its branches** |
| Company | That Company, all its branches |
| Branch | Only that Company's branch row. A grant at Company A's branch does not open Company B's branch at the same Location |

A role assignment names **exactly one** of these levels
([00003_access.sql:127-128](../backend/internal/db/migrations/00003_access.sql#L127-L128)), so
today a role cannot be given "at Type T, inside Company A, at Branch X" as one grant.

Inside a Company, the actions a user has come from the roles of every grant that applies,
minus Deny overrides, limited to the Company's enabled modules
([engine.go:400-451](../backend/internal/authz/engine.go#L400-L451)). Grants above Company level
count as **company-wide**. Branch grants are kept per branch and per screen
([engine.go:286-297](../backend/internal/authz/engine.go#L286-L297),
[authz.go:235-251](../backend/internal/authz/authz.go#L235-L251)), and the branches a query may
read are worked out for one screen and one action at a time
([finance/handler.go:168-176](../backend/internal/finance/handler.go#L168-L176)). Legacy Allow overrides have no branch or approval ceiling. B05 keeps them inactive in both modes.

Who enforces what:

- **Backend authorisation**: every Company route checks the user may open the Company and, when a
  branch is chosen, that branch ([http.go:27-56](../backend/internal/authz/http.go#L27-L56)); each
  route checks the action on the screen, company-wide or at the branch
  ([http.go:58-79](../backend/internal/authz/http.go#L58-L79)).
- **Application data layer**: queries run inside `db.InCompanyTx`, which sets the allowed
  Company and branches for the transaction and switches to the database role `erp_app`
  ([db.go:70-89](../backend/internal/db/db.go#L70-L89)).
- **PostgreSQL Row-Level Security**: business tables allow only rows of the allowed Company
  (`company_isolation`, for example
  [00005_sales.sql:124-138](../backend/internal/db/migrations/00005_sales.sql#L124-L138)), and a
  user whose right comes only from branch grants sees only those branches (`branch_limit`, for
  example [00005_sales.sql:140-144](../backend/internal/db/migrations/00005_sales.sql#L140-L144)).
  Some `branch_limit` policies limit reading only and leave writing to the backend check (for
  example journal lines, [00008_finance.sql:113-118](../backend/internal/db/migrations/00008_finance.sql#L113-L118)).
- **Frontend**: the menu shows only enabled modules and screens with View
  ([menu.ts:143-155](../frontend/src/lib/menu.ts#L143-L155)). This is display only; the backend
  decides.

**Scenario: a Company runs two Types across several branches, and a user is granted a role at
only one of those Types.** Checked by reading the code and by a test on the cloud test database on
14 December 2026 (a Sales Manager role granted at Type "Wholesale" only, in a Company with
"Food processing" as Primary and "Wholesale"):

| Question | Result today |
|---|---|
| Access to the matching Company | **Yes** |
| Access to all branches of that Company | **Yes** (`allBranches` true) |
| Access to the Company's other Types of Business | **Yes**; the invoice form offered both Types |
| Access to transactions of other Types | **Yes**; the user listed and created invoices of the other Type |
| Access to reports covering other Types | **Yes** by code reading; sales and purchase summaries can group by Type but have no Type filter tied to the user ([summary.go:99](../backend/internal/reports/summary.go#L99), [summary.go:165-167](../backend/internal/reports/summary.go#L165-L167)) |
| Access to other Companies that have the same Type | **Yes**; the user could open every Company of the Group with that Type |
| Modules seen | The Company's whole module list, including modules that come only from the other Type |

| Kind of isolation | Status today |
|---|---|
| Company-level access | Enforced (backend and RLS) |
| Branch-specific access | Enforced for Branch grants (backend and RLS) |
| Business-Type-specific access inside a Company | **Not enforced.** A Type, Sub-Category or Category grant only decides which Companies a user can open |
| Transaction-level isolation by Type | **Not enforced** |
| Module-level permission | Enforced per Company (the Company's enabled modules) |
| Action-level permission | Enforced per screen and action, company-wide or per branch; own-records-only and approval limits where configured |

### D4. Branch Business Type mapping

The mapping is stored, validated against the Company's Types, shown on the branch lists and in the
Whole tree view, and audited. What it limits depends on the operational scope rule
(`OPERATIONAL_SCOPE`, default off): with the rule off it is informational only; with the rule
enforced it limits entry and approval of the documents listed below. Before Step 00-B only the
admin screens read it ([company.go:67-80](../backend/internal/admin/company.go#L67-L80),
[locations.go:70](../backend/internal/admin/locations.go#L70),
[group.go:312](../backend/internal/admin/group.go#L312)).

Since Step 00-B it also decides which Types the operational views and the invoice, bill and order
forms offer at the branch, and, only when `OPERATIONAL_SCOPE=enforce`, which Types sales
invoices, quotations, orders, purchase bills, credit/debit notes and goods receipts may be entered
and approved with: a branch with no mapping takes none of them (422 `branch_not_ready`), and a
Type not mapped there is refused (422 `type_not_at_branch`)
([opscope.go:150-194](../backend/internal/opscope/opscope.go#L150-L194),
[OPERATIONAL_VIEWS.md](OPERATIONAL_VIEWS.md)). A head office is not needed for this: a Company
with no head office still needs a valid mapping on each branch where those documents are entered.

In either mode it does **not** restrict: menus, screens, modules, dashboards, reports, other
transactions (journals, payments, stock, POS, payroll, production) or user permissions in
general. With the rule off (the default), an empty mapping has no effect on entry.

### D5. Module configuration and inheritance

How a Company's modules are decided today:

1. A Category has a default list (a module is in the list or not).
2. A Sub-Category can **add** or **remove** a module, or **follow** the Category.
3. A Type of Business can **add** or **remove** a module, or **follow** the Sub-Category
   ([group.go:602-678](../backend/internal/admin/group.go#L602-L678)).
4. A Company with several Types gets a module when **any** of its Types has it (union).
5. The Company's own switch can turn a module **on** or **off**, or clear the switch so the module
   **follows** the Types again. Only Group administrators can change it, and Administration cannot
   be switched off ([company.go:668-738](../backend/internal/admin/company.go#L668-L738)).

The result is one module list for the whole Company: every branch and every user in the Company
works with the same list, whichever Type or branch they belong to. Within it, roles decide screens
and actions. A module switch grants no action: the permission query only keeps actions whose
module is enabled ([engine.go:447](../backend/internal/authz/engine.go#L447)).

### D6. Deleting and restoring

Since PR 30, the delete buttons for organisation masters do not erase rows:

- Categories, Sub-Categories, Types of Business and Locations get `deleted_at` and can be restored
  by a Group administrator from the Recycle Bin
  ([recyclebin.go](../backend/internal/admin/recyclebin.go)).
- Companies and Branches are closed and reopened, not deleted.

Link rows are rewritten when a setting is saved, not soft deleted: a Company's Types
(`company_business_types`), branch Type mappings (`branch_business_types`) and module switches.
Each save writes an audit entry.

---

## Section E. Known technical and logical limitations

These describe the current code. None of them is a business rule. Where a limitation conflicts with
an owner decision, the decision is named.

| No. | Limitation | Evidence |
|---|---|---|
| E1 | **No Business-Type isolation inside a Company.** A grant at Type, Sub-Category or Category level opens the whole Company (all branches, all Types, all documents, all reports) of every Company that has that Type. Conflicts with G1. Step 00-B: when the rule is enforced, such grants no longer count for entry, edit, approval and approval limits of invoices, bills, quotations and orders, or for credit/debit notes and goods receipts; everything else unchanged. G1 is not fully isolated. | D3, [engine.go:145-203](../backend/internal/authz/engine.go#L145-L203) |
| E2 | **Resolved by F16:** exactly one valid Primary is checked by the database at commit for every Company a transaction touches (migration `00044`). The index `one_primary_type` still stops a second Primary. A Company that was already inconsistent is not repaired automatically; `api -org-check` lists it. | D2, [ORG_INTEGRITY.md](ORG_INTEGRITY.md) |
| E3 | **Resolved:** removing a Type that documents use is refused with a clear message. The save is still rolled back, so the company's types stay as they were. | D2 |
| E4 | **Branch Business Type mapping limits entry only when the operational scope rule is enforced.** With `OPERATIONAL_SCOPE` off (the default) it restricts nothing and an empty mapping has no effect, which conflicts with G2, G3 and G4. With it enforced, sales invoices, quotations, orders, purchase bills, credit/debit notes and goods receipts need a mapped Type at the branch, and an unmapped branch takes none of them; other records, menus, modules and reports are not limited. | D4 |
| E5 | **Modules are per Company, not per branch or per Type.** A Company with a manufacturing Type and a trading Type shows Manufacturing to every user of the Company whose role allows it, at every branch. | D5 |
| E6 | **Many records carry no Business Type** (journals, payments, stock, POS, payroll, production, masters). This is not in itself a gap: G6a rules out a universal mandatory Type field. Which records need a business attribution is an open design detail (G6a). | C6 |
| E7 | **Resolved by Step ORG-01:** one active head office per Company is now a database constraint (partial unique index). Head offices set before ORG-01 have no recorded origin, because kind changes were not audited before. | C2 |
| E8 | **Location codes are unique in the Group by application check**; the database rule is only "no repeat of the same code and name" in the Group. Under G7 codes belong to each Company, so **no Group-wide code constraint is planned**. | [00035_shared_locations.sql:13-15](../backend/internal/db/migrations/00035_shared_locations.sql#L13-L15), [locations.go:111-120](../backend/internal/admin/locations.go#L111-L120) |
| E9 | **Only general modules exist**: finance, sales, purchase, inventory, manufacturing, POS, HR, payroll, reports and admin. There are no industry-specific modules for Petroleum, Fertilizer, Cement, Transport, Warehousing, Agriculture, Construction, Hospitality, Export or Import. | `modules` catalogue, [00004_catalogue.sql](../backend/internal/db/migrations/00004_catalogue.sql) |
| E10 | **Not verified one by one**: every report and dashboard under a Type-level grant. The conclusion in D3 comes from the shared authorisation code and one end-to-end test on sales invoices. | D3 |
| E11 | **Resolved:** Locations are company-owned (`00071`). View 08 stays future. | C2, G7 |
| E12 | **One role assignment names exactly one level**, so a Type, Sub-Category or Category role cannot be limited to a chosen Company and Branches. Conflicts with G1. | D3, [00003_access.sql:127-128](../backend/internal/db/migrations/00003_access.sql#L127-L128) |
| E13 | B05 closed the company-wide Allow exception path. Grant through a scoped role. | [F24](F24_ACCESS_ENFORCEMENT.md#deny-only-exceptions-in-both-modes) |
| E14 | **Documents silently take the Primary Type** when none is chosen (sales invoices, purchase bills). Conflicts with G6a for Company Common expenses and with G3. Step 00-B: only while the rule is off, and never for linked documents or draft edits. | C6 |
| E15 | **Resolved on this branch for Company Common journals:** allocation to Branches is built. Branch profitability before and after allocation is still partial. | C7 |
| E16 | **Resolved on this branch:** bank accounts have an owner Branch or Company Common, plus an optional operator list. | C7 |
| E17 | **A Company cannot have two branch rows on one `location_id`.** Two businesses of one Company at one address need two Location rows today (two codes). | [00035_shared_locations.sql:36](../backend/internal/db/migrations/00035_shared_locations.sql#L36) |

---

## Section F. Future architectural improvement requirements

These are **not built**. Each needs its own approved scope before work starts.

| No. | Requirement | Linked to |
|---|---|---|
| F1 | ~~Database guarantee of exactly one Primary Business Type per Company~~ (built in F16, migration `00044`). | E2 |
| F2 | ~~Clear message when a Type cannot be removed because documents use it~~ (built: the type save returns that message and changes nothing). | E3 |
| F3 | Delegated access as decided in G1: role templates plus explicit Company and Branch scope, business matching only inside that scope, each grant evaluated as an action-and-scope pair, server-side checks and row-level security to match. | E1, E12, E13, G1 |
| F4 | Operational Branch Business Type mapping as decided in G2 to G4: mapping required before business-specific entry and approval, empty means none, explicit All only over eligible choices, reporting kept separate. | E4, E14, G2, G3, G4 |
| F5 | Business attribution on the records that need it, chosen record by record (G6a). No universal mandatory Type field. | E6, G6a |
| F6 | ~~Database guarantee of one active head office per Company~~ (built in Step ORG-01). Location codes are unique per Company after G7-01. | E7, E8, G7 |
| F7 | Industry-specific modules, each added inside this architecture as a module switched on through the module lists, never as a separate hierarchy. | E9 |
| F8 | ~~Company-owned Locations as decided in G7~~ (built in G7-01, migrations `00071` and `00076`). E17 remains: one Company cannot keep two branch rows on one location. | E11, E17, G7 |
| F9 | ~~Head Office common expense and optional allocation to Branches as decided in G6a~~ (built for Company Common journals, `00075`). Branch profitability after allocation stays partial. F5 remains. | E15, G6a |
| F10 | ~~Bank account ownership and a separate per-user right to operate an account, as decided in G6b~~ (built, `00074`). | E16, G6b |
| F11 | Manual business configuration by an authorised administrator (modules, dashboard content, reports, entry options, specialised forms), as decided in G6. | E5, G6 |

Step 00-B (operational views 04, 05 and 07) is described in [OPERATIONAL_VIEWS.md](OPERATIONAL_VIEWS.md); see also Section G, "Step 00-B".

---

## Section G. Owner decision register (decided 14 December 2026)

The owner decided G1 to G7 on 14 December 2026. These are **target policies**. They do not change
today's runtime behaviour, and no implementation is authorised by recording them. Do not ask the
owner for these policy decisions again.

Each entry has five parts:

- **Owner decision**: the owner's policy, in substance.
- **Proposed details**: written by the developer to make the decision buildable. **Not owner
  decisions**; the owner may change them.
- **Current code**: what the software does today, with evidence.
- **Gap**: what is missing.
- **Acceptance example**: how a future build would be checked. All tests here are **proposed**;
  none exists yet.

Capability status words: **Implemented**, **Partial**, **Missing**, **Unverified**.

### G1. Delegated access design

**Owner decision.**

- Role templates say **what** a person may do. Explicit scope says **where**.
- For a normal operator, the administrator selects the Company and the authorised Branches. The
  applicable business is derived from the Branch where it is unambiguous.
- A Category, Sub-Category or Type assignment covers only its matching business activities
  **within the explicitly authorised Company and Branch scope**. One matching Type never expands
  into whole-Company rights, or into every other Company with the same Type.
- Wider Company or Group access is given through explicit grants only.
- Each grant is evaluated as a complete **action-and-scope pair**. A role in one Branch is never
  combined with rights granted elsewhere.
- Applicable deny rules are preserved, and every check is made on the server.
- A business mapping, a menu choice or a Primary Type cannot grant access.

**Proposed details (not owner decisions).** A grant holds a role, a Company (or the Group for
explicit group-wide grants), an optional list of Branches and an optional business filter
(Category, Sub-Category or Type). A business filter with no Company is refused. Overrides gain a
branch scope.

**Current code.**

| Part | Status | Evidence |
|---|---|---|
| Roles as templates of actions | Implemented | [00003_access.sql:88-110](../backend/internal/db/migrations/00003_access.sql#L88-L110) |
| Company and Branch grants | Implemented | D3 |
| Branch grant kept as a pair with its branch | Implemented | [engine.go:286-297](../backend/internal/authz/engine.go#L286-L297), [authz.go:235-251](../backend/internal/authz/authz.go#L235-L251) |
| Deny overrides, server checks, row-level security | Implemented | D3 |
| Business assignment limited to an authorised scope | **Partial** (Step 00-B, only when enforced): such grants no longer count for entry, edit, approval and approval limits of invoices, bills, quotations, orders, notes and goods receipts. Elsewhere a Type, Sub-Category or Category grant still opens every matching Company, all branches. Not fully isolated. | [engine.go:185-203](../backend/internal/authz/engine.go#L185-L203), D3 scenario |
| Grant with role, scope and business together | **Missing**: one assignment names exactly one level | [00003_access.sql:127-128](../backend/internal/db/migrations/00003_access.sql#L127-L128) |
| Per-user exceptions | Deny only. Stored Allows are inactive | [00003_access.sql:133-144](../backend/internal/db/migrations/00003_access.sql#L133-L144) |
| Mapping, menu or Primary Type grants nothing | Implemented today (they are not read by the permission code) | D4, [menu.ts:143-155](../frontend/src/lib/menu.ts#L143-L155) |

**Gap.** The single-level assignment constraint (E12) and the broad matching of business grants
(E1) are implementation gaps. See E13 for the separate B05 exception change.

**Acceptance example (proposed test).** *Operator:* a user gets "Sales clerk" for Company A,
Branch X only. They can enter a sales invoice at X for X's business, cannot open Branch Y, and
cannot open Company B even though B has the same Type. A Type grant for Type T in Company A,
Branches X and Y, opens only T's documents at X and Y.

### G2. Branch readiness

**Owner decision.**

- Companies can be created, and Branches set up, before any operational business mapping.
- An admin-only Head Office may stay unmapped, and may record authorised Company Common expenses
  (G6a).
- (Step ORG-01) A Head Office is optional; this rule applies only when the Company has one.
- Before business-specific operations begin at a Branch, it must have an explicit, valid mapping
  to the Company's own business activity.

**Proposed details (not owner decisions).** A Branch with no mapping shows "Not ready for business
entries" on the branch list. "Business-specific operation" means any document that carries a
business attribution (C6 list today).

**Current code.**

| Part | Status | Evidence |
|---|---|---|
| Company before Branches | Implemented | D1, PR 29 |
| Branch without a mapping | Implemented (allowed) | C3 |
| Mapping only to the Company's own Types | Implemented (database) | [00036_branch_business_types.sql:12](../backend/internal/db/migrations/00036_branch_business_types.sql#L12) |
| Mapping required before business-specific entry | **Partial** (Step 00-B): invoices, bills, quotations, orders, notes and goods receipts, only when `OPERATIONAL_SCOPE=enforce` | [opscope.go](../backend/internal/opscope/opscope.go) |

**Gap.** Off by default; other documents (POS, journals, payments, stock) do not read the mapping.

**Acceptance example (proposed test).** A new Branch with no mapping can be saved; a sales invoice
there is refused with "Map this branch to a business first"; the unmapped Head Office can still
record a Company Common expense.

### G3. Empty mapping and explicit All

**Owner decision.**

- An empty mapping allows **no** business-specific entry or approval. An empty list never means
  access to all Types.
- Where "All" is offered, it must be selected explicitly, and it covers only choices that are
  already eligible.
- "All" cannot widen a user's rights, and cannot get around the separate-branch rule of G5.
- Do not assume that "All" approves entries across several businesses.

**Proposed details (not owner decisions).** "All" is stored as the explicit list of eligible Types
at the time it is chosen, so a Type added later is not included automatically. This needs the
owner's confirmation before it is built.

**Current code.**

| Part | Status | Evidence |
|---|---|---|
| Empty mapping blocks business entry | **Partial** (Step 00-B): invoices, bills, quotations, orders, notes and goods receipts, only when `OPERATIONAL_SCOPE=enforce` | [opscope.go](../backend/internal/opscope/opscope.go) |
| Explicit All | **Partial**: the company-level choice in the selector is explicit and covers only eligible choices; a stored "All Types" list is not built | [OPERATIONAL_VIEWS.md](OPERATIONAL_VIEWS.md) |
| Documents default to the Primary Type when none is chosen | Only while the rule is off (older standalone entry); never for linked documents or draft edits | C6 |

**Gap.** Other documents (POS, journals, payments, stock) do not read the mapping; enforcement is
off by default until the administrator review.

**Acceptance example (proposed test).** A Branch with an empty mapping: invoice entry and approval
refused for every Type. A Branch mapped by explicit All for a Company with Types T1 and T2: entry
allowed for T1 and T2 only, **and only for each of them that is itself eligible at that Branch**:
under G5 a separate business needs its own Branch, so "All" never lets a fertilizer Branch take
cement entries. A user without the invoice right still cannot enter one.

### G4. Entry and approval are separate from reporting

**Owner decision.**

- The Branch mapping restricts business-specific **entries and approvals**, on the server. A
  Fertilizer-only Branch cannot submit or approve a Cement invoice.
- The Branch mapping does **not** decide reporting rights. Reporting uses explicit report
  permissions and an authorised Company, Branch and business scope.
- A person with separately authorised reporting scope may report across it, without gaining entry
  or approval rights.
- Historical reports stay accurate when today's mappings change.
- Do not give all reports to every user, and do not hide authorised reports only because of the
  active entry selection.

**Proposed details (not owner decisions).** Reports read the business recorded on each document,
never the Branch's current mapping.

**Current code.**

| Part | Status | Evidence |
|---|---|---|
| Report screens separate from entry screens | Implemented | [00004_catalogue.sql:53-56](../backend/internal/db/migrations/00004_catalogue.sql#L53-L56) |
| Report scope by Company and Branch | Implemented | D3, [statements.go:46-53](../backend/internal/finance/statements.go#L46-L53) |
| Report scope by business | **Missing** | [summary.go:99](../backend/internal/reports/summary.go#L99) |
| Entry and approval limited by Branch mapping | **Partial** (Step 00-B): invoices, bills, quotations, orders, notes and goods receipts when enforced; reports not limited | [opscope.go](../backend/internal/opscope/opscope.go) |
| History kept when mapping changes | Implemented for documents that carry a Type (the Type is stored on the document) | C6 |
| Every report and dashboard under scoped grants | **Unverified** | E10 |

**Gap.** Mapping is enforced at entry and approval only for the covered documents and only when
switched on; no business scope on reports (reports say what they cover).

**Acceptance example (proposed test).** *Operator:* at a Fertilizer-only Branch, submitting or
approving a Cement invoice is refused by the server. *Cross-branch reporting user:* a user with
only "view" on Sales reports for Company A, all Branches, sees every Branch's sales, and is refused
when trying to create or approve an invoice. After a Branch's mapping changes, last year's report
shows the same totals by business as before.

### G5. Branches by business activity

**Owner decision.**

- Separate businesses use separate operating Branches, even at one physical address. For example,
  "Palamu" for Fertilizer and "Palamu Cement" for Cement are distinct Branches.
- One operating Branch can use Sales, Purchase, Stock and specialised functions. Business
  activities are kept separate from software functions.
- This example does **not** create a blanket database rule of exactly one Type per Branch.

**Undecided detail (flagged, not decided).** Whether Retail and Wholesale of the **same** business
can share one Branch. This matters only if G4 enforcement must decide whether a Branch mapped to
two Types of one business may enter documents for both.

**Current code.**

| Part | Status | Evidence |
|---|---|---|
| Two Branches of one Company at one address | Implemented, but only as two Location rows with two codes | [00035_shared_locations.sql:36](../backend/internal/db/migrations/00035_shared_locations.sql#L36), [00002_organisation.sql:97](../backend/internal/db/migrations/00002_organisation.sql#L97) |
| One Branch uses several modules | Implemented (modules are per Company) | D5 |
| No one-Type-per-Branch limit | Implemented (several Types allowed) | [00036_branch_business_types.sql:10](../backend/internal/db/migrations/00036_branch_business_types.sql#L10) |

**Gap.** None in data. Enforcement belongs to G4.

**Acceptance example (proposed test).** *Two businesses at the same address:* Company A has
Branch "Palamu" mapped to Fertilizer and Branch "Palamu Cement" mapped to Cement, both at the same
street address. A Cement invoice is accepted at "Palamu Cement" and refused at "Palamu". Each
Branch has its own stock and document numbers.

### G6. Manual business configuration

**Owner decision.**

- A future design lets an authorised administrator configure, for each business, its modules,
  dashboard content, reports, entry options and specialised forms, by hand.
- Sales, Purchase and Stock are common, reusable capabilities for most businesses. Specialised
  forms and selection options are added without duplicating the common engines.
- Today's inheritance and Company enablement stay as the baseline.
- Reporting entitlements stay separate, as in G4.
- Module configuration never grants user rights.

**Proposed details (not owner decisions).** A business configuration is data attached to the Type
of Business (and optionally overridden per Company), read by the screens; it never appears in the
permission query.

**Current code.**

| Part | Status | Evidence |
|---|---|---|
| Module inheritance and Company switch | Implemented | D5 |
| Module switch grants no right | Implemented | [engine.go:447](../backend/internal/authz/engine.go#L447) |
| Per-business dashboard, reports, entry options, specialised forms | **Missing**; deferred (not part of Step 00-B, not enforced) | E5, E9 |

**Gap.** F11.

**Acceptance example (proposed test).** An administrator adds a specialised field to the Fertilizer
business's sales entry; it appears on Fertilizer invoices only, uses the same sales engine, and a
user without the invoice right still cannot open the form.

### G6a. Expense treatment (Option C, selected by the owner)

**Owner decision.**

- **Specific Branch expense:** recorded directly against the relevant Branch and its applicable
  business.
- **Company Common expense:** entered once at that Company's Head Office. It may stay entirely
  common, with no allocation. It is never forced into a Business Type, and the Company's Primary
  Type is never assigned silently.
- **Optional Branch allocation:** from the original Head Office expense, the amount can be
  distributed, at entry or later, to authorised Branches of the same Company, by percentage, by
  amount or equally. Any unallocated balance stays a Head Office common expense. The source entry
  is kept, with an auditable allocation history.
- A distribution changes **expense attribution only**. It never duplicates the expense, the
  payable, the payment or the bank movement.
- An allocation must not exceed the original expense. Allocated amounts plus the remaining common
  balance must reconcile to the original amount, including rounding.
- Branch profitability is shown before and after allocation, with Company totals unchanged.
- There is no universal mandatory Type field on every payment, journal, payroll, stock, POS or
  production record. Directly attributable business activity is kept apart from Company Common
  activity.

**Proposed details (not owner decisions).**

- Allocation posts an attribution entry that moves the expense between Branches through an
  inter-branch account, leaving the Company total, the payable and the bank untouched.
- Rounding: any paise left over stays in the Head Office residual (or goes to the last line; to be
  chosen).
- Percentages and amounts are entered per expense. Nothing is fixed in code, and no ratio,
  Company name or example is hardcoded.

**Undecided record-specific design choices (flagged).** Which of these need a business attribution,
and when: supplier bills for common services, payroll runs, stock adjustments and transfers, POS,
production orders, journal vouchers.

**Owner, 25 December 2026.** A Company with no Head Office enters a Company Common expense at
company level. No branch is used as a stand-in Head Office. Leftover paise stay in the
unallocated common balance. Business Type stays only on directly business documents.

**Current code.**

| Part | Status | Evidence |
|---|---|---|
| Specific Branch expense | Implemented (journal voucher, supplier bill or payroll run at that Branch) | C7 |
| Company Common expense at Head Office with no Type | Implemented for journal vouchers (they carry no Type). With no Head Office, booked at company level. | C6, [journals.go](../backend/internal/finance/journals.go) |
| Common expense on a supplier bill without a Type | **Missing**: the bill takes the Primary Type silently | [opscope.go](../backend/internal/opscope/opscope.go) (`ResolveType`, rule off) |
| Allocation to Branches, history, reconciliation | Built for an approved Company Common journal | C7, [allocations.go](../backend/internal/finance/allocations.go) |
| Branch profitability | Partial: per-Branch statements exist; no before-and-after view | [statements.go:46-53](../backend/internal/finance/statements.go#L46-L53) |
| Payment settlement against invoices or bills | Implemented, and it is a different thing from expense allocation | C7 |

**Gap.** F5, and branch profitability after allocation.

**Acceptance example (proposed test).** Worked example 1 below: the allocated amounts plus the
Head Office residual equal the original expense, the Company total and the single bank outflow do
not change, and an allocation above the original amount is refused.

### G6b. Bank account options (both can exist in one Company)

**Owner decision.**

- A **Company Common** bank account, usable across the Company's authorised Branches.
- Separate **Branch-specific** bank accounts for their own Branches.
- Either arrangement, or both together.
- These are kept separate: account ownership, a user's permission to operate the account, the
  paying account and the expense attribution.
- A shared Company account does not give all staff access to it.
- No cross-company use of an account through a Branch selector.
- A Branch-specific account is not assumed to pay for another Branch.

**Owner, 25 December 2026.** Accept the proposed detail. A bank account is owned by the Company
or by one Branch, plus a separate list of users allowed to operate it. Payment Branch and
account owner stay separate. No cross-company use.

**Current code.**

| Part | Status | Evidence |
|---|---|---|
| Company Common bank account | Implemented (`owner_branch_id` blank) | [00074_bank_ownership.sql](../backend/internal/db/migrations/00074_bank_ownership.sql) |
| Branch-specific bank account | Implemented | [bank_access.go](../backend/internal/finance/bank_access.go) |
| A user's right to operate a particular account | Implemented. Empty list keeps the earlier payment right. | [bank_access.go](../backend/internal/finance/bank_access.go) |
| No cross-company use | Implemented | C7 |
| Branch account cannot pay for another Branch | Implemented | [payments.go](../backend/internal/finance/payments.go) |
| Payment's Branch kept apart from the account | Implemented | [00009_finance_settlement.sql:13-18](../backend/internal/db/migrations/00009_finance_settlement.sql#L13-L18) |

**Gap.** None for the decided G6b detail. An empty operator list keeps the earlier payment right.

**Acceptance example (proposed test).** Worked example 2 below: a Palamu expense paid from the
Company Common account or from Palamu's own account stays attributed to Palamu; another Branch's own
account is not offered without authority; a user not allowed to operate the Company Common account
cannot pay from it; no account of another Company can be chosen.

### Worked examples (documentation only)

Amounts and percentages are illustrative and configurable. Branch names are placeholders.

**Example 1. Common salary at Head Office, paid once, allocated later.**

1. An authorised user records INR 30,000 of common salary expense once at Head Office, and pays it
   once from the Company Common bank account.
2. Before allocation, INR 30,000 stays common at Head Office.
3. Later it is distributed 50%, 30% and 20% to three Branches.

| | Head Office | Branch X | Branch Y | Branch Z | Company total | Bank outflow |
|---|---|---|---|---|---|---|
| Before allocation | 30,000 | 0 | 0 | 0 | 30,000 | one payment of 30,000 |
| After allocation (50 / 30 / 20) | 0 (residual) | 15,000 | 9,000 | 6,000 | 30,000 | the same single payment of 30,000 |
| Unallocated option | 30,000 | 0 | 0 | 0 | 30,000 | the same single payment of 30,000 |

Each Branch's profit before allocation excludes the salary; after allocation it is lower by its
share. The Company's profit is the same in every row. The bank shows one outflow of INR 30,000.

On this branch: step 1 is a Company Common journal. With no Head Office it books at company
level. Step 3 allocation is built (C7).

**Example 2. A Palamu expense, two ways to pay.**

One expense of the Palamu Branch, shown with two alternative ways to pay it:

| Paid from | Expense attributed to | Allowed |
|---|---|---|
| The Company Common bank account (by a user allowed to operate it) | Palamu | Yes |
| Palamu's own bank account | Palamu | Yes |
| Another Branch's own bank account (for example Branch Y's) | | **No**, unless that account's owner has authorised it |

On this branch: a Palamu-owned account and the refusal of another Branch's account are built
(G6b).

### G7. Independent Company Locations

**Owner decision.** This supersedes the earlier shared-Location target.

- Each Company manages its own Location identity, code, name and address.
- Two Companies can operate at the same physical address while keeping independent records.
- No cross-company synchronisation of edits, identity, status, branch settings or access.
- Locations are never deduplicated by matching address or name.
- A future Location Wise view (operational view 08, [OPERATIONAL_VIEWS.md](OPERATIONAL_VIEWS.md)) must respect Company ownership.
- Location stays inside Level 6.

**Same street address versus same `location_id`.** A street address is text. Two records with the
same address are still two records, and nothing joins or merges them. A `location_id` is one row:
before the G7 build, every Company branch pointing to the same `location_id` got the same code, name
and address through `syncLocation`. Since the G7 build (G7-01, migration 00071, see
[handoffs/G7-01.md](handoffs/G7-01.md)) every location row belongs to one Company, so `syncLocation`
reaches that Company's branches only.

**Options compared.**

| Option | What it means | Fit with G7 |
|---|---|---|
| Separate operating records at one address | Each Company (and each business Branch) has its own Location record with its own code; the address may repeat | Fits |
| One Company-owned Location carrying several Branch codes | One Location record of one Company, several branch rows on it | Needs the `UNIQUE (company_id, location_id)` rule changed ([00035_shared_locations.sql:36](../backend/internal/db/migrations/00035_shared_locations.sql#L36)); no gain over the first option |

**Recommended (simplest) option, proposed.** Separate operating records: every `locations` row
belongs to exactly one Company, and cross-company synchronisation stops. Each existing Location
used by more than one Company is split into one Location per Company, each keeping the values its
branch row already holds. **Branch ids do not change**, so documents, stock, numbering series,
grants and audit history stay attached as they are.

**Unresolved migration decision (for the owner).** Keep the `locations` table and give each row a
Company, or retire it and keep the Location identity on the `branches` row, which already has a
Company, code, name and address.

**Current code.**

| Part | Status | Evidence |
|---|---|---|
| Company's own branch identity, kind, GSTIN, status | Implemented | C2 |
| Company-owned Location code, name, address | Built (`00071`) | C2, E11 |
| No merge by address or name | **Missing** in history: migration 00035 merged by code and name | [00035_shared_locations.sql:20-33](../backend/internal/db/migrations/00035_shared_locations.sql#L20-L33) |
| Location Wise view | **Future** view 08; not built in Step 00-B and needs separate approval | [OPERATIONAL_VIEWS.md](OPERATIONAL_VIEWS.md) |

**Acceptance example (proposed test).** *Two Companies at the same address:* Company A and Company
B each record a Location at one street address. Renaming Company A's Location, closing it, or
changing its settings or access leaves Company B's Location exactly as it was. Saving a third
Location with the same address does not merge it with either.

### Rollout considerations (for any future build of G1 to G7)

- **Existing shared Locations:** split per Company as in G7, keeping every branch id; no data moves
  between Companies.
- **Unconfigured Branches:** list every Branch with no mapping and have an administrator review it
  **before** G2 to G4 enforcement is switched on. An unmapped Branch is never treated as "All".
- **Historic records:** keep the Business Type each document recorded. No historical
  reclassification.
- **Role assignments:** today's Type, Sub-Category and Category grants open whole Companies. Before
  G1 is switched on, each such grant is reviewed and given an explicit scope by an administrator.
  No grant is widened automatically.
- **No production data updates** without the owner's approval of the migration itself.

### Step 00-B (operational views)

Step 00-B built views **04 Business Type Wise**, **05 Company Wise** (the default) and **07 Branch
Wise**, one shared eligibility rule for invoices, bills, quotations and orders (also checked at
credit/debit notes and goods receipts), scoped approval limits, and an administrator review
script. The rule is switched off by default (`OPERATIONAL_SCOPE`); compatibility mode keeps the
old behaviour except that linked drafts keep their source's Branch and Type. Correction round 2
added: open entry forms keep their work through a same-Company switch, a cleared Branch or Type
must be chosen again before saving, CSV imports need scoped IMPORT and CREATE at each row's Branch,
detail and list buttons follow the server's own decision, and the review script covers notes and
goods receipts and keeps setup, grant review and document checks apart. G1 stays partial. The
other seven views are future work, each needing separate approval. Details, status of G1 to G7 and limitations:
[OPERATIONAL_VIEWS.md](OPERATIONAL_VIEWS.md).

---

## Section H. Architecture protection and change-control rules

1. No AI agent or developer may independently:
   - add an organisational level;
   - remove an organisational level;
   - merge organisational levels;
   - rename organisational levels;
   - reorder organisational levels;
   - restructure the approved business hierarchy.
2. Any such change needs the project owner's explicit prior approval.
3. All future work on database architecture, backend architecture, frontend architecture,
   authentication, authorisation, permissions, accounting, inventory, taxation, reporting,
   business processes, industry-specific modules and operational navigation must preserve the six
   levels and their business relationships (Sections A and B).
4. If a future requirement conflicts with this architecture, **stop and report the conflict to the
   project owner before implementation**. Do not resolve it by changing the business structure.
5. Technical improvements that preserve the approved business architecture may be considered
   separately, within their authorised development scope.
6. Do not turn a current limitation (Section E) into a permanent rule, and do not describe a future
   requirement (Section F) as built.
7. A new industry is added inside this architecture: as Categories, Sub-Categories and Types of
   Business in the data, and as modules switched on through the module lists. It never gets a
   separate hierarchy, and no industry name is hardcoded as a dependency.
8. Existing database and code identifiers are not renamed as part of documentation work.
9. The owner decisions in Section G are target policy. Building any of them needs its own approved
   scope; recording them changes no runtime behaviour. Do not re-ask the owner a decided policy;
   ask only about details marked undecided or proposed.
10. Never merge or deduplicate Locations by matching address or name, and never synchronise
    anything between Companies through a Location.
