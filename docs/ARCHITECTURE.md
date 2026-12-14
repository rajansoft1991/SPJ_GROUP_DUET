# SPJ_GROUP_DUET: permanent organisation architecture

**Status: final and locked.** Approved by the project owner on 14 December 2026. Corrected and
checked against the code on 14 December 2026 (Step 00-A).

SPJ_GROUP_DUET is an independent ERP platform. All development must be based exclusively on its
own approved business requirements and architecture.

This file is the baseline for all future work. Every AI agent and developer reads it before
changing the database, backend, frontend, sign-in, permissions, accounting, inventory, taxation,
reporting, business processes, industry modules or navigation.

How to read it:

- **Sections A, B and H** are the owner's permanent decisions. They change only with the owner's
  explicit prior approval.
- **Sections C, D and E** describe the code as it is today. They are facts to check, not rules. A
  limitation in Section E is not a business rule.
- **Section F** lists improvements that are needed but **not built**.
- **Section G** lists questions only the owner can answer. Nobody decides them on the owner's
  behalf.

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

### Shared physical Locations (approved design, inside Level 6)

15. A physical Location belongs to a Group.
16. Several Companies of the same Group may operate at the same physical Location.
17. Each participating Company keeps its own company-specific Branch identity there.
18. A shared Location keeps each Company's accounting, inventory, taxation, transactions,
    ownership, reporting and permissions separate.
