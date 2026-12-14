# SPJ_GROUP_DUET: instructions for AI agents and developers

## Project identity

This project is **SPJ_GROUP_DUET**, and that is its only project name.

SPJ_GROUP_DUET is an independent ERP platform. All development must be based exclusively on its
own approved business requirements and architecture.

Do not rename existing database, application or source code identifiers just to change names.

## Permanent organisation architecture (final and locked)

Approved by the project owner on 14 December 2026. The full baseline, with the map to the code,
the current limitations and the open owner decisions, is in
[docs/ARCHITECTURE.md](docs/ARCHITECTURE.md). Read it before any work on the database, backend,
frontend, sign-in, permissions, accounting, inventory, taxation, reporting, business processes,
industry modules or navigation.

The six levels, in this order:

1. Group of Companies
2. Business Category
3. Business Sub-Category
4. Type of Business
5. Company
6. Branch / Location

Permanent business rules and relationships:

- One Group can have multiple Business Categories.
- One Business Category can have multiple Business Sub-Categories.
- One Business Sub-Category can have multiple Types of Business.
- One Type of Business can be associated with multiple Companies.
- One Company can be associated with multiple Types of Business. Companies and Types of Business
  are **many-to-many**; the whole model is not a single-parent tree.
- One Company can operate across multiple Business Sub-Categories and Business Categories within
  its Group.
- Every Company must have exactly one Primary Business Type.
- One Company can have multiple Branches / Locations.
- A Company may be created before its Branches are configured.
- Preserve hierarchy-based access control, business-type-based module applicability and
  company-level module configuration.

Shared physical Locations (inside Level 6, not a seventh level):

- A physical Location belongs to a Group, and several Companies of the Group may operate there.
- Each Company keeps its own company-specific Branch identity at that Location.
- Each Company's accounting, inventory, taxation, transactions, ownership, reporting and
  permissions stay separate. Sharing a Location never shares business data or access.

Multi-industry vision: Trading, Manufacturing, Petroleum, Fertilizer, Cement, Transport,
Warehousing, Agriculture, Retail, Services, Construction, Hospitality, Export, Import and future
industries, each independently extensible within this architecture. Categories, Sub-Categories and
Types of Business stay configurable data; never hardcode an industry as an architectural
dependency.

## Before you rely on the current code

docs/ARCHITECTURE.md separates the permanent rules (Sections A, B, H) from what the code does
today (C, D), its known limitations (E), future requirements (F) and decisions only the owner can
make (G). In short, today:

- A grant at Type, Sub-Category or Category level opens the **whole Company**, not one Type's data.
- Branch Business Type mapping is **descriptive only**; it restricts nothing.
- "Exactly one Primary Business Type" is enforced by the application; the database only stops
  more than one.
- Modules are decided once per Company (union of its Types, then the Company's own on, off or
  follow switch), not per branch or per Type.
- Only general modules exist; no industry-specific module is built yet.

Do not present a limitation as a business rule, or a future requirement as built. Do not decide a
Section G question yourself.

## Protection and change control

- No AI agent or developer may independently add, remove, merge, rename, reorder or restructure
  the six organisational levels or the approved business hierarchy. Any such change needs the
  owner's explicit prior approval.
- All future work on database, backend and frontend architecture, authentication,
  authorisation, permissions, accounting, inventory, taxation, reporting, business processes,
  industry-specific modules and operational navigation must preserve the six levels and their
  business relationships.
- Technical improvements that preserve the approved business architecture may be considered
  separately, within their authorised scope.
- If a requirement conflicts with this architecture, stop and report the conflict to the owner
  before implementation. Do not resolve it by changing the business structure.
