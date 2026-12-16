# SPJ_GROUP_DUET: Master Dashboard and Admin Panel (design, MASTER-01)

Status: **first part built in MASTER-02 (draft PR, waiting for Rajan's review)**: the Master Dashboard page, the
right `master.uom` and the Unit of Measure master with its screen. Everything else here is still design only. See
section 8 for exactly what MASTER-02 built and where it differs from this design.

## 1. Why two separate places

Today every master (customers, suppliers, items, accounts) lives inside one company's menu, so the same business is
typed again in every company. The target keeps two ideas apart:

| | Master Dashboard | Admin Panel |
| --- | --- | --- |
| Holds | Reusable definitions shared by a group's companies: Party, Item, Unit, HSN, ledger definitions, reference lists | Who may do what: users, roles, master rights, approval of sensitive changes, reference-data upkeep |
| Who works there | People given a master right (for example an accounts person who keeps the item list) | Group administrators (existing `groupAdmin`) and super admins (existing `superAdmin`) |
| Boundary | One group. Never another group's data | One group (super admin: platform tasks such as backups, as today) |
| Daily vouchers | Never. A master right never grants a voucher right, and the reverse | Never |
| Company facts | Shows them per company (opening balance, credit limit, price list, ledger link), editable only with that company's right | - |

No new privileged account is invented. Access comes from ordinary roles: an administrator gives a role the new master
rights (for example `master.party` view/create/edit/deactivate) in the Admin Panel, exactly as company rights are
given today. New master rights are given to no one by default.

## 2. Rules

1. **The group is the privacy boundary.** Every master query is filtered by the user's group; ids from another group
   are refused, not hidden.
2. **No financial year in a master's identity.** A Party or Item is the same record in every year; year-dependent facts
   (opening balances, price lists, tax rates) carry their own dates.
3. **Definitions and facts are separate.** The definition (name, PAN, HSN, unit) is the group's; facts (opening
   balance, credit limit, ledger, price) belong to one company and keep G4: entry and approval follow company and
   branch rights; reporting is separate.
4. **Deactivate, never delete in use.** A master used by any document can be deactivated (hidden from new entries)
   but not deleted; deletion goes through the Recycle Bin rules of PR 30.
5. **Sensitive changes need a second person**: party bank details, GSTIN/PAN, a merge decision.
6. **Everything is audited** with before and after values.
7. **The six levels are untouched.** The Master Dashboard is not a seventh level and not an operational view; it never
   changes the working company, branch or type.
8. **Not View 09.** The Business / Modules menu style (MASTER-01) is navigation only. View 09 (Module Wise) stays future.

## 3. Desktop wireframe (1280 px)

```
+--------------------------------------------------------------------------------------------------+
| SPJ GROUP ERP   [Master Dashboard v]   Group: SPJ GROUP            [Search masters]  (?) (User)   |
+----------------------+---------------------------------------------------------------------------+
| MASTERS              |  Parties                                        [+ New party] [Import*]   |
|  Overview            |  Group: SPJ GROUP  ·  Shared by 3 companies  ·  Your right: View, Edit    |
|  Parties        1240 |  +---------------------------------------------------------------------+  |
|  Items           860 |  | Search name, PAN, GSTIN [          ]  Role [All v] Status [Active v] |  |
|  Units            24 |  +--------+---------------------------+------------+-------+-----------+  |
|  HSN / SAC       310 |  | Code   | Name                      | PAN        | Roles | Companies |  |
|  Ledgers         145 |  +--------+---------------------------+------------+-------+-----------+  |
|  Reference lists     |  | P-0001 | Synthetic Agro Traders    | AAAPX1234X | C, S  | 2 of 3    |  |
|                      |  | P-0002 | Example Transport Co      | -          | T     | 1 of 3    |  |
| NEEDS ATTENTION      |  +--------+---------------------------+------------+-------+-----------+  |
|  Changes to approve 2|                                                   < 1 2 3 ... 50 >        |
|  Possible duplicates*|                                                                           |
|                      |  Party P-0001 (drawer)                                                    |
| ADMIN PANEL (admins) |  Definition (group)   | Company facts                                     |
|  Master rights       |  Name, PAN, GSTINs,   | Sri Durga Fertilizer Agency: credit 30 days,      |
|  Reference data      |  addresses, contacts, |   limit ₹5,00,000, ledger Sundry Debtors          |
|  Change approvals    |  bank (2nd person)    | Company B: not used yet  [Use in Company B]       |
|  Audit of masters    |  Roles: Customer,     | (each company's facts need that company's right)  |
|                      |  Supplier             |                                                   |
+----------------------+---------------------------------------------------------------------------+
 * Import and duplicate review arrive only with MASTER-07 and its separate approval.
```

## 4. Mobile wireframe (375 px)

```
+-----------------------------+      +-----------------------------+
| = Master Dashboard   [Q]  o |      | < Parties          [+ New]  |
+-----------------------------+      +-----------------------------+
| Group: SPJ GROUP            |      | [Search name, PAN, GSTIN  ] |
|                             |      | Role: All v   Active v      |
| [Parties            1240 >] |      +-----------------------------+
| [Items               860 >] |      | Synthetic Agro Traders      |
| [Units                24 >] |      | P-0001 · PAN AAAPX1234X     |
| [HSN / SAC           310 >] |      | Customer, Supplier · 2 of 3 |
| [Ledgers             145 >] |      +-----------------------------+
| [Reference lists         >] |      | Example Transport Co        |
|                             |      | P-0002 · Transporter · 1/3  |
| Needs attention             |      +-----------------------------+
| [Changes to approve    2 >] |      |          Load more          |
+-----------------------------+      +-----------------------------+
 Drawer (=): Business / Modules switch, company workspace, Master Dashboard, Admin Panel (admins only)
```