19. Sharing a physical Location never automatically shares business data or access permissions.
20. Branch / Location stays Level 6. The shared Location is not a seventh level.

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
| 6 Branch / Location: physical Location | `locations` | `group_id` | [00035_shared_locations.sql:6-16](../backend/internal/db/migrations/00035_shared_locations.sql#L6-L16) |
| 6 Branch / Location: Company Branch | `branches` | `company_id`, `location_id` | [00002_organisation.sql:88-98](../backend/internal/db/migrations/00002_organisation.sql#L88-L98), [00035_shared_locations.sql:18-37](../backend/internal/db/migrations/00035_shared_locations.sql#L18-L37) |
| Branch to Type | `branch_business_types` | `branch_id`, `company_id`, `business_type_id` | [00036_branch_business_types.sql](../backend/internal/db/migrations/00036_branch_business_types.sql) |

The names in the code (`company_groups`, `locations`, `branches`) differ from the level names, but
each maps to exactly one approved level. They are not renamed.

Integrity the database enforces today:

- Codes are unique per parent: Category per Group, Sub-Category per Category, Type per
  Sub-Category, Company per Group, Branch per Company. Since PR 30 the first three are partial
  unique indexes that ignore deleted rows
  ([00037_recycle_bin.sql:44-51](../backend/internal/db/migrations/00037_recycle_bin.sql#L44-L51)).
- A Company can only be linked to Types of Business of its own Group (trigger
  `company_business_types_same_group`,
  [00002_organisation.sql:64-86](../backend/internal/db/migrations/00002_organisation.sql#L64-L86)).
- At most one Primary Business Type per Company (unique index `one_primary_type`,
  [00002_organisation.sql:61](../backend/internal/db/migrations/00002_organisation.sql#L61)). See
  Section E2 for what this does not guarantee.
- One Branch per Company at a Location (`UNIQUE (company_id, location_id)`).
- A Branch can only carry Types of Business that its own Company has (composite foreign keys in
  [00036_branch_business_types.sql:6-13](../backend/internal/db/migrations/00036_branch_business_types.sql#L6-L13)).

### C2. Shared physical Location and Company Branch

A `locations` row is the physical place, kept once for the Group. Each Company that works there has
its own `branches` row pointing to it. All business records (sales, purchases, stock, journals,
payroll, POS and so on) reference the **Company's own branch row**, never the Location.

| Field | Where it is kept | Behaviour today | Code reference |
|---|---|---|---|
| Location Code | `locations.code`, copied to `branches.code` | **Shared and synchronised.** Changing it updates every linked branch row. Unique within the Group for new codes (application check). | [locations.go:112-127](../backend/internal/admin/locations.go#L112-L127), [locations.go:292-306](../backend/internal/admin/locations.go#L292-L306) |
| Location Name | `locations.name`, copied to `branches.name` | **Shared and synchronised**, like the code. | same as above |
| Address | `locations.address`, copied to `branches.address` | **Shared and synchronised**, like the code. | same as above |
| Who may change code, name or address | | From a Company's branch screen, only a Group administrator can change them when another Company also uses the Location, because the change reaches every Company there. | [company.go:331-336](../backend/internal/admin/company.go#L331-L336) |
| Branch Identity | `branches.id` | **Company-specific.** Stock, document numbers, vouchers, payroll and branch-level grants all hang on this id. | [00035_shared_locations.sql:1-4](../backend/internal/db/migrations/00035_shared_locations.sql#L1-L4) |
| Branch Kind | `branches.kind` (head office, branch, plant, warehouse, store, office) | **Independent per Company.** The same Location can be one Company's head office and another's warehouse. One active head office per Company is an application check, not a database constraint. | [company.go:197-206](../backend/internal/admin/company.go#L197-L206), [company.go:368-370](../backend/internal/admin/company.go#L368-L370) |
| GSTIN | `branches.gstin` | **Independent per Company.** Blank means the Company's own GSTIN is used. Its state code must match the Location's state. | [00019_einvoice.sql:14](../backend/internal/db/migrations/00019_einvoice.sql#L14), [company.go:127-150](../backend/internal/admin/company.go#L127-L150) |
| Branch Status | `branches.is_active` | **Independent per Company.** Taking a Company off a Location closes only its branch row; its records stay. A Company's head office cannot be closed. | [locations.go:178-195](../backend/internal/admin/locations.go#L178-L195) |
| Business Type Mapping | `branch_business_types` | **Independent per Company branch row.** Descriptive only (Section D4). | [company.go:153-180](../backend/internal/admin/company.go#L153-L180) |
| Location deletion | `locations.deleted_at` | A Location can be deleted (soft delete, restorable from the Recycle Bin) only if no Company has ever had a branch there. | [locations.go:345-376](../backend/internal/admin/locations.go#L345-L376) |

### Diagram C1. One shared Location, two Company Branches

Placeholders only.

```mermaid
flowchart TB
    subgraph G["Group of Companies: Group G"]
        L["Physical Location X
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

Nothing links Company A's records to Company B's records through the Location.

### C3. Branch business type mapping

`branch_business_types` stores which of its Company's Types of Business a branch row runs.

```mermaid
erDiagram
    COMPANY ||--|{ COMPANY_BUSINESS_TYPE : "has one or more, one Primary"
    BUSINESS_TYPE ||--o{ COMPANY_BUSINESS_TYPE : "used by zero or more"
    COMPANY ||--o{ BRANCH : "has zero or more"
    LOCATION ||--o{ BRANCH : "hosts company branches"
    BRANCH ||--o{ BRANCH_BUSINESS_TYPE : "carries zero or more"
    COMPANY_BUSINESS_TYPE ||--o{ BRANCH_BUSINESS_TYPE : "carried by zero or more branches"
```

The mapping is descriptive today: it is shown on the branch screens and checked when saved, but it
does not limit menus, modules, documents or permissions (Section D4).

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
| `role_assignments` | A role given to a user at **exactly one** of: Group, Category, Sub-Category, Type, Company, Branch | [00003_access.sql:112-129](../backend/internal/db/migrations/00003_access.sql#L112-L129) |
| `user_permission_overrides` | Allow or deny one action on one screen for one user in one Company | [00003_access.sql:133-144](../backend/internal/db/migrations/00003_access.sql#L133-L144) |

### C6. Business Type on transactions

These documents carry a required `business_type_id`, which must be one of the Company's Types
(database foreign key). The form defaults to the Company's Primary Type:

- sales invoices ([00005_sales.sql:66](../backend/internal/db/migrations/00005_sales.sql#L66), [00005_sales.sql:97-98](../backend/internal/db/migrations/00005_sales.sql#L97-L98))
- quotations and sales and purchase orders (`orders`, [00010_orders.sql:11](../backend/internal/db/migrations/00010_orders.sql#L11))
- credit and debit notes (`notes`, [00011_notes.sql:13](../backend/internal/db/migrations/00011_notes.sql#L13))
- purchase bills ([00006_purchase.sql:31](../backend/internal/db/migrations/00006_purchase.sql#L31))
- goods receipts ([00012_receipts.sql:14](../backend/internal/db/migrations/00012_receipts.sql#L14))

These records do **not** carry a Business Type: journals, payments and receipts, stock adjustments
and transfers, POS sales and returns, payroll and HR records, production orders, and the masters
(customers, suppliers, items, accounts). They are kept per Company and, where it applies, per
branch.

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
- A Company can be created with no branch; the first Location mapped to it becomes its head
  office (PR 29, [locations.go:134-176](../backend/internal/admin/locations.go#L134-L176)).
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
| First Company from `api -setup` | [setup.go:102-106](../backend/internal/seed/setup.go#L102-L106) | The first chosen Type is Primary |
| Database | unique index `one_primary_type` | **At most one** Primary per Company. It does not stop a Company from having none. |

Behaviour when Types change:

- Changing the Primary: the save replaces it in the same transaction.
- Removing a Type that no document uses: allowed; branch mappings for that Type are removed with it.
- Removing a Type that documents use (even a deleted draft): the database refuses it through the
  foreign key from those documents, the whole save is rolled back, and the screen shows only
  "Something went wrong" (checked on the cloud test database on 14 December 2026). See Section E3.

### D3. Hierarchy-based access control

How a grant is resolved ([engine.go:50-203](../backend/internal/authz/engine.go#L50-L203)):

| Grant level | What it opens |
|---|---|
| Group | Every active Company of the Group, **all their branches** |
| Business Category | Every Company of the Group that has at least one Type under that Category, **all its branches** |
| Business Sub-Category | Every Company that has at least one Type under that Sub-Category, **all its branches** |
| Type of Business | Every Company that has that Type (primary or not), **all its branches** |
| Company | That Company, all its branches |
| Branch | Only that Company's branch row. A grant at Company A's branch at a shared Location does not open Company B's branch there |

Inside a Company, the actions a user has come from the roles of every grant that applies, plus
allow overrides, minus deny overrides, limited to the Company's enabled modules
([engine.go:400-451](../backend/internal/authz/engine.go#L400-L451)). Grants above Company level
count as **company-wide**; only Branch grants are limited to branches.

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

The mapping is **descriptive (informational) only**. It is stored, validated against the Company's
Types, shown on the branch lists and in the Whole tree view, and audited. Only the admin screens
read it ([company.go:67-80](../backend/internal/admin/company.go#L67-L80),
[locations.go:70](../backend/internal/admin/locations.go#L70),
[group.go:312](../backend/internal/admin/group.go#L312)).

It does **not** currently restrict: which Types a document at that branch may use (the sales
invoice offers all of the Company's Types,
[invoices.go:999-1006](../backend/internal/sales/invoices.go#L999-L1006)), menus, screens, modules,
dashboards, API operations, transaction entry, sales, purchase, inventory, accounting, reports or
user permissions. An empty mapping currently has no effect on anything.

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
and actions.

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

These describe the current code. None of them is a business rule.

| No. | Limitation | Evidence |
|---|---|---|
| E1 | **No Business-Type isolation inside a Company.** A grant at Type, Sub-Category or Category level opens the whole Company (all branches, all Types, all documents, all reports) of every Company that has that Type. | D3, [engine.go:145-203](../backend/internal/authz/engine.go#L145-L203) |
| E2 | **"Exactly one Primary" is enforced by the application only.** The database allows zero Primary Types for a Company (for example after a direct SQL change). All Companies on the cloud test database have exactly one today. | D2 |
| E3 | **Removing a Type that documents use fails with a general error** ("Something went wrong") instead of a clear message. Data stays correct because the save is rolled back. | D2 |
| E4 | **Branch Business Type mapping is descriptive only.** It restricts nothing. | D4 |
| E5 | **Modules are per Company, not per branch or per Type.** A Company with a manufacturing Type and a trading Type shows Manufacturing to every user of the Company whose role allows it, at every branch. | D5 |
| E6 | **Many records carry no Business Type** (journals, payments, stock, POS, payroll, production, masters), so they cannot be split by Type today. | C6 |
| E7 | **One active head office per Company** is an application check, not a database constraint. | C2 |
| E8 | **New Location codes are unique in the Group by application check**; the database rule is only "no repeat of the same code and name". | [00035_shared_locations.sql:12-15](../backend/internal/db/migrations/00035_shared_locations.sql#L12-L15) |
| E9 | **Only general modules exist**: finance, sales, purchase, inventory, manufacturing, POS, HR, payroll, reports and admin. There are no industry-specific modules for Petroleum, Fertilizer, Cement, Transport, Warehousing, Agriculture, Construction, Hospitality, Export or Import. | `modules` catalogue, [00004_catalogue.sql](../backend/internal/db/migrations/00004_catalogue.sql) |
| E10 | **Not verified one by one**: every report and dashboard under a Type-level grant. The conclusion in D3 comes from the shared authorisation code and one end-to-end test on sales invoices. | D3 |

---

## Section F. Future architectural improvement requirements

These are **not built**. Each needs its own approved scope before work starts.

| No. | Requirement | Linked to |
|---|---|---|
| F1 | Database guarantee of exactly one Primary Business Type per Company (for example a deferred constraint trigger). | E2 |
| F2 | Clear message when a Type cannot be removed because documents use it. | E3 |
| F3 | After the owner decides G1: Business-Type-level isolation inside a Company, if approved (grants, document lists, reports, row-level security). | E1, G1 |
| F4 | After the owner decides G2 to G5: operational Branch Business Type mapping, if approved (which Types a branch's documents may use, and possibly which modules a branch shows). | E4 |
| F5 | After the owner decides G6: a Business Type on more records, if approved. | E6 |
| F6 | Database guarantee of one active head office per Company, and of unique Location codes in a Group. | E7, E8 |
| F7 | Industry-specific modules, each added inside this architecture as a module switched on through the module lists, never as a separate hierarchy. | E9 |

---

## Section G. Pending business decisions requiring owner approval

Nobody decides these on the owner's behalf. Until the owner decides, the current behaviour in
Section D stays as it is.

| No. | Question |
|---|---|
| G1 | Should a role granted at a Type of Business (or a Sub-Category, or a Category) give access to the **whole Company**, as today, or only to that Type's documents, reports and modules inside the Company? |
| G2 | Must every Branch have at least one Business Type? |
| G3 | Does an empty Branch Business Type mapping mean **all** of the Company's Types, or **none**? |
| G4 | Should Branch Business Type mapping restrict documents, modules, menus or permissions, and for which operations is it mandatory? |
| G5 | Should modules be decided per Branch or per Type inside a Company, rather than once for the whole Company as today? |
| G6 | Should payments, journals, stock, POS, payroll and production records carry a Business Type? |
| G7 | Should the shared-Location split stay exactly as built (code, name and address shared and kept the same; kind, GSTIN, status and type mapping kept per Company)? It was approved on 13 December 2026; this would confirm it as permanent. |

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
