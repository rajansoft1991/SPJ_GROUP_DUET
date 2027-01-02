# SPJ_GROUP_DUET: Navigation inventory and menu coverage (MASTER-01)

Status: delivered in MASTER-01 (navigation only). Generated from `frontend/src/lib/menu.ts` and checked by
`frontend/src/lib/navigation.test.ts`; if this table and the code ever differ, the code and its tests win and this
file must be corrected in the same PR.

## 1. What this covers

- Every page a user can open from a menu (53: 51 from MASTER-01 plus the two group-master pages of MASTER-02) and every direct new-entry link (14).
- Each one is defined once, in `DESTINATIONS` or `ACTIONS_NEW` in `frontend/src/lib/menu.ts`, with a stable key.
- The Modules menu (`MENU`), the Business menu (`businessMenu` in `frontend/src/lib/navigation.ts`), the dashboard
  and search (`searchEntries`) are all derived from those two tables. Nothing is defined twice.
- The menu style changes only how these are grouped. It grants nothing: each entry is shown only when the same rule
  as before allows it, and the server still checks every request.
- Master Dashboard (`masters`), Business Operations (`operations`) and Admin Dashboard (`admin`) are separate pages and menus. Master Dashboard lists the remaining masters. Opening & Verification, Master Audit, Pending Approval and Recycle Bin open as direct menus from Admin Dashboard. Business Operations, in Modules style, lists vouchers and approvals by module, and Reports, including reporting registers and E-Documents. In Business style the same pages sit in Sales, Purchase, Stock, Point of sale, Manufacturing, Finance, HR & payroll, Compliance & closing and Reports. Manufacturing, Human & Resources and Payrole Managment masters open from Admin Dashboard. Admin Dashboard menu order is Dashboard, then Administration Setting, then Opening & Verification, then Manufacturing, Human & Resources and Payrole Managment masters, then Master Audit, Pending Approval and Recycle Bin. The Admin Section, Module Section and Audit Section headings are not shown. Production orders, Attendance, Leave, Payroll runs and Payslips open from Business Dashboard. Admin Dashboard stays on the Dashboard menu. The Administration heading is removed. Administration Setting opens only from Admin Dashboard. User Management holds Roles, Access Control and the four display-only permission leaves. Admin Monitoring sits last under Administration Setting and holds Audit log, Change History, Database Backup and Device Registration, with Change History under Audit log. Company Settings, Email setup, SMS setup, WhatsApp, Branch Setting and Business Module open from Administration Setting › Business Structure. Accounting & FY Master is the first item under Administration Setting. India Geography Import is the first item under Geographical Masters, above Countries, and opens the existing India geography import page. The nine geography lists open from Administration Setting › Geographical Masters, with Panchayat under Blocks and Police stations under Post offices. Roles and Access Control open from Administration Setting › User Management, with Access Control under Roles. Admin Monitoring opens from Administration Setting and holds Audit log, Change History, Database Backup and Device Registration, with Change History under Audit log. The Setup menu is removed. Opening & Verification, Master Audit, Pending Approval and Recycle Bin open as direct menus from Admin Dashboard. Common Masters opens from Master Dashboard. Opening Balance shows Company Opening Balance and H&T Warehousing Opening Balance. Opening Stock shows Company Opening Stock, Warehouse Opening Stock and Godown Opening Stock. Common Masters holds Accounting Masters, Inventory Master and Party Masters. Accounting & FY Master sits first under Administration Setting. Duties & Taxes Master sits below Accounting & FY Master. Accounting & FY Master holds Group Category, Primary Group, Sub-Group, Additional Group and Child Group. Duties & Taxes Master holds Duties & Taxes Master, HSN & SAC Codes, TDS Section and TCS Section. HSN & SAC Codes, TDS Section and TCS Section open the existing HSN and SAC codes, TDS sections and TCS sections pages. Financial Year sits under Administration Setting › Accounting & FY Master, below Child Group, and opens the existing Financial years page. Financial Configuration is removed. Accounting Masters starts with Common Ledger. Inventory Master holds the existing Units of measure, Product groups, Product sub-groups, Product categories, Manufacturers, Packing sizes, Products and Items pages, then Adjustment Reason and Brand. Adjustment Reason and Brand open the existing Adjustment reasons and Brands pages. Party Masters holds the existing Customers, Suppliers, Parties and Group ledgers pages. Product Unit, Product Group, Product Subgroup, Product / Item, Product Business Mapping, Inventory Location Classification, the Inventory Masters group, Human Resource Masters and Audit Register with its six audit leaves are removed from Setup. Departments and Designations open from HR, not from Reference lists. Employees sits under Designations. Common Masters, Shared Master, Petroleum Masters, Distribution Masters, H&T Masters and Warehousing Masters open one by one from Master Dashboard. Petroleum Masters shows Moving Pump Setup. Moving Pump Setup shows Tanker Pump, Tanker Tank, Tanker Calibration, Tanker Dispensers, Tanker Nozzles and Storange Tanker. Fixed Pump Setup shows Petrol Pump, Ust Tank, Calibration and Pump Godown. Fuel Tanker Setup shows Tanker Vehicle, Tanker Reading and Tanker Totalizer. Pump Commercial Setup shows Operational Personnel, MOP / MOR Mapping, Fleet Card Master, Pump Income, Pump Expenses and 15°C Density Chart. Accounting Masters shows Chart of Accounts, Cost Center, Common Ledger, Cash in Hand, Bank, Bank Ifsc Codes, Bank Accounts and MOP Of Receipt. Chart of Accounts and Cost Center open the existing Chart of accounts and Cost centres pages. Bank and Bank Ifsc Codes open the existing Banks and Bank branches (IFSC) pages. MOP Of Receipt opens the existing Payment modes page. Storage Locations shows Rack Point, Warehouse, Godowns and Vendor Centre. Godowns opens the existing Godowns page. Logistic Management shows Registered Transporter, Local Transporter, Truck / Vehicle and Distance Mapping. Labour Management shows Labour Group, Labour Method and Labour Charges. Distribution Setup shows Distribution Centre, Distribution Company, Distribution Manufacturer and Distribution Plant. Distribution Masters shows Distribution Setup and Additional Settings. Additional Settings shows MFMS Configuration and Dealer Authorization. H&T Setup shows Rack Point Mapping, Warehouse Mapping, Godown Mapping, Vendor Center Mapping and H&T Transporter Mapping. Warehouse Setup shows Rack Point Mapping, Warehouse Mapping, Godown Mapping and Vendor Center Mapping. Warehousing Masters shows Warehouse Setup and Storage Contract Settings. Storage Contract Settings shows Warehousing Contract and Storage Capacity Configuration. H&T Masters shows H&T Setup and Contract & Rate Setup. Contract & Rate Setup shows Company Contract, Admin Charges and Demurrage Charges. Master Audit holds User Wise, Master Wise, Branch Wise, Company Wise, Business Type Wise, Business Category Wise and Business Sub Category Wise, each with display-only New, Modified, Audited and Disable. Pending Approval is a Setup main menu like Master Audit and holds the same seven Wise menus. Recycle Bin is a direct Admin Dashboard menu. Change History is a display-only item under Admin Monitoring, below Audit log. A later business module adds its pages to these dashboards from the same page table; install, the company switch and remove are described in `docs/PLUGIN_REGISTRY.md`. In Setup, Administration Setting and the business master menus, only one group stays open at a time: opening one closes the other. Routes and rights of the moved pages are unchanged. Invoice generate and cancel stay on the invoice.

