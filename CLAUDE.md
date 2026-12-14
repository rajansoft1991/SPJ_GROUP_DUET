# SPJ_GROUP_DUET: instructions for AI agents and developers

## Project name

This project is **SPJ_GROUP_DUET**. Always use that name. "SPJ ERP" (spj_erp) is a different,
older project; do not use that name or that project for this work.

## Permanent organisation architecture (final and locked)

Approved by the project owner, Rajan Jaiswal, on 14 December 2026. Full text and the map to the
code: [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md). Read it before any database, security,
permission, accounting, inventory, reporting or module work.

The six levels, in this order:

1. Group of Companies
2. Business Category
3. Business Sub-Category
4. Type of Business
5. Company
6. Branch / Location

Permanent business rules:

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

Long-term vision: the same architecture serves many industries (Trading, Manufacturing,
Petroleum, Transport, Warehousing, Agriculture, Retail, Service, Construction, Hospitality and
future ones). New industries must be independently extensible within it.

Protection:

- All future development, database design, security improvements, permission systems,
  accounting systems, inventory systems, reporting systems and business modules must preserve
  this architecture.
- No AI agent or developer may independently modify, remove, merge, rename or restructure the
  six levels without the owner's explicit prior approval.
- Technical improvements that preserve the approved business structure are permitted within
  their authorised scope.
- If a future requirement conflicts with this architecture, report the conflict to the owner
  before proceeding.