## 5. How users reach it

- A "Master Dashboard" entry in both menu styles (Masters section in Business; its own Masters group under Setup in
  Modules), shown only to users holding at least one master right. MASTER-02 adds it with the Units of measure page.
- The company Masters pages (Customers, Suppliers, Items, Accounts) keep working unchanged until MASTER-07 is approved.

## 6. Acceptance tests for MASTER-02 (now executed, see section 8)

- A user with no master right sees no Master Dashboard link and gets 403 from every master API.
- A user of group A never sees, searches or opens group B's masters.
- A master right does not open any voucher page, and a voucher right does not open the Master Dashboard.
- Unit of Measure: seeded codes equal today's fixed list; every existing item keeps its unit; an inactive unit is
  refused only for new items; the Item form lists units from the master.
- Every master change is in the audit log; the Recycle Bin rules apply.
- Desktop and mobile layouts at 1280 px and 375 px; Business and Modules menus both reach the page.

## 7. Operational view 02 (planned later, not built)

View 02 (Business Category Wise: Category › Sub-Category › Type › Company › Branch) stays future and needs its own
approval (see `docs/OPERATIONAL_VIEWS.md`). Example of the path it would show, with synthetic names:
Domestic Trade › Fertilizer Trading › Wholesale › Company A › Palamu. A category choice must never widen rights and
must end in the same context (company, branch, type) as view 04 or 05.

## 8. What MASTER-02 built (draft PR)

| Part | Built | Where |
| --- | --- | --- |
| Master Dashboard | Group name, how many companies share the lists, one card per master the user may view, with active and inactive counts and what the user may do | `frontend/src/components/masters/dashboard.tsx`, API `GET /c/{company}/masters` |
| Right | Resource `master.uom` (module admin) with VIEW, CREATE, EDIT. No role holds it after the migration, and a new setup or demo seed gives no role a group master right (round 1: before, the "*" pattern of GROUP_ADMIN and COMPANY_ADMIN picked it up on a fresh setup), so only a super admin can give it first. Viewing follows the ordinary company-wide VIEW right; adding or changing a unit needs CREATE or EDIT given at the group itself, because one change shows in every company | migration `00039_units_of_measure.sql`, `backend/internal/masters/masters.go` |
| Unit of Measure | One list per group (table `units_of_measure`, row policy by group). Seeded with the 24 codes of the old fixed list in the same order, for every group and for each new group, plus any code an item already used, so no saved item or document changes. Add, rename, make inactive, make active again, history. Migration `00040_units_revision.sql` adds a version to each unit and adds again any code an item uses that is missing from its group's list | `frontend/src/components/masters/units.tsx`, API `/c/{company}/masters/units` |
| Item form | Offers and accepts only active units; an item keeps the unit it has; the item import checks units the same way | `backend/internal/inventory/items.go`, `item_import.go` |
| Audit | Every add, rename and status change, with before and after, in the audit log (kind "Masters") and in the unit's history from any company of the group | `masters.go` |
| Changes from two companies | Each unit has a version. A rename sends the name and the version it was made from; making a unit inactive or active again sends only the status and the version, so it never writes back an old name. If the version is not the current one the server refuses with 409 `changed_meanwhile`, changes nothing, writes no audit entry and sends the unit as it is now; the screen keeps what the user typed, shows the unit as it is now, reads the list again and offers to save again on purpose. A save that changes nothing (same name after spaces are tidied, same status) writes nothing, so the last editor, time, version and history stay as they were | `masters.go`, `units.tsx` |
| Search | Up to 60 characters of any script (Hindi included), cut by character, never by byte; `%`, `_` and `\` are searched as themselves; longer or broken text gets a clear 400, never a 500 | `masters.go` |
| Tests | 11 database tests on PostgreSQL (5 from the first round, 6 from correction round 1), 1 demo seed test, 18 screen tests | `backend/internal/masters/masters_db_test.go`, `masters_round1_db_test.go`, `backend/internal/seed/demo_units_db_test.go`, `frontend/src/components/masters/masters.test.tsx` |

Differences from the design above, on purpose:

- **Modules menu**: the pages sit in their own Masters group under Setup, not inside Administration, so a master right
  never shows the Administration group.
- **No Recycle Bin for units**: a unit is never deleted, only made inactive, because items and documents store its code.
- **No separate deactivate or approve-change action yet**: making a unit inactive needs EDIT; no second person is needed
  for a unit (no money effect). These come with the masters that need them (Party bank details in MASTER-04).
- **Not yet**: decimals per unit and a configurable GST UQC per unit (MASTER-05). A unit's code is not always the GST
  unit (UQC) that an e-invoice sends: the existing e-invoice mapping (`einvoice.UQC`) sends PKT as PAC and any code GST
  does not list as OTH. MASTER-02 keeps that mapping as it is.
- **Codes**: the Add form puts letters in capitals and nothing else. A code with a digit, space or punctuation (KG25),
  or longer than 8 letters, is refused with a message under the field and nothing is sent; it is never shortened or
  changed into another code.
- **Demo data** (fixed in correction round 1): the demo setup makes items with unit PKT after the list is seeded, so it
  now adds every code its items use to the demo group's own list, on a clean setup and again on a repeated seed. Other
  groups keep exactly the standard 24. No item or document code is changed. Migration 00040 does the same for a
  database seeded before this fix.
- **Not checked in a real browser**: the 1280 px and 375 px layouts, error messages and row actions were checked only by
  screen tests, because the browser available to Claude cannot open a local address. They still need a look on a real
  desktop and phone.