## 2. Rules every entry follows (as tested)

| Rule | Where it is enforced | Test |
| --- | --- | --- |
| A page shows only if its module is on for the company and the user has VIEW (company-wide or at some branch) | `mayOpen` in `lib/menu.ts` | navigation.test.ts "rights decide" |
| Administration pages need a company-wide VIEW grant; a branch-only grant never opens them | `mayOpen` | "administration needs a company-wide right" |
| Group Business pages need a group administrator; Backups need a super admin | `mayOpen` | same |
| A new-entry link shows only if its list page is open to the user AND CREATE holds at the working branch (same rule as the page's own Add button) | `mayCreate` in `lib/navigation.ts` | "branch-limited", "entry without VIEW", "type grant alone" |
| Read, create, edit, approve, export and print stay separate rights. Menus offer only open (VIEW) and new (CREATE). Approve, edit, export and print are actions on a record inside its page, each checked on its own right | page toolbars, server | existing page tests |
| Both menus show exactly the same pages for every user | derived from one table | "both menus hold exactly the same pages", `same()` checks |
| No duplicate keys, no duplicate search results, no empty group | | "keys are unique", "search lists each page and entry once" |
| No link to an unbuilt feature: every entry has its own built screen, never the generic placeholder frame | `src/app/c/[companyId]/...` | "no link to an unbuilt feature" |
| Business > Vouchers > Sales invoice and Modules > Sales > Sales invoices > Add open the same editor (`sales/invoices/new`) | `ACTIONS_NEW[].of` | "each create entry point opens the editor its own page's Add button opens", menu-switch.test.tsx |

## 3. Pages (53)

Scope words: "Follows the working branch" = rows follow the branch chosen in the selector; at company level, every
branch the user may see; never filtered by line of business. "Whole company" = the same rows whatever branch is chosen.
"This company only" = a master owned by this company, shared by its branches and lines of business, not by other companies.
"Shared by the group's companies" = a group master (MASTER-02): one list for every company of the group; changing it needs the right given at the group itself.

| Key | Title | Path | Action | Resource | Permission needed | List scope | Entry scope (label shown) | Modules placement | Business placement | Status |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| sales.quotations | Quotations | `sales/quotations` | Open list/page | `sales.quotation` | sales.quotation VIEW; module `sales` on | Follows the working branch | Sales | Sales | Built, in both menus |
| sales.orders | Sales orders | `sales/orders` | Open list/page | `sales.order` | sales.order VIEW; module `sales` on | Follows the working branch | Sales | Sales | Built, in both menus |
| sales.invoices | Sales invoices | `sales/invoices` | Open list/page | `sales.invoice` | sales.invoice VIEW; module `sales` on | Follows the working branch | Sales | Sales | Built, in both menus |
| sales.credit-notes | Credit notes | `sales/credit-notes` | Open list/page | `sales.credit_note` | sales.credit_note VIEW; module `sales` on | Follows the working branch | Sales | Sales | Built, in both menus |
| sales.einvoices | E-invoices | `sales/einvoices` | Open list/page | `sales.invoice` | sales.invoice VIEW; module `sales` on | Follows the working branch | Reports | Reports | Built, on Business Operations |
| sales.ewaybills | E-way bills | `sales/ewaybills` | Open list/page | `sales.invoice` | sales.invoice VIEW; module `sales` on | Follows the working branch | Reports | Reports | Built, on Business Operations |
| sales.customers | Customers | `sales/customers` | Open list/page | `sales.customer` | sales.customer VIEW; module `sales` on | This company only | Common Masters › Party Masters | Common Masters › Party Masters | Built, linked from Master Dashboard |
| purchase.orders | Purchase orders | `purchase/orders` | Open list/page | `purchase.order` | purchase.order VIEW; module `purchase` on | Follows the working branch | Purchase | Purchase | Built, in both menus |
| purchase.receipts | Goods receipts | `purchase/receipts` | Open list/page | `purchase.goods_receipt` | purchase.goods_receipt VIEW; module `purchase` on | Follows the working branch | Purchase | Purchase | Built, in both menus |
| purchase.bills | Purchase bills | `purchase/bills` | Open list/page | `purchase.bill` | purchase.bill VIEW; module `purchase` on | Follows the working branch | Purchase | Purchase | Built, in both menus |
| purchase.debit-notes | Debit notes | `purchase/debit-notes` | Open list/page | `purchase.debit_note` | purchase.debit_note VIEW; module `purchase` on | Follows the working branch | Purchase | Purchase | Built, in both menus |
| purchase.suppliers | Suppliers | `purchase/suppliers` | Open list/page | `purchase.supplier` | purchase.supplier VIEW; module `purchase` on | This company only | Common Masters › Party Masters | Common Masters › Party Masters | Built, linked from Master Dashboard |
| inventory.items | Items | `inventory/items` | Open list/page | `inventory.item` | inventory.item VIEW; module `inventory` on | This company only | Common Masters › Inventory Master | Common Masters › Inventory Master | Built, linked from Master Dashboard |
| inventory.transfers | Stock transfers | `inventory/transfers` | Open list/page | `inventory.stock_transfer` | inventory.stock_transfer VIEW; module `inventory` on | Follows the working branch | Inventory | Stock | Built, in both menus |
| inventory.adjustments | Stock adjustments | `inventory/adjustments` | Open list/page | `inventory.stock_adjustment` | inventory.stock_adjustment VIEW; module `inventory` on | Follows the working branch | Inventory | Stock | Built, in both menus |
| inventory.ledger | Stock ledger | `inventory/ledger` | Open list/page | `inventory.stock_ledger` | inventory.stock_ledger VIEW; module `inventory` on | Follows the working branch | Inventory | Stock | Built, in both menus |
| manufacturing.boms | Bills of materials | `manufacturing/boms` | Open list/page | `manufacturing.bom` | manufacturing.bom VIEW; module `manufacturing` on | This company only | Product masters | Product masters | Built, on Admin Dashboard › Manufacturing |
| manufacturing.production | Production orders | `manufacturing/production` | Open list/page | `manufacturing.production_order` | manufacturing.production_order VIEW; module `manufacturing` on | Follows the working branch | Manufacturing | Manufacturing | Built, in both menus |
| pos.sales | POS sales | `pos/sales` | Open list/page | `pos.sale` | pos.sale VIEW; module `pos` on | Follows the working branch | Point of sale | Point of sale | Built, in both menus |
| pos.returns | Counter returns | `pos/returns` | Open list/page | `pos.sale` | pos.sale VIEW; module `pos` on | Follows the working branch | Point of sale | Point of sale | Built, in both menus |
| pos.sessions | Cash sessions | `pos/sessions` | Open list/page | `pos.session` | pos.session VIEW; module `pos` on | Follows the working branch | Point of sale | Point of sale | Built, in both menus |
| finance.journals | Journal entries | `finance/journals` | Open list/page | `finance.journal` | finance.journal VIEW; module `finance` on | Follows the working branch | Finance | Finance | Built, in both menus |
| finance.accounts | Chart of accounts | `finance/accounts` | Open list/page | `finance.account` | finance.account VIEW; module `finance` on | This company only | Common Masters › Accounting Masters | Common Masters › Accounting Masters | Built, linked from Master Dashboard |
| finance.payments | Payments and receipts | `finance/payments` | Open list/page | `finance.payment` | finance.payment VIEW; module `finance` on | Follows the working branch | Finance | Finance | Built, in both menus |
| finance.tds | TDS register | `finance/tds` | Open list/page | `finance.payment` | finance.payment VIEW; module `finance` on | Follows the working branch | Finance | Finance | Built, in both menus |
| finance.bank | Bank reconciliation | `finance/bank` | Open list/page | `finance.bank` | finance.bank VIEW; module `finance` on | Whole company | Finance | Compliance & closing | Built, in both menus |
| finance.years | Financial years | `finance/years` | Open list/page | `finance.period` | finance.period VIEW; module `finance` on | Whole company | Company masters | Company masters | Built, on Administration Setting › Accounting & FY Master as Financial Year |
| finance.closing | Year-end closing | `finance/closing` | Open list/page | `finance.period` | finance.period VIEW; module `finance` on | Whole company | Finance | Compliance & closing | Built, in both menus |
| hr.employees | Employees | `hr/employees` | Open list/page | `hr.employee` | hr.employee VIEW; module `hr` on | Follows the working branch | Company masters | Company masters | Built, on Admin Dashboard › Human & Resources |
| hr.attendance | Attendance | `hr/attendance` | Open list/page | `hr.attendance` | hr.attendance VIEW; module `hr` on | Follows the working branch | Human & Resources | HR & payroll | Built, in both menus |
| hr.leave | Leave | `hr/leave` | Open list/page | `hr.leave` | hr.leave VIEW; module `hr` on | Follows the working branch | Human & Resources | HR & payroll | Built, in both menus |
| payroll.runs | Payroll runs | `payroll/runs` | Open list/page | `payroll.run` | payroll.run VIEW; module `payroll` on | Follows the working branch | Payrole Managment | HR & payroll | Built, in both menus |
| payroll.payslips | Payslips | `payroll/payslips` | Open list/page | `payroll.payslip` | payroll.payslip VIEW; module `payroll` on | Follows the working branch | Payrole Managment | HR & payroll | Built, in both menus |
| payroll.settings | Payroll rules | `payroll/settings` | Open list/page | `payroll.run` | payroll.run VIEW; module `payroll` on | Whole company | Company masters | Company masters | Built, on Admin Dashboard › Payrole Managment |
| reports.sales | Sales reports | `reports/sales` | Open list/page | `reports.sales` | reports.sales VIEW; module `reports` on | Follows the working branch | Reports | Reports | Built, in both menus |
| reports.purchase | Purchase reports | `reports/purchase` | Open list/page | `reports.purchase` | reports.purchase VIEW; module `reports` on | Follows the working branch | Reports | Reports | Built, in both menus |
| reports.inventory | Inventory reports | `reports/inventory` | Open list/page | `reports.inventory` | reports.inventory VIEW; module `reports` on | Follows the working branch | Reports | Reports | Built, in both menus |
| reports.finance | Financial statements | `reports/finance` | Open list/page | `reports.finance` | reports.finance VIEW; module `reports` on | Follows the working branch | Reports | Reports | Built, in both menus |
| reports.gst | GST returns | `reports/gst` | Open list/page | `reports.gst` | reports.gst VIEW; module `reports` on | Follows the working branch | Reports | Reports | Built, in both menus |
| masters.dashboard | Master Dashboard | `masters` | Open list/page | `master.uom` | master.uom VIEW (company-wide grant only); module `admin` on | Shared by the group's companies | Masters | Masters | Built in MASTER-02, in both menus |
| masters.units | Units of measure | `masters/units` | Open list/page | `master.uom` | master.uom VIEW (company-wide grant only); module `admin` on; Add, Rename and Make inactive need CREATE or EDIT given at the group | Shared by the group's companies | Common Masters › Inventory Master | Common Masters › Inventory Master | Built in MASTER-02, linked from Master Dashboard |
| group.group | Group Company | `admin/group` | Open list/page | `admin.company` | Group admin; module `admin` on | Whole group | Administration Setting › Organization Structure | Administration Setting › Organization Structure | Built, linked from Administration Setting |
| group.categories | Business Category | `admin/business-categories` | Open list/page | `admin.company` | Group admin; module `admin` on | Whole group | Administration Setting › Organization Structure | Administration Setting › Organization Structure | Built, linked from Administration Setting |
| group.sub-categories | Business Sub-Category | `admin/sub-categories` | Open list/page | `admin.company` | Group admin; module `admin` on | Whole group | Administration Setting › Organization Structure | Administration Setting › Organization Structure | Built, linked from Administration Setting |
| group.types | Type of Business | `admin/business-types` | Open list/page | `admin.company` | Group admin; module `admin` on | Whole group | Administration Setting › Organization Structure | Administration Setting › Organization Structure | Built, linked from Administration Setting |
| group.companies | Own Company | `admin/group-companies` | Open list/page | `admin.company` | Group admin; module `admin` on | Whole group | Administration Setting › Organization Structure | Administration Setting › Organization Structure | Built, linked from Administration Setting |
| group.branches | Branch Location | `admin/group-branches` | Open list/page | `admin.company` | Group admin; module `admin` on | Whole group | Administration Setting › Organization Structure | Administration Setting › Organization Structure | Built, linked from Administration Setting |
| admin.modules | Business Module | `admin/modules` | Open list/page | `admin.company` | admin.company VIEW (company-wide grant only); module `admin` on | Whole company | Administration Setting › Business Structure | Administration Setting › Business Structure | Built, linked from Administration Setting |
| admin.company | Company Settings | `admin/company` | Open list/page | `admin.company` | admin.company VIEW (company-wide grant only); module `admin` on | Whole company | Administration Setting › Business Structure | Administration Setting › Business Structure | Built, linked from Administration Setting |
| admin.email | Email setup | `admin/email` | Open list/page | `admin.company` | admin.company VIEW (company-wide grant only); module `admin` on | Whole company | Administration Setting › Business Structure | Administration Setting › Business Structure | Built, linked from Administration Setting |
| admin.sms | SMS setup | `admin/sms` | Open list/page | `admin.company` | admin.company VIEW (company-wide grant only); module `admin` on | Whole company | Administration Setting › Business Structure | Administration Setting › Business Structure | Built, linked from Administration Setting |
| admin.whatsapp | WhatsApp | `admin/whatsapp` | Open list/page | `admin.company` | admin.company VIEW (company-wide grant only); module `admin` on | Whole company | Administration Setting › Business Structure | Administration Setting › Business Structure | Built, linked from Administration Setting |
| admin.branches | Branch Setting | `admin/branches` | Open list/page | `admin.branch` | admin.branch VIEW (company-wide grant only); module `admin` on | Whole company | Administration Setting › Business Structure | Administration Setting › Business Structure | Built, linked from Administration Setting |
| admin.users | Access Control | `admin/users` | Open list/page | `admin.user` | admin.user VIEW (company-wide grant only); module `admin` on | Whole company | Administration Setting › User Management | Administration Setting › User Management | Built, linked from Administration Setting |
| admin.roles | Roles | `admin/roles` | Open list/page | `admin.role` | admin.role VIEW (company-wide grant only); module `admin` on | Whole company | Administration Setting › User Management | Administration Setting › User Management | Built, linked from Administration Setting |
| admin.audit | Audit log | `admin/audit` | Open list/page | `admin.audit` | admin.audit VIEW (company-wide grant only); module `admin` on | Whole company | Administration Setting | Administration Setting | Built, linked from Administration Setting |
| admin.recycle-bin | Recycle Bin | `admin/recycle-bin` | Open list/page | `admin.recycle_bin` | admin.recycle_bin VIEW (company-wide grant only); module `admin` on | Whole company | Recycle Bin | Recycle Bin | Built, linked from Admin Dashboard |
| admin.backups | Database Backup | `admin/backups` | Open list/page | `admin.company` | Super admin; module `admin` on | Whole database | Administration Setting | Administration Setting | Built, linked from Administration Setting |

## 4. New-entry links (14)

Each opens the same editor route as the Add button on its list page. In the Business Operations menu each + sits on its own list; in search they appear under "New entry".

**List scope and entry scope are different things.** The list a user opens follows the working branch. Where a new
entry is made depends on its form, and each new-entry link says so in a short label (sidebar, horizontal menu, mobile
drawer and search all show the same label, and screen readers read it with its one-line explanation):

| Label (`EntryScope`) | One-line explanation (tooltip, screen readers, search) | Entries |
| --- | --- | --- |
| Branch and line of business (`branch-type`) | Check the branch and business type on the form. A type may be preselected. | Sales invoice, purchase bill, quotation, sales order, purchase order |
| Branch only (`branch`) | Check the branch on the form; it may be preselected. No business type is recorded. | Receipt, payment, journal, stock transfer, stock adjustment |
| From its source document (`source`) | Takes the branch and business type of the invoice, bill or order it is made against. | Credit note, debit note, goods receipt |
| Your cash session's store (`cash-session`) | Uses your open cash session's store. A selected branch filters available sessions. No business type is recorded. | POS sale |

The explanation is deliberately short and never promises a choice or a preselection, because what the form starts
with depends on the context. What the form actually does (`useEntryContext` in `lib/form-context.ts`, checked in
`components/shell/entry-hints.test.tsx`):

**Branch** (`branch-type` and `branch`):

| Context | The form starts with |
| --- | --- |
| A working branch is selected and the user may create there | That branch |
| A working branch is selected but the user may not create there | No branch, with a visible note that the working branch was refused |
| Company level (no working branch), the user may create at exactly one branch | That branch |
| Company level, several branches allowed | No branch; the user picks one |
| The branch is pending (the saved context was invalidated) | No branch; never filled in |

**Business type** (`branch-type` only), once a branch is set:

| Context | OPERATIONAL_SCOPE off | OPERATIONAL_SCOPE enforce |
| --- | --- | --- |
| The working type is one of the branch's choices | That type | That type |
| No usable working type, the branch has exactly one mapped type | That type | That type |
| No usable working type, the branch has several mapped types | The company's primary type is preselected (all company types are choices) | Empty; saving is blocked until the user picks one |
| The branch has no mapped types | The company's primary type is preselected | Empty and blocked (the branch is not set up for business entries) |
| No branch yet | Empty | Empty |
| The type is pending (the saved context was invalidated) | Empty; never filled in | Empty; never filled in |

The server applies the same rule when it saves (`opscope.ResolveType`): with the rule enforced it takes a sole mapped
type and refuses an entry that names none where there are several.

**POS sale** (`cash-session`): the counter sends the working branch, when one is selected, as `X-Branch-ID`, and the
server then offers only the cashier's open sessions at that branch (`pos/sales.go`, counter). At company level it
offers all of them. The sale is always posted at the chosen session's store, which the session supplies, and records
no business type. So the working branch filters the sessions; it never overrides the session's store.

The label and explanation are fixed per entry: they do not change with OPERATIONAL_SCOPE (off or enforce), with or
without a working branch, or with a branch that has no business types. `navigation.test.ts` "where each new entry is
made" derives each label from the form's source and checks this.

**Long menus scroll inside their panel.** Every navigation dropdown (horizontal bar, both menu styles, and the
collapsed sidebar's flyout) is one component, `NavMenuContent` (`components/shell/nav-menu-content.tsx`). Its height
is capped at the space Radix measures between the trigger and the edge of the screen
(`--radix-dropdown-menu-content-available-height`, with an 8 px margin), so a long section such as Vouchers &
transactions scrolls inside the panel at any screen height instead of running off screen. No entry is hidden and no
fixed desktop height is used. When focus moves by keyboard (arrows, Home, End, typing a letter), the focused entry is
scrolled into view; pointing with the mouse does not move the panel. Tested in `nav-active.test.tsx`
("correction round 2, point 1"); the real geometry at 1366×768 and shorter heights still needs a check in a real
browser.

**One current item.** Both menus and the mobile drawer mark the current page through one resolver
(`resolveActive` in `lib/navigation.ts`): an exact match of path and query wins (so `finance/payments/new?kind=payment`
marks "Payment", and a missing `kind` counts as receipt, as the form does); otherwise the longest list path that the
address sits under (detail and edit pages mark their list). Only one item ever carries `aria-current="page"`, and a
group the user opened by hand stays open. Tested in `components/shell/nav-active.test.tsx`.

**Sections by id.** Business-menu sections are grouped by a stable `sectionId` (Daily work, Modules, Insights, Setup,
Organisation, System), not by label, so reordering or renaming a module group never makes two sections share a key.
The six group pages left the Organisation heading and open from Administration Setting › Organization Structure, with the same names and rights. Company Settings, Branch Setting and Business Module left Administration and open from Administration Setting › Business Structure, with the same routes and rights. Roles and Access Control left Administration and open from Administration Setting › User Management, with Access Control under Roles and the same routes and rights. Admin Monitoring opens from Administration Setting and holds Audit log, Change History, Database Backup and Device Registration, with Change History under Audit log. The four display-only permission leaves sit under User Management, below Access Control. User Permission is removed. Recycle Bin left Administration and opens as a direct Admin Dashboard menu, with the same route and rights. Change History is a display-only item under Admin Monitoring, below Audit log. The Setup menu is removed. Opening & Verification, Master Audit, Pending Approval and Recycle Bin open as direct menus from Admin Dashboard. Common Masters, Shared Master, Petroleum Masters, Distribution Masters, H&T Masters and Warehousing Masters open one by one from Master Dashboard. Accounting & FY Master is the first item under Administration Setting. The nine geography lists left Master Reference lists and open from Administration Setting › Geographical Masters, with the same routes and rights. India Geography Import opens from Administration Setting › Geographical Masters, above Countries, with the same route and rights. System Configuration is removed. Device Registration is the last item under Admin Monitoring and stays display-only. Administration Setting opens only from Admin Dashboard, not from Master Dashboard or Business Operations. The old Administration heading is removed; Admin Dashboard stays on the Dashboard menu.

| Key | Title | Path | Action | Resource | Permission needed | List scope | Entry scope (label shown) | Modules placement | Business placement | Status |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| new.sales-invoice | Sales invoice | `sales/invoices/new` | Create (new entry) | `sales.invoice` | VIEW on its list + CREATE at the working branch (at company level, CREATE at any branch); module `sales` on | Follows the working branch | `branch-type`: Branch and line of business | Sales › Sales invoices › Add | Sales | Built, same editor as Add |
| new.purchase-bill | Purchase bill | `purchase/bills/new` | Create (new entry) | `purchase.bill` | VIEW on its list + CREATE at the working branch (at company level, CREATE at any branch); module `purchase` on | Follows the working branch | `branch-type`: Branch and line of business | Purchase › Purchase bills › Add | Purchase | Built, same editor as Add |
| new.receipt | Receipt | `finance/payments/new?kind=receipt` | Create (new entry) | `finance.payment` | VIEW on its list + CREATE at the working branch (at company level, CREATE at any branch); module `finance` on | Follows the working branch | `branch`: Branch only | Finance › Payments and receipts › Add | Finance | Built, same editor as Add |
| new.payment | Payment | `finance/payments/new?kind=payment` | Create (new entry) | `finance.payment` | VIEW on its list + CREATE at the working branch (at company level, CREATE at any branch); module `finance` on | Follows the working branch | `branch`: Branch only | Finance › Payments and receipts › Add | Finance | Built, same editor as Add |
| new.journal | Journal | `finance/journals/new` | Create (new entry) | `finance.journal` | VIEW on its list + CREATE at the working branch (at company level, CREATE at any branch); module `finance` on | Follows the working branch | `branch`: Branch only | Finance › Journal entries › Add | Finance | Built, same editor as Add |
| new.stock-transfer | Stock transfer | `inventory/transfers/new` | Create (new entry) | `inventory.stock_transfer` | VIEW on its list + CREATE at the working branch (at company level, CREATE at any branch); module `inventory` on | Follows the working branch | `branch`: Branch only (moves stock out of the working branch) | Inventory › Stock transfers › Add | Stock | Built, same editor as Add |
| new.stock-adjustment | Stock adjustment | `inventory/adjustments/new` | Create (new entry) | `inventory.stock_adjustment` | VIEW on its list + CREATE at the working branch (at company level, CREATE at any branch); module `inventory` on | Follows the working branch | `branch`: Branch only | Inventory › Stock adjustments › Add | Stock | Built, same editor as Add |
| new.credit-note | Credit note | `sales/credit-notes/new` | Create (new entry) | `sales.credit_note` | VIEW on its list + CREATE at the working branch (at company level, CREATE at any branch); module `sales` on | Follows the working branch | `source`: From its source document (the invoice) | Sales › Credit notes › Add | Sales | Built, same editor as Add |
| new.debit-note | Debit note | `purchase/debit-notes/new` | Create (new entry) | `purchase.debit_note` | VIEW on its list + CREATE at the working branch (at company level, CREATE at any branch); module `purchase` on | Follows the working branch | `source`: From its source document (the bill) | Purchase › Debit notes › Add | Purchase | Built, same editor as Add |
| new.pos-sale | POS sale | `pos/sales/new` | Create (new entry) | `pos.sale` | VIEW on its list + CREATE at the working branch (at company level, CREATE at any branch); module `pos` on | Follows the working branch | `cash-session`: Your cash session's store (a selected working branch filters the sessions offered) | Point of sale › POS sales › Add | Point of sale | Built, same editor as Add |
| new.quotation | New quotation | `sales/quotations/new` | Create (new entry) | `sales.quotation` | VIEW on its list + CREATE at the working branch (at company level, CREATE at any branch); module `sales` on | Follows the working branch | `branch-type`: Branch and line of business | Sales › Quotations › Add | Sales | Built, same editor as Add |
| new.sales-order | New sales order | `sales/orders/new` | Create (new entry) | `sales.order` | VIEW on its list + CREATE at the working branch (at company level, CREATE at any branch); module `sales` on | Follows the working branch | `branch-type`: Branch and line of business | Sales › Sales orders › Add | Sales | Built, same editor as Add |
| new.purchase-order | New purchase order | `purchase/orders/new` | Create (new entry) | `purchase.order` | VIEW on its list + CREATE at the working branch (at company level, CREATE at any branch); module `purchase` on | Follows the working branch | `branch-type`: Branch and line of business | Purchase › Purchase orders › Add | Purchase | Built, same editor as Add |
| new.goods-receipt | New goods receipt | `purchase/receipts/new` | Create (new entry) | `purchase.goods_receipt` | VIEW on its list + CREATE at the working branch (at company level, CREATE at any branch); module `purchase` on | Follows the working branch | `source`: From its source document (the purchase order) | Purchase › Goods receipts › Add | Purchase | Built, same editor as Add |

## 5. Routes deliberately not in either menu (with reason)

| Route | Why it is not a menu entry |
| --- | --- |
| `dashboard` | Pinned at the top of both menus (not a section entry). |
| `account` | Reached from the user menu (top right), for every signed-in user. |
| `*/[id]` detail pages (invoices, bills, orders, quotations, notes, receipts, journals, payments, transfers, adjustments, POS sales and returns, POS sessions, production orders, payroll runs, accounts, users, roles) | Need a record id; opened from a row of their list. |
| `*/[id]/edit` | Need a draft record id; opened from the record, only when the server says it may be edited. |
| `*/[id]/print` | Need a record id; opened from the record's Print action (PRINT right). |
| `payroll/payslips/[runId]/[employeeId]` | Opened from a payroll run. |
| `[module]/[resource]` (generic frame) | Shows "Page not found" for any address that is not a defined page; no menu links to it. |
| `select-company`, sign-in, password and two-step pages | Outside a company; not part of the company menus. |

## 6. Creates that are not shortcuts (with reason)

These masters and records are created inside their own page (a dialog or a step of another document), not on a
separate route, so the menus offer the page and the page offers New:
customers, suppliers, items, chart of accounts, employees, BOMs, production orders, payroll runs, POS sessions,
POS returns (from a POS sale), e-invoices and e-way bills (from a sales invoice), bank reconciliation and year-end
closing (inside their pages), leave requests, leave types and attendance (inside their pages). Adding a separate route for any of
them is a later, separate change and is not part of MASTER-01.

## 7. Known gaps found during the inventory (not changed here)

- Leave types are managed inside the Leave page (Add a leave type), not as their own menu entry. That is fine for
  now; the register records it as Covered elsewhere (MR-PPL-03).
- The units, payment modes, TDS sections, note reasons, adjustment reasons and Indian state list are fixed lists in
  code, not masters. See the register.
- Fixed in PR 34 round 1: payment and receipt share one list page, and the new-entry links did not show as current
  while their editor was open; the shared resolver now marks the exact link.
