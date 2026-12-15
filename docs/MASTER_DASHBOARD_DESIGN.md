# SPJ_GROUP_DUET: Master Dashboard and Admin Panel (design, MASTER-01)

Status: **design only**. Nothing here is built. The first build step is MASTER-02 (see `docs/MASTER_REGISTER.md`,
section 5), which needs Rajan's review of this design first.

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

- A "Master Dashboard" entry in both menu styles (Masters section in Business; Administration group in Modules),
  shown only to users holding at least one master right. MASTER-01 adds no such link, because the page is not built.
- The company Masters pages (Customers, Suppliers, Items, Accounts) keep working unchanged until MASTER-07 is approved.

## 6. Acceptance tests for MASTER-02 (planned, not run)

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
