# SPJ_GROUP_DUET: instructions for AI agents and developers

## Project identity

This project is **SPJ_GROUP_DUET**, and that is its only project name.

SPJ_GROUP_DUET is an independent ERP platform. All development must be based exclusively on its
own approved business requirements and architecture.

Do not rename existing database, application or source code identifiers just to change names.

## Permanent organisation architecture (final and locked)

Approved by the project owner on 14 December 2026. The full baseline, with the map to the code,
the current limitations and the owner's decision register, is in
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

Company-owned Locations (owner decision G7, inside Level 6, not a seventh level):

- Each Company owns and manages its own Location identity, code, name and address.
- Two Companies can operate at the same physical address with independent records. Nothing is
  synchronised between Companies (edits, identity, status, branch settings or access), and
  Locations are never deduplicated or merged by matching address or name.
- Separate businesses use separate operating Branches, even at one address (G5). One Branch can
  still use Sales, Purchase, Stock and specialised functions.
- Each Company's accounting, inventory, taxation, transactions, ownership, reporting and
  permissions stay separate.
- This replaces the earlier Group-shared Location target. The code still runs the Group-shared
  design (docs/ARCHITECTURE.md Section C2, labelled current implementation).

Business activity (a Type of Business, such as Fertilizer Wholesale), functional module (Sales,
Purchase, Stock) and permission (view, enter, approve, report) are three separate things. A
business mapping, module switch, menu choice or Primary Type never grants access.

Owner decisions G1 to G7 (14 December 2026, target policy, details in docs/ARCHITECTURE.md
Section G):

- **G1 Delegated access:** roles say what, explicit Company and Branch scope says where. A
  Category, Sub-Category or Type assignment covers only matching activities inside that scope,
  never a whole Company or other Companies. Each grant is one action-and-scope pair; deny rules
  stay; checks run on the server.
- **G2 Branch readiness:** Companies and Branches can exist before mapping; an admin-only Head
  Office may stay unmapped; business-specific operations need an explicit valid mapping first.
- **G3 Empty mapping:** empty means no business-specific entry or approval, never "all". "All"
  must be chosen explicitly and covers only eligible choices.
- **G4 Entry versus reporting:** the mapping limits entry and approval on the server; reporting
  uses its own report permissions and scope; history stays accurate.
- **G5 Branches by business:** separate businesses, separate Branches; no blanket one-Type-per-Branch
  database rule.
- **G6 Business configuration:** a future admin-configured set of modules, dashboards, reports,
  entry options and specialised forms per business, reusing the common engines; it grants no
  rights.
- **G6a Expenses (Option C):** Branch expenses at the Branch; Company Common expenses once at Head
  Office with no forced Type; optional, auditable allocation to Branches that never duplicates the
  expense, payable, payment or bank movement and reconciles to the original.
- **G6b Bank accounts:** Company Common and Branch-specific accounts can coexist; ownership,
  operating permission, paying account and expense attribution stay separate; no cross-company use.
- **G7 Locations:** Company-owned, as above.

Head Office (permanent owner rule, Step ORG-01, 15 December 2026, inside Level 6, not a new
level or a separate entity):

> Head Office is an optional company-specific classification within Branch / Location. A company may operate with zero or one active Head Office. No branch or location shall automatically become a Head Office because of creation, mapping order, reactivation or absence of another Head Office. Head Office designation requires an explicit authorised user action.

- Every new or mapped location starts as an ordinary Branch. Mapping order, the first location,
  reopening a closed branch and a Company having no Head Office never create one.
- At most one **active** Head Office per Company, enforced by the database
  (`branches_one_active_head_office`) and by the application under a company lock.
- Only a Company or Group administrator designates, converts, transfers or removes a Head Office,
  each with an explicit action and confirmation, and every change is audited
  (`settings.branch_classification`). Removing a Head Office never promotes another branch.
- A Company without a Head Office works normally. Never use the first branch as a stand-in Head
  Office, and never invent an address or GSTIN for one.
- Plant, Warehouse, Store and Office classifications are never converted automatically.
- The first Company made by `api -setup` follows the same rule: no Head Office, location or
  branch unless the person explicitly answers yes (`-head-office yes`); an address or city is
  never taken as that answer. A yes is audited in the same transaction like any other designation
  (`settings.branch_classification`, `source: setup`, no user, since none exists yet); the review
  list shows it as chosen at first setup. A no writes no designation event. Head offices with no
  record stay "unknown"; never back-fill an origin.
- Code that changes a branch's kind or open state locks the Companies concerned in id order
  (`lockCompanies`) before it reads and checks the stored state. A confirmation to take away a
  Head Office names the exact Company, branch and change (`confirmHeadOfficeRemoval`) and is
  refused if what the save would take away has changed.

Multi-industry vision: Trading, Manufacturing, Petroleum, Fertilizer, Cement, Transport,
Warehousing, Agriculture, Retail, Services, Construction, Hospitality, Export, Import and future
industries, each independently extensible within this architecture. Categories, Sub-Categories and
Types of Business stay configurable data; never hardcode an industry as an architectural
dependency.

## Before you rely on the current code

docs/ARCHITECTURE.md separates the permanent rules (Sections A, B, H) from what the code does
today (C, D), its known limitations (E), future requirements (F) and decisions only the owner can
make (G). In short, today:

- A grant at Type, Sub-Category or Category level opens the **whole Company**, and every Company
  with that Type (conflicts with G1), while the access scope rule is off (`ACCESS_SCOPE`, default
  off). **Enforce:** such a grant alone gives nothing and cannot be newly granted. A role assignment
  names exactly one level; a company or branch grant may be narrowed to types of business
  (`role_assignment_types`, B05 F24), reaching only branches mapped to one of them, in both modes.
