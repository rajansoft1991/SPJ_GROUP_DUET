# SPJ_GROUP_DUET: permanent organisation architecture

**Status: final and locked.** Approved by the project owner, Rajan Jaiswal, on 14 December 2026.

This is the baseline for all future work on SPJ_GROUP_DUET. It may only be changed with the
owner's explicit prior approval. Every AI agent and developer reads this file before changing
the database, security, permissions, accounting, inventory, reporting or any business module.

## 1. Final organisation hierarchy

The following six-level organisation architecture is final:

| Level | Name |
|---|---|
| Level 1 | Group of Companies |
| Level 2 | Business Category |
| Level 3 | Business Sub-Category |
| Level 4 | Type of Business |
| Level 5 | Company |
| Level 6 | Branch / Location |

## 2. Permanent business rules

- A Group can have multiple Business Categories.
- A Business Category can have multiple Sub-Categories.
- A Sub-Category can have multiple Types of Business.
- A Type of Business can be associated with multiple Companies.
- A Company can have multiple Types of Business.
- One business type must be the Primary Business Type.
- A Company can have multiple Branches / Locations.
- Preserve hierarchy-based access control.
- Preserve business-type-based module applicability.
- Preserve company-level module configuration.

## 3. Long-term product vision

The platform must support multiple industries through the same organisation architecture,
including:

- Trading ERP
- Manufacturing ERP
- Petroleum ERP
- Transport ERP
- Warehousing ERP
- Agriculture ERP
- Retail ERP
- Service ERP
- Construction ERP
- Hospitality ERP
- Future additional industries

New industries must be independently extensible within the approved organisation architecture.

## 4. Permanent architecture protection

All future development, database design, security improvements, permission systems, accounting
systems, inventory systems, reporting systems and business modules must preserve this approved
organisation architecture.

No AI agent or developer may independently modify, remove, merge, rename or restructure these
six organisational levels without explicit prior approval from the project owner.

Technical improvements that preserve the approved business structure are permitted within their
authorised scope.

If any future requirement conflicts with this architecture, report the conflict to the owner
before proceeding.

## 5. How the code implements it today (14 December 2026)

This section is a map for developers. It describes the implementation; it does not change the
rules above.

| Level | Database | Screen (menu Group Business, group admins) |
|---|---|---|
| 1 Group of Companies | `company_groups` | Group Company |
| 2 Business Category | `business_categories` (`group_id`) | Business Category |
| 3 Business Sub-Category | `business_sub_categories` (`category_id`) | Business Sub-Category |
| 4 Type of Business | `business_types` (`sub_category_id`) | Type of Business |
| 5 Company | `companies` (`group_id`), linked to its types through `company_business_types` (`is_primary`) | Company |
| 6 Branch / Location | `locations` (made once for the group) and `branches` (one row for each company that works at a location, with that company's code, kind and GSTIN); `branch_business_types` limits a branch to some of its company's types | Branch Location, and Administration → This company's branches |

- **Tree above the company is strict:** a type of business has one sub-category, a sub-category
  one category, and a category one group.
- **Company and types are many-to-many:** a company links to one or more types of business of
  its own group, possibly under different categories. Exactly one is primary; the app requires
  it on every save, and the index `one_primary_type` allows no more than one.
- **Access control follows the tree:** `role_assignments` grants a role at exactly one level
  (group, category, sub-category, type, company or branch) and it covers everything below it.
  Business tables carry `company_id` (and `branch_id` where it applies), and isolation is
  enforced by the Go data layer and by PostgreSQL row-level security.
- **Modules follow the tree:** a business category sets the default module list
  (`business_category_modules`), a sub-category and a type of business add to it or take from
  it (`business_sub_category_modules`, `business_type_modules`), a company's modules come from
  its types, and `company_modules` switches a module on or off for one company.
- **Nothing is deleted for good:** deleting a category, sub-category, type or location marks it
  deleted; it can be put back from the Recycle Bin.

## 6. Rules for future work

- Keep the six levels, their names and their order. Do not add, remove, merge, rename or
  restructure a level without the owner's written approval.
- A new industry (for example Petroleum, Transport or Hospitality) is added inside this
  architecture: as business categories, sub-categories and types of business in the data, and
  as new modules switched on through the module lists. It does not get a separate hierarchy.
- New features, tables and reports scope their data by company and, where it applies, branch,
  and respect grants made at any level of the tree.
- If a requirement does not fit this architecture, stop and report the conflict to the owner
  before writing code.