- Branch Business Type mapping depends on the operational scope rule (`OPERATIONAL_SCOPE`,
  default off). **Off:** it restricts no entry, and an empty mapping has no effect (conflicts with
  G2 to G4). **Enforce:** sales invoices, quotations, orders, purchase bills, credit/debit notes
  and goods receipts can be entered and approved at a branch only for a mapped Type, and a branch
  with no mapping takes none of them (422 `branch_not_ready`). A head office is not needed for
  this: a company with no head office needs a valid mapping on each operating branch. Everything
  else (menus, modules, other documents, reports) is not limited by the mapping in either mode.
- Sales invoices, purchase bills and orders take the Primary Type when none is chosen only while
  the operational scope rule is off (`OPERATIONAL_SCOPE`, default off). Linked documents keep the
  source's Type; draft edits keep their own (docs/OPERATIONAL_VIEWS.md).
- Operational views: only 04 Business Type Wise, 05 Company Wise (default) and 07 Branch Wise are
  built. 01, 02, 03, 06, 08, 09 and 10 are future views, each needing separate owner approval
  (search `TODO(operational-views)`).
- Locations on this branch are company-owned (`locations.company_id`, migration `00068`). Two
  Companies at one address keep independent records. View 08 is still future.
- Bank accounts have an owner (the Company or one Branch) and an optional operator list (G6b).
  An empty operator list keeps the earlier payment right. Company Common expenses book at the
  Head Office, or at company level when there is none, and may be allocated to Branches (G6a).
  Residual paise stay common. Branch profitability before and after allocation is still partial.
- "Exactly one Primary Business Type" is enforced by the application and, at commit, by the
  database for every Company a transaction touches (migration `00044`). A Company that was
  already inconsistent is listed by `api -org-check` and is not repaired automatically.
- Modules are decided once per Company (union of its Types, then the Company's own on, off or
  follow switch), not per branch or per Type.
- Only general modules exist; no industry-specific module is built yet.
- Navigation has one source: every page and new-entry link is defined once in
  `frontend/src/lib/menu.ts` (stable keys); the Modules menu, the Business menu, the dashboard and
  search are derived from it (docs/NAVIGATION_COVERAGE.md). The Business / Modules switch changes
  navigation only: it grants nothing, never changes the URL, the working context or an open page,
  and is remembered per user and group in this browser only (no cross-device sync). It is not
  View 09.
- Masters (customers, suppliers, items, accounts, BOMs) are owned by one Company today. The target
  of group-level reusable definitions plus company facts is recorded in docs/MASTER_REGISTER.md and
  docs/MASTER_DASHBOARD_DESIGN.md; it is not built, and changing ownership needs separate approval.
- Group masters (MASTER-02, `backend/internal/masters`): the first is Units of measure, one list per
  group (`units_of_measure`, row policy by group). Right `master.uom` (VIEW, CREATE, EDIT) is given
  to no one by default; adding or changing a unit needs the right given at the group itself. Units
  are made inactive, never deleted; items keep their saved unit and new or changed units must be
  active. The company masters above are unchanged.

Do not present a limitation as a business rule, or a future requirement as built. Recording the
owner's decisions changes no runtime behaviour: building any of them needs its own approved scope.
Do not re-ask the owner a decided policy; ask only about details marked undecided or proposed.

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
- Never merge or deduplicate Locations by matching address or name, and never synchronise
  anything between Companies through a Location.

## Shared agent process

Cursor and Duet both implement separately assigned work in parallel under the
[scope and branch rules](docs/CONTINUITY.md#parallel-work). Review is not mandatory. Missing review does not
stop coding, a push, the next assigned task, or merge. After the code is written and known gaps are fixed,
Rajan may ask for no review, or may ask the writer to review that writer's own PR. Rajan may instead ask
Duet or Codex to review Cursor, or Cursor or Codex to review Duet. CODEX-1 and CODEX-2 do not code.
They may review, document, plan or assign approved work when asked. Rajan alone decides merges and releases.
Required checks must pass. A gap or an unmerged PR does not stop the next assigned work on a separate branch.

Use GitHub in the cloud. Cursor and Duet each keep their own branch and PR. The
[Pre-B07 groups](docs/CONTINUITY.md#pre-b07-queue) #48–#54 are merged. Do not reopen them. Never edit those branches as Duet.
Business planning remains read-only. A review does not edit the candidate. When assigned [UM-01](docs/UM-01.md),
implement only those five shared catalogues on `duet` in a clean cloud checkout. Cursor keeps its platform
work. Use separate databases and handoffs. Never write to a peer branch or import unmerged code.
Reserve shared integration points before editing them. Pause a conflicting part until ownership is clear.
A takeover of the same work still requires a stopped predecessor and verified handover.
Follow [cloud branches](docs/CONTINUITY.md#cloud-branches) and the [merge order](docs/CONTINUITY.md#merge).
Keep development and tests off Rajan's PC. After verified merge give Rajan the [owner pull details](docs/CONTINUITY.md#owner-pull).
The [Claude Duet prompt](docs/CONTINUITY.md#claude-duet-prompt) alone assigns no task.

Read [AGENTS.md](AGENTS.md) at the start, on resume and before any push. Follow the
[four agent roles](docs/CONTINUITY.md#four-agent-roles), the [Foundation Guide](docs/FOUNDATION_GUIDE.md)
and the [handoff template](docs/HANDOFF.md).
