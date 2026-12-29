# SPJ GROUP ERP

Multi-company ERP for SPJ GROUP (Santan Parwati): one sign-in, many companies, access by role down to company, module, action and branch.

| Part | Stack | Folder |
|---|---|---|
| API | Go 1.27, chi, pgx, goose migrations, argon2id, JWT cookies | `backend/` |
| Web | Next.js 16 (App Router, Cache Components), React 19, Tailwind v4, TanStack Query | `frontend/` |
| Database | PostgreSQL 17 | dev cluster in `.dev/` (not committed) |

The project is **SPJ_GROUP_DUET**, an independent ERP platform built only on its own approved business requirements and architecture. "SPJ GROUP ERP" is the name the app shows on screen.

The organisation model has six levels: **Group of Companies → Business Category → Business Sub-Category → Type of Business → Company → Branch / Location**. Companies and types of business are many-to-many: a company can have several types, under different categories of its group, with exactly one primary. Each company owns its own locations (code, name and address); two companies can work at the same address with independent records, and separate businesses use separate branches. A company's modules are those that any of its types turns on; a group admin can also switch a module on or off for one company, or let it follow the types again. These six levels are final and locked by the owner: see [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) before changing them (it also lists what the code does not enforce yet, and the owner's decisions G1 to G7 on access, branch readiness, entry versus reporting, expenses, bank accounts and locations), and [CLAUDE.md](CLAUDE.md) for the rules every AI agent and developer follows.

## Run it locally

On Linux or macOS, from the repository root: `bash scripts/dev.sh`. It builds the API, applies `-release`, then starts the API and the web app. Ctrl+C stops both.

You need Go 1.27+, Node 22.24.0 (the tested release in `frontend\.nvmrc`; any Node 22 from 22.22.2 also works, and npm stops early with a clear message on an older one), and the PostgreSQL 17 binaries (the script defaults to `D:\PostgreSQL-17\pgsql\bin`; pass `-PgBin` or set `PG_BIN` to use another folder).

**1. Database.** It runs as a separate cluster on port **5433**, so it never touches a PostgreSQL server you already run on 5432.

```powershell
.\scripts\dev-db.ps1 init     # first time: creates the cluster, the spj_group_duet database and backend\.env
.\scripts\dev-db.ps1 start    # later runs
.\scripts\dev-db.ps1 status
.\scripts\dev-db.ps1 stop
.\scripts\dev-db.ps1 reset    # empties the spj_group_duet database and deletes the old spj_erp one (asks you to type RESET) and sets SEED_DEMO=false
```

**2. API** on the port in `HTTP_ADDR` (default `:8080`; if another program holds that port, set another one in `backend\.env`, for example `:8081`). It never changes the database when it starts: after every build, run `-release` once to apply migrations and historical updates (it takes a safety backup first), then start it ([docs/RELEASE.md](docs/RELEASE.md)). The API can serve with a login that reads and writes rows only, apart from the login that runs migrations and the one that takes backups ([docs/DATABASE_ROLES.md](docs/DATABASE_ROLES.md)); with one login it works as before. Health: `/api/v1/health/live` says the process runs, `/api/v1/health/ready` (and the original `/api/v1/health`) says the database and schema are ready ([docs/HEALTH.md](docs/HEALTH.md)). Demo data is loaded by `-release` only when `backend\.env` has `SEED_DEMO=true`; it is off by default.

```powershell
cd backend
go build -o bin\api.exe .\cmd\api
.\bin\api.exe -release
.\bin\api.exe
```

**Your own first company.** On an empty database, create the first company and the super admin by answering a few questions (company code, legal name, GST state, GSTIN, whether to make a head office now, business types, admin email and name). A head office is optional and the default answer is no: the company then starts with no head office and no branch, and its first branch, added from the admin screens, is an ordinary branch. It prints a one-time password to sign in with; you choose your own at first sign-in. Then add more companies, branches, types of business, users and roles from the admin screens.

```powershell
cd backend
.\bin\api.exe -setup
```

To start over, stop the API, run `.\scripts\dev-db.ps1 reset`, and run the setup again.

**3. Web** on http://localhost:3000. It forwards `/api/*` to the API (`API_URL`, default `http://localhost:8080`; set it in `frontend\.env.local` to the same port as `HTTP_ADDR`, for example `API_URL=http://localhost:8081` for `HTTP_ADDR=:8081`; [docs/TOOLCHAIN.md](docs/TOOLCHAIN.md) shows how to read both).

```powershell
cd frontend
npm install
npm run dev
```

If port 3000 is taken, Next picks the next free port. Then set `APP_BASE_URL` in `backend\.env` to that address, so password-reset and invitation links in emails point to the right place. Without SMTP, delivery is disabled and no links are logged. Use a private local SMTP sink with synthetic accounts for development.

**Email.** To send invoices and reset or invitation links by email, set an SMTP account in `backend\.env`:

```
SMTP_HOST=smtp.gmail.com        # or your provider's server
SMTP_PORT=587                   # 587 uses STARTTLS; 465 uses TLS from the start
SMTP_USER=accounts@yourcompany.in
SMTP_PASSWORD=app-password
MAIL_FROM=SPJ Accounts <accounts@yourcompany.in>
```

## Demo logins

All demo users share the password in the `DemoPassword` constant in [`backend/internal/seed/seed.go`](backend/internal/seed/seed.go). They exist only when `SEED_DEMO=true` and `APP_ENV=development`. Demo data is off by default; to try it, set `SEED_DEMO=true` in `backend\.env` on an empty database. A later release adds missing demo data only to the group the demo seed itself created (recorded in `demo_installations`, or the exact pre-B04 demo group); on a database made with `-setup`, or when this is unclear, it writes nothing and logs why, whatever the group code.

| Email | Who | What they can open |
|---|---|---|
| `admin@spj.local` | Super admin | Everything, in all 5 companies |
| `group.admin@spj.local` | Group admin | All companies of SPJ Group |
| `ravi@spj.local` | Accountant at SPJ Traders, Sales manager for the Retail type | SPJ Traders: journal vouchers, the chart of accounts and the financial statements (makes and approves vouchers, cannot cancel them). SPJ Retail: sales. Different modules and actions in each |
| `auditor@spj.local` | Auditor on the International trade sub-category | SPJ Traders (through its Export type), read-only |
| `store@spj.local` | Storekeeper at one branch | SPJ Traders, Bhiwandi warehouse only: items, stock and its own drafts of adjustments and transfers, which it cannot approve |
| `neha@spj.local` | Finance viewer at SPJ Engineering | Must set a new password at first sign-in |
| `priya@spj.local` | Company admin at SPJ Traders | Administration of SPJ Traders only, not group-wide |
| `arjun@spj.local` | Sales manager at one branch | SPJ Traders, Pune branch only: its invoices, and nothing at other branches |
| `kavita@spj.local` | Purchase manager at SPJ Traders | Purchase bills and suppliers at every branch: book, approve, cancel, print, export |
| `vikram@spj.local` | Purchase executive at one branch | SPJ Traders, Bhiwandi warehouse only: books and edits bills and suppliers, cannot approve, cancel or export |
| `deepak@spj.local` | Inventory manager at SPJ Traders | Items, stock and the stock ledger at every branch; approves, cancels and prints stock adjustments and transfers |
| `hr@spj.local` | HR manager at one branch | SPJ Traders, Bhiwandi warehouse only: employees, attendance and leave (marks, approves, cancels), but never sees pay or payroll |
| `payroll@spj.local` | Payroll manager at SPJ Traders | Payroll runs, payslips and the payroll rules at every branch; sees and edits employees' pay, reads attendance and leave, cannot add employees |
| `production@spj.local` | Production manager at SPJ Engineering, Nashik plant only | Bills of materials, production orders (draft, complete, cancel, print), reads items and the stock ledger; cannot see payroll |
| `cashier@spj.local` | Cashier at SPJ Retail, Andheri store only | Opens and closes their own cash session, bills at the counter and prints receipts; cannot cancel a bill |
| `storemanager@spj.local` | Store manager for all of SPJ Retail | Every cash session and counter sale, cancels bills, closes any session, reads items, the stock ledger and the sales reports |

Demo roles and users added in a later version are created on the next start of the API, even when the database was seeded before. So are the demo branch addresses, customers, suppliers and items (and the items' purchase prices and reorder levels), but only where a branch has no address, a company has no customers, suppliers or items yet, or an item has no purchase price or reorder level. SPJ Traders also gets approved opening stock at its three branches, and two drafts by the Bhiwandi storekeeper (a transfer to Pune and a damage write-off), if it has no stock documents yet. It also gets three journal vouchers at head office (two approved, one draft) if it has none. Documents approved before Finance existed get their journal entries on that start too. Nothing else in an existing database is changed.

## The interface

- **Menu layout:** a vertical sidebar (expanded, or collapsed to icons with flyout menus) or a horizontal menu bar with drop-down menus. Switch it from the palette icon in the top bar, the user menu (Appearance), or Ctrl+K.
- **Theme:** light, dark or system, eight accent colours, comfortable or compact density, and four corner styles. A script in `<head>` applies them before the first paint, so there is no flash. They are saved in the browser and to the user's account, so they follow the user to other devices.
- **Top bar:** company switcher (grouped by category and type), branch picker, search and command palette (Ctrl+K), theme, notifications, and the user menu.
- **Permissions:** the menu shows only modules switched on for the company and pages the user can View. Page buttons (New, Import, Export, Print) appear only for allowed actions, at the selected branch. Every module page shows a "Your access" panel.
- **Account:** profile, password change with live policy checks, signed-in devices (sign out any of them), and appearance.
- **Sign-in pages:** sign in, forgot password, reset password (also used for invitations), and a forced password change.
- Works on phones: the menu becomes a drawer, and the branch picker moves into it.

## Working context (company, branch, line of business)

The selector at the top (in the menu on a phone) sets what you work in: a company, a branch, and
the branch's line of business (type of business). It has three ways of choosing, which all give the
same result: **Company wise** (the default: company, then branch, then line of business), **Business
type wise** (line of business first, then a company and branch that carry it) and **Branch wise**
(any of your branches, shown with its company). A branch with one line of business needs no choice;
a branch with several asks which one. New invoices, bills and orders start from this context. Each
browser tab keeps its own choice, and a choice that is no longer allowed is cleared with a note.

The server can also refuse entries made outside a branch's lines of business, or by someone whose
access comes only from a category, sub-category or type grant. This is **off** until an
administrator has run `scripts\operational-scope-review.sql` (read-only) and fixed what it lists;
then set `OPERATIONAL_SCOPE=enforce` in `backend\.env`. See `docs/OPERATIONAL_VIEWS.md`.

A grant at a category, sub-category or type of business alone still opens the company today. With
`ACCESS_SCOPE=enforce` it gives nothing, and only grants at the group, a company or a branch count
(a company or branch grant can be narrowed to types). Off by default; see
`docs/F24_ACCESS_ENFORCEMENT.md`.

## Administration

Under **Administration** in each company. It needs the permission for the whole company; a role limited to one branch never opens it.

| Screen | What it does |
|---|---|
| Group setup | Group admins only (Meera Shah in the demo). The group's business categories, sub-categories and types of business: add, rename, reorder, delete empty ones, and set their modules (a category's default list, which a sub-category or type can add to or take from). Companies of the group: add a company with its types of business and a head office, or with no head office (a head office is optional: mapping a location, in any order, always adds it as an ordinary branch; a company or group administrator can make one location the head office later with *Make head office*, convert it back with *Convert to branch*, or move it to another location in one step). *Head offices to review* lists every current head office of the group with how it got that designation, so a wrong one can be converted to a branch without losing any record, change a company's types (a company can sit under several), close or reopen a company. Locations of any company of the group (head office, branches, plants, warehouses, stores): add, rename, move or close them without switching company. The *Whole tree* view shows all six levels at once: group, business categories, sub-categories, types of business, the companies under each type (a company with two types appears under both) and each company's locations. |
| Users and access | Everyone with access to the company, including grants made higher up (group, category, type). Invite a user with a first role, add or remove roles, add exceptions (allow or deny one action on one screen, with a reason and an end date), send a reset link or a new invitation, turn sign-in off or on, and require or reset two-step sign-in. Each user page shows their combined access. |
| Roles | Standard, group and company roles. The permission matrix ticks actions per screen. A company admin can create roles for their company, starting from an existing one. |
| Branches | Add locations, edit them, close them. A head office is optional; at most one open head office per company, set only by an explicit *Make head office*. |
| Company settings | Legal details, GSTIN, financial year. Modules follow the company's types of business; a group admin can switch one on or off for the company. |
| Audit log | Changes to access and settings, and the sign-ins of people who work in the company, in plain words. Filter by kind, search, load older entries. |
| Recycle Bin | Nothing is deleted for good. A deleted draft voucher (quotation, order, invoice, credit or debit note, goods receipt, bill, payment, journal, stock transfer or adjustment, payroll run, production order), a deleted bill of materials or role, and a closed customer, supplier, item, ledger account or bill of materials stay in the database with who deleted or closed them and when, and wait here. **Restore** (or **Reopen** for a closed master) puts it back on its own screen exactly as it was, and both steps are in the audit log. Each person sees only what their roles let them see; restoring needs the right to delete that kind of voucher, or to edit that master. A restore is refused, with the reason, when the number, code or payroll month is now used by another record, or when what the draft was made from was deleted, cancelled or converted again. Group administrators also see deleted branch locations and business categories, sub-categories and types. Whoever can see the audit log can open the Recycle Bin. |
| Database Backup | Super admins only. Make a backup of the whole database (every company), download it, upload a backup made earlier, restore one, or delete old ones. Restoring replaces everything in the database with the backup; you type RESTORE to confirm, and a safety copy of the current data is made first (listed as *Before a restore*). If the restore fails part way, nothing changes. Everyone using the app sees "please wait" for those moments, and afterwards they may need to sign in again. The files are kept in `BACKUP_DIR` (default `backend\backups`); locally the API needs `PG_BIN`, the folder with `pg_dump`, `pg_restore` and `psql`, which `scripts\dev-db.ps1 init` writes into `backend\.env`. Every backup, download, upload, restore and delete is in the audit log. |

The rule everywhere is **admin of that level**:

- You can change access only at places you administer: the place itself or anything above it.
- You can give a role only if you hold every permission in it at that place. The matrix greys out what you cannot add.
- Nobody can change their own access.
- Turning sign-in off, two-step sign-in rules, and switching modules apply to every company, so they need a group admin.
- A super admin can do everything.
- Only a super admin can create a new group; there is no screen for it yet, as SPJ Group is the only group.

Every change is written to the audit log. Changes take effect on the user's next request; no sign-out is needed.

**Approval limits.** Below the matrix, a role page lists the screens the role can approve on (quotations, sales orders, invoices, credit notes, purchase orders, bills, debit notes, payments and receipts, journals) with an *Approve up to* amount for each. Empty means no limit. Someone above their limit sees "You can approve purchase bills up to ₹50,000. This one is ₹72,000, so someone with a higher limit needs to approve it." The amount is the document's total with GST (for a journal, its total debit). A person with several roles gets the highest limit among the roles that let them approve there, and no limit if any of those roles, or an allow exception, has none. The built-in admin roles and super admins have no limit.

**Cost prices and stock values.** "Cost prices and stock values" (`inventory.cost`) is a separate right under Inventory. Without it a user still sees items, quantities and stock movements, but purchase prices, cost rates, stock values and the cost columns of inventory reports and downloads are left out, and they cannot set a purchase price. Every role that could see items gets it by default; take it away on a role or a user in the admin screens. Purchase and manufacturing screens are not affected.

**Own records only.** On a role page, *Own records only* lists the document screens the role can see (quotations, sales orders, sales invoices, credit notes, purchase orders, purchase bills, debit notes). Tick one and someone with that role sees, prints, edits and approves only the documents they created there, for example a salesperson and their own orders; lists and downloads leave the rest out, and opening someone else's document says it was not found. If another of their roles, or an allow exception, shows everyone's documents on that screen, they see everyone's. The limit is kept by a database row policy (`own_records`), set per request for that screen. Reports are not limited by it: they have rights of their own.

## Two-step sign-in

Anyone can turn it on under **My account → Sign-in and security**, with an authenticator app such as Google Authenticator, Microsoft Authenticator or Authy (time-based codes, RFC 6238). After the password, sign-in asks for the 6-digit code from the app.

- **Setup:** confirm the password, scan the QR code (or type the key), enter a code. Ten recovery codes are shown once, to copy or download; each signs in once if the phone is lost. Other devices are signed out.
- **Sign-in:** the password gives a 5-minute step, not a session. A code is accepted once, within 30 seconds either side. Five wrong codes end the step, and wrong codes count towards the 15-minute account lock like wrong passwords.
- **My account:** make new recovery codes or turn it off, both with the password and a current code.
- **Administrators** (group admins, on the user page): *Required* makes it compulsory. A user who has not set it up can then sign in only to set it up; every other screen answers *mfa_setup_required*. *Reset* is for a lost phone: it removes the app and recovery codes and signs the user out everywhere.
- **Privileged users (on by default since B05 F25, owner decision 2026-12-17):** super admins, group and company admins, and anyone whose role can change users or roles, approve payments, journals, bank or period entries, change payroll, or change employee records must use two-step sign-in and cannot turn it off; their user page shows it as *required for admins*. At the next sign-in they can only set it up. `MFA_FOR_ADMINS=false` turns this off. Everyone else may turn it on for themselves.
- **Emergency recovery (lost phone and lost recovery codes):** on the server console, `api -mfa-reset <email> -operator "<name>" -reason "<why>"` removes the app and codes, signs the user out everywhere, mails them and writes `auth.mfa_emergency_reset` to the audit log. It needs database access, so it cannot be run from the web.
- **Audit trail (B05 F27):** entries cannot be changed or deleted; if one cannot be written the change is not saved, the super admins get a mail and the entry waits in `BACKUP_DIR/audit-spool`; once the database works again, run `api -audit-reconcile` on the server. Security incidents (account locked, token reused, rights changed, many exports) are mailed to the super admins. See docs/F27_AUDIT.md.
- **Session limits:** a session ends after 15 minutes without activity (`SESSION_IDLE_TIMEOUT`) and at most 8 hours after sign-in (`REFRESH_TOKEN_TTL`), whatever is happening; both are owner decisions of 2026-12-17.
- **Storage:** the app secret is encrypted with AES-256-GCM using `MFA_ENCRYPTION_KEY`; recovery codes and the sign-in step are kept only as SHA-256 hashes. In development an unset key is derived from `JWT_SECRET`; elsewhere the API refuses to start without it. `scripts\dev-db.ps1 init` writes a random one into a new `.env`.
- Every change, and every sign-in with a code or recovery code, is in the audit log. Emails tell the user when it is turned on, off, reset, or a recovery code is used.

## Sales invoices

Under **Sales** in each company: **Sales invoices** and **Customers**.

- **Draft, approve, cancel.** A new invoice is a draft without a number. Approving it gives the next number of the issuing branch's series for the financial year, like `PUN/2627/0001`, with no gaps or repeats even when two people approve at once. An approved invoice cannot be edited or deleted, only cancelled with a reason; the number stays used. A draft can be deleted.
- **GST.** The branch's state and the place of supply decide the tax: the same state gives CGST and SGST, another state or an export gives IGST. The place of supply follows the customer's state, and a registered customer's GSTIN fixes it. Amounts are worked out in whole paise, the same way in the browser and on the server, and the total is rounded to the rupee with a round-off line. A branch needs its state set in Administration › Branches before it can invoice.
- **Form.** Pick a customer (or add one on the spot) and items by searching. The due date follows the customer's credit days. Totals and the amount in words update as you type. "Save and approve" does both in one go for people who can approve.
- **List.** Tabs by status with counts, search by number, customer, GSTIN or reference, a date range, a branch filter, sortable columns, and the approved value of what is shown. The filters stay in the address, so Back returns to the same list. Export downloads the filtered list as CSV.
- **Print.** An A4 tax invoice with the company, the bill-to party, HSN/SAC codes, tax per line, totals and the amount in words. Drafts and cancelled invoices print with a watermark. Printing an approved invoice is counted, and the count is shown on the invoice.
- **PDF and email.** The **PDF** button downloads the same invoice as a PDF made on the server (with the e-invoice QR code and e-way bill number when they exist). **Email** sends an approved invoice to the customer's address (or any you type, with Cc) as a PDF attachment; replies go to the sender's own address, and each send shows in the invoice's history. Email needs an SMTP account in `backend/.env` (see below); without one the button explains that email is not set up. The PDF font covers English and the ₹ sign, not Devanagari names.
- **Import.** **Import** reads a CSV file, one row per invoice line; rows with the same *Invoice key* make one invoice. Download the template from the dialog. Branch and customer go by code (or the customer's GSTIN); an *Item code* fills the description, HSN, unit, rate and GST rate from the item; dates may be `YYYY-MM-DD` or `DD-MM-YYYY`; a blank due date uses the customer's credit days. **Check the file** lists every mistake by row and column without saving anything; **Import** then saves every invoice as a draft, or none. A reference already used for the same customer is refused, so a file imported twice is caught. Up to 500 invoices and 3,000 rows a file. Needs Import and Create at the branch.
- **Customer and supplier import.** **Customers** and **Suppliers** each have an **Import** button for bringing over an existing list: one row per party with code, name, GSTIN, state, address, email, phone and credit days, checked exactly as the form checks it. A blank code gets the next free `C0001` / `S0001` code; the state may be a name or GST code, or blank when the GSTIN gives it. A code or GSTIN already in use, or repeated in the file, is refused. A commit needs one Idempotency-Key, so a retry of the same request does not add the rows twice. Check first, then every row is added or none. Up to 2,000 rows a file; needs Import and Create.
- **Permissions, per action and branch.** View, Read, Create, Edit, Delete (also used to cancel), Approve, Print (also PDF and email), Download and Import each need the permission at the invoice's branch. A user whose role covers one branch sees only that branch's invoices; the database itself enforces this with row-level security, not only the API.
- **Safety.** A form submitted twice creates one invoice (an `Idempotency-Key` header). Two people editing the same draft cannot overwrite each other: the second save is refused and asks to reload.

Every change, approval, cancellation, print and export is written to the audit log (filter **Sales**).

To try the limits, sign in as `ravi@spj.local` (can draft invoices at SPJ Traders until the end of 2026 but not approve them) and `arjun@spj.local` (sales manager at the Pune branch only).

## Purchase bills

Under **Purchase** in each company: **Purchase bills** and **Suppliers**. A purchase bill records an invoice a supplier sent you. It follows the same rules as a sales invoice, with these differences:

- **Draft, approve, cancel.** Our bill number is given on approval, from the receiving branch's purchase series for the financial year, like `BHW/PB/2627/0001`. An approved bill can only be cancelled with a reason; a draft can be deleted.
- **Each supplier invoice is booked once.** The supplier's invoice number and date are required. A second live bill for the same supplier, invoice number and financial year is refused, naming the bill that already has it, even when that bill is at a branch you cannot see (a unique index in the database enforces it). After a cancellation the invoice can be booked again, for example when the supplier sends a revised one.
- **GST.** The supplier's state and the place of supply decide the tax: the same state gives CGST and SGST, otherwise IGST. The place of supply defaults to the receiving branch's state. An unregistered or foreign supplier cannot charge GST, so its lines stay at 0%.
- **Reverse charge.** Tick it when you pay the GST to the government instead of the supplier (goods transport, legal services, imported services and so on). The GST is worked out and recorded, but left out of what is payable to the supplier; the form, detail and voucher show it as a separate line.
- **Dates.** Bill date is when it is booked; the due date runs from the supplier's invoice date by the supplier's credit days. The list shows what is still owed on each bill, overdue unpaid bills in red, and an Overdue filter that leaves out bills already paid.
- **Form, list, print.** The form picks suppliers and items by search, with each item's purchase price as the rate, and can add a supplier on the spot. The list searches by bill number, supplier, the supplier's invoice number, GSTIN or reference. Export gives the columns an input-credit reconciliation needs. Print is an A4 purchase voucher with signature boxes; approved copies are counted.
- **Import.** **Import** reads a CSV file, one row per bill line; rows with the same *Bill key* make one bill. Download the template from the dialog. Branch and supplier go by code (or the supplier's GSTIN); an *Item code* fills the description, HSN, unit, purchase price and GST rate from the item; *Reverse charge* is Y or N; a blank bill date uses the supplier's invoice date and a blank due date the supplier's credit days. **Check the file** lists every mistake by row and column, including a supplier invoice already booked or repeated in the file, without saving anything; **Import** then saves every bill as a draft, or none. Up to 500 bills and 3,000 rows a file. Needs Import and Create at the branch.
- **Permissions and safety** work as for sales invoices: every action is checked at the bill's branch, the database limits a branch-only user to that branch's bills, a repeated submit creates one bill, and stale edits are refused.

Every change is written to the audit log (filter **Purchase**). Try it as `kavita@spj.local` (purchase manager) and `vikram@spj.local` (can book bills at the Bhiwandi warehouse but not approve them).

## Quotations and orders

Under **Sales**: **Quotations** and **Sales orders**. Under **Purchase**: **Purchase orders**. They work like invoices and bills (draft, approve, cancel with a reason, the same GST rules, permissions per action and branch, row-level security, safe resubmits and stale edits refused), with these differences:

- **The chain.** An approved quotation becomes a sales order with one button, an approved sales order becomes a sales invoice, and an approved purchase order becomes a purchase bill (asking for the supplier's invoice number and date). The new document is a draft with the same party and lines, linked back to the order, for you to check and approve. Making one needs the right to create that document.
- **One at a time.** While the document made from an order is live, the order shows as *Done* with a link to it, cannot be turned again and cannot be cancelled. Deleting or cancelling that document opens the order again.
- **Numbers and dates.** Approval numbers them per branch and financial year: `PUN/QT/2627/0001`, `PUN/SO/2627/0001`, `BHW/PO/2627/0001`. A quotation has a *Valid until* date, a sales order a *Delivery by* date and a purchase order an *Expected by* date. A sales invoice made from an order is due after the customer's credit days.
- **Purchase orders** follow the purchase bill's tax rules: the place of supply is the receiving branch's state, the supplier's state decides CGST and SGST or IGST, reverse charge can be switched on, and an unregistered supplier without reverse charge charges no GST.
- **Lists** have All, Drafts, Open (approved, not yet turned), Done and Cancelled tabs, show the value of open orders, search, filter by date and branch, and export to CSV. Each prints on A4, marked as a quotation or order and not a tax invoice.

Every change is written to the audit log.

## Goods receipts

Under **Purchase**: **Goods receipts** (GRN). A goods receipt records goods that arrived against an approved purchase order, before or without the supplier's bill. It follows the same draft, approve and cancel flow, permissions per action and branch (`purchase.goods_receipt`), row-level security, safe resubmits and stale-edit checks as other documents.

- **Starting one.** Use *Receive goods* on an approved purchase order, or pick the order on the *New* screen. Enter what came in on each goods line, with the supplier's challan number and date and the vehicle number if you have them. Services on the order are not received. An order can be received in parts, over several receipts, until every goods line has come in.
- **What approval does.** It numbers the receipt per branch and financial year (`BHW/GRN/2627/0001`), brings the goods into stock at the receiving branch at the order rate after discount, and posts *Stock in hand* against *Goods received, not billed* (a new liability account, 2110). Cancelling it reverses both.
- **The bill.** Use *Make bill* on an approved receipt and enter the supplier's invoice number and date. A draft purchase bill is made with what is not yet billed, at the order prices and GST, linked line by line to the receipt. Change the prices to match the invoice and approve it. A billed line moves no stock again; the bill clears *Goods received, not billed* at the receipt value, and any price difference adjusts the stock value. A receipt can be billed in parts, and a bill can never take more than was received.
- **Rules.** An order billed straight away cannot also be received, and an order with goods receipts is billed from the receipts, not from the order. A receipt with a bill (even a draft) cannot be cancelled; cancel or delete the bill first. An approved order with receipts cannot be cancelled.
- **List and print.** Tabs for All, Drafts, Approved, Not fully billed and Cancelled, with the value received but not yet billed. Print is an A4 goods receipt note with Received by and Checked by boxes.

## Credit notes and debit notes

Under **Sales**: **Credit notes**, made against an approved sales invoice. Under **Purchase**: **Debit notes**, made against an approved purchase bill. They follow the same draft, approve and cancel flow, permissions, row-level security, safe resubmits and stale-edit checks as the documents they correct.

- **Starting one.** Use *Make credit note* (or *Make debit note*) on the invoice or bill, or pick the document on the *New* screen. The party, place of supply, tax type and reverse charge come from that document and cannot be changed; tick the lines the note covers. Discount and GST rate come from each line.
- **Reasons.** *Goods returned* moves stock: returned goods come back into stock at the invoice's branch, or go out of stock at the bill's branch. *Price or rate difference* and *Other correction* change only the amount: enter the quantity it applies to and the reduction per unit.
- **Limits.** A note cannot be dated before its document or in the future, cannot return more than is left on a line after earlier notes, and cannot take off more of a line's value than is left. Approval checks these again under a lock.
- **What approval does.** It numbers the note per branch and financial year (`BHW/CN/2627/0001`, `BHW/DN/2627/0001`), reduces what is owed on the invoice or bill (its balance and paid status count the note), posts to the books (a credit note reverses sales, output GST and, for returns, the cost of goods sold; a debit note reverses the purchase, input GST and reverse-charge GST), and puts it in GSTR-1 table 9B (registered buyers, and large inter-state or export notes to unregistered buyers) or nets it off the B2C small table, and in GSTR-3B.
- **Cancelling** a note undoes all of that. An invoice or bill with an approved note cannot be cancelled until the note is cancelled.
- **Lists** have All, Drafts, Approved and Cancelled tabs, show the approved value, search, filter by date, branch and document, and export to CSV. Each note prints on A4.

Sales and purchase reports take approved notes off their totals, on each note's own date (see Reports).

## E-invoicing

Under **Sales → E-invoices**, and on each approved invoice and credit note. E-invoicing gets an IRN (Invoice Reference Number) and a signed QR code from the GST portal for B2B and export invoices and credit notes.

- **Switching it on.** An admin sets it under *Admin → Company settings → E-invoicing*: on or off, the date it applies from (documents dated earlier are left out), and the mode. **Sandbox** (the default) answers inside the app, without the GST portal, so the whole flow can be tried: the IRN is worked out the portal's way, but the acknowledgement and QR are test values and every screen and print says the IRN is not valid. **Live** is for real reporting through a GSP (see below). Each change is recorded in the audit log.
- **GSTIN per location.** A branch in a state where the company has its own GST registration can carry that GSTIN (*Admin → Branches*); it must belong to the branch's state. Invoices and credit notes from that branch print and report it; other branches use the company's GSTIN.
- **What it covers.** Approved invoices and credit notes to a customer with a GSTIN, and exports (place of supply 96, reported as without payment of tax when no IGST is charged). Sales to unregistered buyers in India are B2C and are left out.
- **Checks before reporting.** The document's e-invoice panel builds the portal's JSON (schema 1.1) and lists anything the portal would refuse: a missing or invalid GSTIN, a seller GSTIN from another state, a buyer with the seller's own GSTIN, a missing address, city or 6-digit PIN code, a missing HSN code, or a document number the portal does not accept. Units are mapped to the portal's unit codes. The JSON can be downloaded.
- **Generate IRN** (needs approve rights on invoices or credit notes at that branch) reports it and keeps the IRN, acknowledgement number and date and the signed QR. The IRN, acknowledgement and QR then go on the A4 print. A refusal from the portal is kept with its reason and can be tried again.
- **Cancelling.** The portal takes a cancellation within 24 hours of the IRN, with a reason (duplicate, data entry mistake, order cancelled, other) and a remark (needs delete rights). While an IRN stands, the invoice or credit note itself cannot be cancelled; after the e-invoice is cancelled it can be, and the portal never takes that number again. After 24 hours, correct it with a credit or debit note.
- **The E-invoices list** shows every covered document with its status (not reported, IRN issued, refused, cancelled), with search by number, customer, GSTIN or IRN, and a branch filter.

**To go live**, the company needs:

1. Its GSTIN on the company (and on any branch with its own registration), with complete branch addresses and PIN codes.
2. Registration for the e-invoice API on the e-invoice portal, and a contract with a GSP (GST Suvidha Provider), which gives an API address, a client id, a client secret, and an e-invoice user name and password.
3. The API address, client id and user name entered in *E-invoicing* with the mode set to Live.
4. The secret and password set on the server, never in the app or the repository, as environment variables named after the company code: `EINVOICE_<CODE>_CLIENT_SECRET` and `EINVOICE_<CODE>_PASSWORD` (for SPJT: `EINVOICE_SPJT_CLIENT_SECRET`). The settings screen shows whether each one is set.
5. The connection to the chosen GSP's API. Each GSP signs requests in its own way, so this is added once the GSP is chosen (`backend/internal/einvoice/provider.go`); until then Live mode stops with a message and Sandbox keeps working.

## E-way bills

Under **Sales → E-way bills**, and on each approved sales invoice and stock transfer. An e-way bill is the permit from the e-way bill portal that goods need before they move, when they are worth more than the limit.

- **Switching it on.** An admin sets it under *Admin → Company settings → E-way bills*: on or off, the limit (₹50,000 by default; some states differ) and the mode. **Sandbox** (the default) answers inside the app, without the portal: the number and validity are test values and every screen and print says so. **Live** is for real e-way bills through a GSP (see below). Each change is recorded in the audit log.
- **What it covers.** Approved sales invoices (document type tax invoice; exports as sub-type export) and stock transfers between branches (delivery challan, for own use, within a state; tax invoice, sub-type supply, with IGST, to another state). Only goods count: services and HSN codes starting 99 are left out, so an invoice of services alone needs none, and a mixed invoice counts only its goods towards the limit. Above the limit an e-way bill is needed; below it, one can still be made.
- **Checks.** The panel builds the portal's JSON and lists anything it would refuse: a missing or invalid GSTIN (a receiving branch also needs one), a GSTIN from another state, a missing address or 6-digit PIN code, a missing HSN code, or a document number the portal does not accept. The JSON can be downloaded.
- **Make e-way bill** (needs approve rights on invoices or transfers at that branch) asks for Part B: the mode (road, rail, air, ship), the distance, and by road the vehicle number and type (regular or over-dimensional cargo), or by rail, air or ship the receipt or bill number and date. By road the vehicle can be left to the transporter by giving the transporter's id. A different delivery address can be given, and an export needs the port or place in India the goods go to. Validity is one day per 200 km (20 km for over-dimensional cargo), the first day running to midnight of the next day, counted from when the vehicle is given. The number, validity and vehicle go on the invoice print and the delivery challan.
- **Changing the vehicle** on the way (breakdown, transhipment, other) is kept as a list on the e-way bill; giving the first vehicle starts the validity.
- **Cancelling.** The portal takes a cancellation within 24 hours of making it, with a reason and a remark (needs delete rights). While an e-way bill stands, the invoice or transfer itself cannot be cancelled. After cancelling, a new e-way bill can be made for the same document.
- **The E-way bills list** shows every document above the limit and every document with an e-way bill, with its status (not made, made, refused, cancelled), expired and vehicle-pending marks, filters by document kind and branch, and search by number, party, e-way bill number or vehicle.

**To go live**, the company needs:

1. Its GSTIN on the company (and on any branch with its own registration), with complete branch and customer addresses and PIN codes.
2. Registration for the e-way bill API on the e-way bill portal, and a GSP (GST Suvidha Provider) for it, which gives an API address, a client id, a client secret, and an e-way bill user name and password.
3. The API address, client id and user name entered in *E-way bills* with the mode set to Live.
4. The secret and password set on the server, never in the app or the repository, as environment variables named after the company code: `EWAYBILL_<CODE>_CLIENT_SECRET` and `EWAYBILL_<CODE>_PASSWORD` (for SPJT: `EWAYBILL_SPJT_CLIENT_SECRET`). The settings screen shows whether each one is set.
5. The connection to the chosen GSP's API, added once the GSP is chosen (`backend/internal/einvoice/ewb_provider.go`); until then Live mode stops with a message and Sandbox keeps working.

## Inventory

Under **Inventory** in each company: **Items**, **Stock transfers**, **Stock adjustments** and **Stock ledger**. Stock is kept per branch: each branch is a location.

- **Items.** Goods carry stock; services (SAC codes, which start with 99) do not. Each item has a unit (a GST unit code such as NOS or KGS), sale and purchase prices, a GST rate and a reorder level. Once an item has stock movements, its kind and unit are fixed. The list shows stock on hand, at the working branch or over every branch you can see, and a Low stock filter.
- **Item import.** **Import** on the Items list (needs import and create rights on items) takes a CSV file with one row per item: code, name, kind (Goods or Service, blank means goods), HSN/SAC, unit, sale price, purchase price, GST % and reorder level. Download the template from the dialog. Every row is checked as the item form checks it, and a code that an item already has, or that appears twice in the file, is refused. A commit needs one Idempotency-Key, so a retry of the same request does not add the rows twice. A blank code gets the next free ITM001 or SRV001 code. The file is checked first, and nothing is saved unless every row is correct.
- **Reorder levels by branch.** The item form can set a reorder level for each branch. A branch left blank uses the item's level, but only once it has held the item, so a store that never stocked it is not reported low; 0 stops watching stock at that branch. An item is low when, at some branch in view (or at the working branch), stock is at or below the level that applies there. The items list, the stock screen (which marks the branch cells that are low) and the dashboard all use this. Changes to levels go in the audit log. Export gives a CSV.
- **Stock follows the documents.** Approving a goods receipt, or a purchase bill not made from one, brings its goods into the receiving branch; approving a sales invoice takes them out of the issuing branch; cancelling either puts the stock back. This happens in the same database transaction as the approval, so stock and documents never disagree. Lines without an item, and services, move no stock.
- **The ledger is never edited.** Every movement is a row; cancelling a document adds the opposite rows, dated like the original and marked as reversals. Invoices and bills approved before inventory existed were added to the ledger when it was created.
- **Cost of stock.** Every movement carries its value at cost, and each item at each branch keeps a running quantity and value. Goods come in at what they cost: a bill's taxable value, a goods receipt's order rate, an adjustment's rate. Goods go out (sales, stock removed by an adjustment, the sending end of a transfer) at the branch's average cost at that moment, value ÷ quantity, or under FIFO at the cost of the oldest batches (below); taking all the stock takes all its value. The receiving end of a transfer gets the same value. Returns from a customer come back at the cost their invoice took them out at; returns to a supplier leave at the debit note's value. A bill priced differently from its goods receipt, and a debit note for a price difference, change the value without moving any quantity. Stock below zero is costed at the last average, or the purchase price if it never had one. The cost of a transfer and of stock removed by an adjustment is written onto the document's lines when it is approved. Cancelling reverses the exact values first written.
- **FIFO costing, chosen per company.** An admin picks the method under *Admin → Company settings → Stock costing method*: **Weighted average** (the default) or **FIFO (first in, first out)**. Under FIFO each item at each branch keeps its receipts as batches, oldest first; goods going out take the cost of the oldest batches still in stock, so a sale of 6 when 4 came in at ₹80 and 10 at ₹100 costs ₹520. Returns from customers and cancelled issues come back as a new batch at the cost they left at. Stock taken below zero is costed at the current average and the batches start again when it is back above zero. Switching applies from then on: switching to FIFO starts each item's stock at each branch as one batch at its current average cost, switching back drops the batches, and nothing already posted changes. The change is recorded in the audit log. With FIFO on, *Movements* for one item shows the batches now in stock with their cost and date.
- **Stock adjustments** change one branch's stock: opening stock, a physical count, damage, expiry, loss or other. Stock added comes in at the line's rate, which defaults to the purchase price (a line with no value comes in at the average cost); stock removed leaves at the average cost.
- **Stock transfers** move goods from one branch to another. Within a state they are printed as a delivery challan (original for the consignee, duplicate for the transporter, triplicate for the consignor). A branch at either end of a transfer can see it.
- **Transfers to another state** (for example Jharkhand to Bihar) are a supply under GST between two registrations of the company. Both branches need their GSTIN for their state in Administration › Branches; the form says which one is missing. On approval the transfer is numbered in its own tax invoice series (`BRANCH/TI/2627/0001`), and integrated tax is charged on each line's value at purchase price at the item's GST rate. It prints as a tax invoice with both GSTINs, the place of supply and an IGST column. The sending branch owes the IGST (it shows in its state's GSTR-1 as a B2B invoice and in GSTR-3B), and the receiving branch takes it as input tax credit when it receives the goods (in its state's GSTR-3B, in the month of receipt). Its e-way bill is a tax invoice with sub-type supply. Cancelling reverses the tax with the goods.
- **Goods in transit.** An approved transfer takes the goods out of the sending branch on its date, and they are **in transit** until the receiving branch confirms they arrived with **Receive goods** on the transfer (anyone who may make or approve transfers at the receiving branch, its storekeeper included). Receiving asks for the date the goods arrived (not before the transfer date, not in the future) and an optional note, and brings them into its stock on that date at what they cost the sending branch. The transfer list has an **In transit** tab, and the stock screen shows what is on its way below each item's total. Cancelling a transfer in transit puts the goods back at the sending branch only; cancelling one already received takes them out of the receiving branch too. Transfers approved before this step existed count as received on their own date.
- **Lifecycle.** Adjustments and transfers are drafts until approved. Approval gives the next number of the branch's series for the financial year (`BHW/SA/2627/0001`, `BHW/ST/2627/0001`). Stock cannot go below zero unless an admin allows that branch and Type of Business under *Admin → Company settings → Negative stock*, or a user with *Negative stock override* posts anyway. The override is recorded. Sales invoices, counter sales, debit-note returns, and the stock-out side of notes, transfers, adjustments and production follow the same rule. POS, production and stock documents have no Type: they may go below zero only when the branch is mapped and every mapped Type is allowed. An empty mapping stays blocked. A purchase-bill cancel that would take already sold goods below zero is refused; correct it with a debit note. Goods that do go below zero are costed at the last known cost. The stock screens show a below-zero quantity in red. Approved documents can only be cancelled, with a reason; drafts can be deleted.
- **Stock ledger.** *Stock on hand* shows each goods item by branch, as of any date, with its average cost and value at cost, and In stock, Low and Below zero filters. *Movements* lists every movement with its cost per unit and value, and links to the document behind it; choose an item to see the opening balance, ins and outs, closing balance and its value, and a running balance. Both export to CSV.
- **Permissions and safety** work as for sales and purchase: each action is checked at the document's branch, the database limits a branch-only user to that branch's stock and documents, a repeated submit creates one document, and stale edits are refused.

Every change, approval, cancellation, print and export is written to the audit log (filter **Inventory**). Try it as `deepak@spj.local` (inventory manager) and `store@spj.local` (drafts at the Bhiwandi warehouse, cannot approve).

## Finance

Under **Finance** in each company: **Journal entries**, **Chart of accounts**, **Payments and receipts**, **Bank reconciliation** and **Year-end closing**. Under **Reports**: **Financial statements** and **GST returns**. The books are double entry: every entry's debits equal its credits.

- **Chart of accounts.** Each company starts with a standard chart in 15 fixed groups: assets, liabilities, capital, income and expenses, with GST input and output accounts and the accounts the postings below use. Those are marked with a lock: their group is fixed and they cannot be closed. You can add accounts, rename them, change their code and group, and close them. A closed account keeps its history but takes no new journal lines. The list shows each account's debits, credits and balance as of any date, for one branch or all of them, and exports to CSV.
- **Documents post themselves.** Approving a document writes its journal entry in the same database transaction; cancelling it marks the entry cancelled and adds a reversal dated like the original:

  | Document | Debit | Credit |
  |---|---|---|
  | Sales invoice | Trade receivables (the customer), Cost of goods sold | Sales of goods or services, output GST, round off, Stock in hand |
  | Purchase bill | Stock in hand (goods), purchased services and expenses, input GST, round off | Trade payables (the supplier); under reverse charge, GST payable under reverse charge too |
  | Stock adjustment | Stock in hand when stock is added | Opening balances, stock differences or stock losses, by reason (the other way round when stock is removed) |
  | Stock transfer | Goods in transit at the receiving branch, Inter-branch stock transfers at the sending branch | Stock in hand at the sending branch, Inter-branch stock transfers at the receiving branch, and to another state Output IGST at the sending branch |
  | Stock transfer received | Stock in hand at the receiving branch, and from another state Input IGST | Goods in transit at the receiving branch |

  Goods come in at the bill's taxable value and go out at the weighted average cost the stock ledger took them out at, so Stock in hand in the accounts equals the stock screens' value at each branch. Movements written before costing existed were valued when it was installed, by replaying each company's stock ledger in order; journal entries posted before then keep the values they were posted at (the item's purchase price for the cost of sales). Each branch's books balance on their own; the inter-branch account nets to zero over the company. Documents approved before Finance existed were posted when it was installed.
- **Journal vouchers** are for everything else: capital, loans, expenses, depreciation, corrections. A voucher is for one branch, with a narration and 2 to 100 lines, each a debit or a credit. Lines on Trade receivables or Trade payables name the customer or supplier, so each party's balance can be read from the ledger. Stock in hand is not offered: only stock documents move it. Vouchers are drafts until approved; approval gives the next number of the branch's series for the financial year (`HO/JV/2627/0001`), and a voucher dated in the future waits until that day. An approved voucher can only be cancelled, with a reason, which posts its reversal; a draft can be deleted. The entries that documents post open read-only, with a link to the document: to change one, cancel the document.
- **Importing vouchers.** *Import* on the journal list reads a CSV file with one row per line (download the template): rows with the same *Voucher* value make one voucher, whose date, branch code, narration and reference come from its first row. Accounts are named by their code in the chart, and lines on Trade receivables or payables name the customer or supplier by code. Each voucher is checked as the form checks it (debits equal credits, no Stock in hand, the branch right) and every problem is listed by row and column; when the file is correct, the vouchers are saved as drafts to be approved as usual. Nothing is saved unless every voucher is correct.
- **Account ledger.** Open an account to see every posting over a period: opening balance, each entry with its narration, party and branch, a running balance and the closing balance. Receivables and payables can be narrowed to one customer or supplier. Export gives a CSV.
- **Financial statements**, read straight from the ledger, for the company or one branch: the *trial balance* as of a date; *profit and loss* for a period (revenue, cost of sales, gross profit, other income, operating expenses, net profit); and the *balance sheet* as of a date. The balance sheet shows the profit or loss since the last closed year as one line under capital; closed years' profit sits in Reserves and surplus. The profit and loss of any period leaves closing entries out, so a closed year still shows its own figures. Each statement prints and exports to CSV, and every account links to its ledger for the same dates.
- **Permissions and safety** work as for the other modules: each action is checked at the entry's branch, the database limits a branch-only user to that branch's lines, a repeated submit creates one voucher, and stale edits are refused.

Every change, approval, cancellation, print and export is written to the audit log (filter **Finance**). The demo gives SPJ Traders two approved vouchers (the partners' capital paid into the bank, and furniture bought from it) and a draft for the month's rent. Try it as `ravi@spj.local` (accountant: creates and approves vouchers, cannot cancel them) and `priya@spj.local` (company admin).

### Payments and receipts

A **receipt** records money a customer paid; a **payment** records money paid to a supplier. Each is for one branch and one party, through a cash or bank account, by cash, cheque, bank transfer, UPI or card (a cheque needs its number, a transfer or UPI its reference).

- **Settling invoices and bills.** A receipt is allocated to the customer's approved invoices at its branch, a payment to the supplier's approved bills, never for more than is still owed. Anything not allocated stays as an advance on the party's account and can be allocated later. Invoices and bills show what has been paid, what is still owed and a status (unpaid, partly paid, paid), list the receipts or payments that settled them, and link to *Record a receipt* or *Record a payment* with everything filled in. Their lists show what is still owed in total.
- **Posting.** Approval gives the next number of the branch's series for the financial year (`HO/RV/2627/0001` for receipts, `HO/PV/2627/0001` for payments) and posts: a receipt debits the cash or bank account and credits Trade receivables (the customer); a payment debits Trade payables (the supplier) and credits the account. Allocations are checked again under lock when it is approved, so two receipts cannot settle the same rupee.
- **Tax deducted at source.** A payment to a supplier can keep back TDS: choose the kind of payment (contractors 194C, technical services or professional fees 194J, commission 194H, rent of plant or of land and buildings 194I, purchase of goods 194Q, each with its place in section 393(1) of the Income-tax Act, 2025, which applies from 1 April 2026), and the usual rate fills in; it can be changed, for instance to 1% for an individual contractor, 20% for a supplier without a PAN, or a lower-deduction certificate's rate. The tax is worked out on the amount you give (the bills' value before GST; blank means the whole amount) and rounded to the rupee, and can be typed over. The payment's amount still settles the bills in full; on approval it debits Trade payables by the whole amount, credits *TDS payable* with the tax and the bank with the rest, so the bank reconciliation sees the net figure. The voucher prints both. Suppliers have a PAN, taken from the GSTIN for a registered supplier and typed for others.
- **TDS register** (Finance) lists approved payments with tax kept back in a period (the current quarter by default), with the supplier's PAN, section, base, rate and tax, totals by section for the challans, and a warning for suppliers without a PAN. Export gives a CSV to prepare the quarterly return from. It shows the branches whose payments you may read.
- **Lifecycle.** Drafts can be edited or deleted. An approved receipt or payment can be re-allocated (with a version check) or cancelled with a reason, which reverses its entry and puts the invoices and bills back to owing. An invoice or bill that has receipts or payments against it cannot be cancelled until they are cancelled, and the refusal names them. Approved ones print as a receipt or payment voucher.

### Bank reconciliation

For one bank account over every branch, up to a statement date. Tick the lines the bank statement shows and mark them cleared on the day the bank shows them; a line cannot clear before its own date. What is left explains the gap: *balance as per books*, less receipts not yet in the bank, plus payments not yet in the bank, gives what the statement should show. Type the statement's closing balance to see the difference, and save it to keep a record of each reconciliation. The *Cleared* view lists what was cleared and when, and can be marked not cleared again. A cancelled entry and its reversal are hidden unless one of them was cleared. Export gives the statement as CSV. Reconciliation covers the whole account, so it needs the right for the whole company, not only some branches.

**Match a statement** reads the bank's statement as CSV (columns Date, Description, Reference, Withdrawal, Deposit; download the template). A row clears an uncleared receipt or payment only when the Reference column names one full cheque number or UTR, one entry carries that same full reference, the amount and direction match, and the booking date is on or before the statement date and at most 15 days earlier. A slash suffix stays part of the reference. The description is not used as the reference. Amount alone never clears an entry. A row with no reference, or with a reference that is missing, contradictory, repeated or unmatched, stays uncleared for an authorised person to check and select on the bank screen. Each entry matches one row at most. The screen lists every row with its match first; confirming clears the matched entries on their statement dates. Amounts may be written the way banks write them, like 1,18,000.00. It needs the import and edit rights for bank reconciliation across the whole company.

### Year-end closing

Closing a financial year posts one entry per branch, dated its last day (`HO/YE/2526`), that takes every income and expense account to zero and moves the net profit or loss to Reserves and surplus. The screen shows the profit each branch would move first. Years close in order, only once they have ended, and only when no draft invoice, bill, stock document, voucher, receipt or payment is dated in them; the screen links to each kind of draft that is in the way.

Once a year is closed its books are **locked**: nothing dated on or before its last day can be approved or cancelled, whether invoice, bill, stock document, voucher or payment. The latest closed year can be reopened with a reason by someone allowed to (company admins in the demo), which reverses its closing entries and opens its dates again; it can then be closed once more. Closing and reopening need the right for the whole company.

### GST returns

**GSTR-1** and **GSTR-3B** for a month and a state of registration, worked out from the approved sales invoices, POS sales, purchase bills and transfers to or from another state of every branch in that state. The GSTIN shown is the one set on a branch in that state (Administration › Branches), or the company's when it belongs to that state. They are prepared to check and key in on the GST portal, not filed from here.

- **GSTR-1:** B2B invoices by rate (4A); B2C large, inter-state invoices to unregistered buyers above ₹1,00,000 (5); exports (6A); B2C small by place of supply and rate (7); nil-rated supplies (8); the HSN summary, B2B and B2C apart (12); and the invoice numbers issued, cancelled ones counted (13).
- **GSTR-3B:** outward supplies and reverse-charge inward supplies (3.1); inter-state supplies to unregistered persons (3.2); input tax credit, reverse charge and other (4); exempt and nil-rated inward supplies (5); and the payment of tax (6.1). Credit is set off in the order the law sets: integrated tax credit is used up first, against integrated tax and then central and state tax, and central and state tax credit are never used for each other. Reverse-charge tax is always paid in cash.
- Each return exports to CSV, table by table. GSTR-1 also downloads as **JSON for the portal**, the file the GST portal takes under GSTR-1 › Prepare offline › Upload (B2B, B2C large and small, exports, credit notes, nil rated, the HSN summary split B2B and B2C, and documents issued); it needs the state's GSTIN. Approved credit and debit notes are included (GSTR-1 9B, and netted in 3B); amendments are not issued in this system yet, so those tables are empty. Input tax credit is taken in the month a bill is booked, without a check against GSTR-2B, so check it before filing.
- **Credit brought forward.** GSTR-3B starts each month with the input tax credit earlier months left unused, and table 6.1 uses it with the month's own credit. Where a state's returns start here with credit already in the portal's electronic credit ledger, set the **opening credit** (integrated, central and state tax, at the start of a month) on the GSTR-3B screen; later months carry it forward. Without one, it is carried from the first month with documents in the state. It assumes each earlier return was filed as worked out here, so if one was not, set the opening credit again from the ledger. Setting it needs the edit right on GST returns (accountants in the demo) and is in the audit log.

## Reports

Under **Reports**: **Sales reports**, **Purchase reports** and **Inventory reports**, worked out from approved documents only.

- **Sales and purchase reports** total the taxable value, GST and amount for a period, broken down by customer or supplier, item, branch, line of business or month. Approved credit notes (in sales) and debit notes (in purchase) are taken off, on the note's own date, so a note in a later month reduces that month; returns also take off quantity, while price notes change only the value. The reports show how many documents and notes there were and what the notes took off. They export to CSV.
- **Inventory reports:** *Stock movement* gives each item's opening stock, ins, outs and closing stock for a period by branch; *Stock ageing* splits the stock on hand into bands by how long ago it came in (0 to 30 days up to over 180 days). Both export to CSV.
- A user sees only the branches their role covers, as on the document screens.
- **Dashboard:** above the usual welcome cards, the dashboard shows sales this month and last month (before GST, after credit notes) with a six-month bar chart, what customers owe and what is owed to suppliers (with overdue amounts and the most overdue parties), cash and bank balances, items at or below their reorder level at each branch, and drafts waiting for the user's approval. Each block appears only when the user's role can see that data, and follows the branch picked in the top bar.

## HR and payroll

Under **HR**: **Employees**, **Attendance** and **Leave**. Under **Payroll**: **Payroll runs**, **Payslips** and **Payroll rules**.

- **Employees:** each employee belongs to one branch, with designation, department, joining and leaving dates, PAN, UAN, ESI number and the bank account salary goes to. Monthly pay is basic, HRA and a special allowance, whether PF, ESI and professional tax apply, and how TDS is cut: the **new regime**, the **old regime** (with the yearly deductions the employee declared, such as 80C, 80D and HRA exemption) or a **fixed monthly amount**. For someone who joined during the financial year, the salary and TDS of their previous employer that year can be entered. Only users who can see payroll runs see pay, and only those who can edit payroll runs change it; the audit log records that pay changed, never the amounts. The list exports to CSV. **Import** adds employees from a CSV file (download the template): the branch by its code or name, dates as DD-MM-YYYY, pay columns optional and only for those who edit pay. Every row is checked as the form checks it, a code already used is refused, a commit needs one Idempotency-Key so a retry does not add the rows twice, and nothing is saved unless the whole file is correct.
- **Attendance:** mark each day per employee (present, absent, half day, paid leave, unpaid leave, holiday, weekly off), or every unmarked employee as present at once. A day left unmarked counts as present. The month view shows the whole month in a grid with each employee's paid days. Approved leave marks its days by itself, and once a month's payroll is approved at a branch its attendance is locked until the payroll is cancelled. **Import attendance** reads a CSV with one row per employee and day, such as a biometric machine's export (Employee code, Date, Status as P, A, HD, L, UL, H or WO); it is checked as marking on screen is, previewed per employee, and saved only when every row is correct.
- **Leave:** each company starts with Casual leave (12 days a year), Sick leave (12), Earned leave (15) and Loss of pay (unpaid, no limit), and can add or change types. A request counts whole or half days, leaving out days marked as holidays or weekly offs, and is refused when it overlaps another request or goes over what is left for the year (pending requests count). Approving marks attendance; cancelling removes those marks. **Balances** shows each employee's quota, taken, pending and left for the year.
- **Payroll runs:** one run per branch and month. A draft works out every payslip: pay is cut in proportion to the days not worked (absent, half days, unpaid leave, and days before joining or after leaving) out of the days in the month. Other earnings (overtime, bonus) and other deductions (recovering a salary advance) can be added per employee before approving. Approving numbers the run (`BHW/PAY/2627/0001`) and posts one journal entry on the pay date: salaries and wages and employer PF and ESI as expenses, against salaries payable (net pay), PF payable, ESI payable, professional tax payable, TDS payable and salary advances. Pay the salaries and the dues from **Finance** (payments) against those accounts. Cancelling an approved run reverses its entry and unlocks attendance. The bank sheet exports net pay with each employee's account and IFSC. From an approved run, **PF ECR file** gives the ECR 2.0 text file for the EPFO employer portal (UAN, gross, EPF, EPS and EDLI wages, the employee share, 8.33% pension on wages up to ₹15,000, the rest of the employer share and non-contributing days, in whole rupees), and **ESI sheet** gives the monthly contribution sheet for the ESIC portal (IP number, days paid, wages, reason code 2 and the last working day for anyone who left that month). Both name anyone missing a UAN or IP number instead of making a file the portal would refuse; EPS for members over 58 is not handled, as dates of birth are not kept.
- **Payslips:** every employee's payslip for a month, printable, with days, earnings, deductions (professional tax names its state), net pay in words and the employer's contributions. Under a tax regime the payslip also shows the year's income tax estimate behind the month's TDS. Prints are counted.
- **Payroll rules:** the company's PF, ESI and professional tax rates. They start at the usual Indian rates, which an admin can change: PF 12% from the employee and 12% from the employer on basic up to ₹15,000 a month; ESI 0.75% from the employee and 3.25% from the employer when the monthly gross is up to ₹21,000 (rounded up to the rupee). Employer PF is all booked as PF payable; the EPS and EDLI split and admin charges are not worked out.
- **Professional tax by state:** one rule per state, and each employee pays by the rule of the state their branch is in (the state in the branch address, else the company GSTIN). A branch in a state with no rule cuts no professional tax, and the payroll run says so. Built in:

  | State | Slabs go by | Tax |
  |---|---|---|
  | Jharkhand | Yearly salary | Nil up to ₹3,00,000; ₹1,200 a year up to ₹5,00,000; ₹1,800 up to ₹8,00,000; ₹2,100 up to ₹10,00,000; ₹2,500 above |
  | Bihar | Yearly salary | Nil up to ₹3,00,000; ₹1,000 a year up to ₹5,00,000; ₹2,000 up to ₹10,00,000; ₹2,500 above |
  | Maharashtra | Month's earned gross | Nil up to ₹7,500; ₹175 a month up to ₹10,000; ₹200 above, ₹300 in February |

  The yearly salary is the monthly basic, HRA and special allowance times 12. A yearly tax is cut in 12 equal parts rounded to the rupee, with March taking what is left (Jharkhand ₹1,200 is ₹100 a month; Bihar ₹1,000 is ₹83 a month and ₹87 in March), or all in one month if the rule says so (for example Bihar in October, before its 15 November due date). Check the slabs against the state's current notification before the first payroll; rules can be changed or added for any state.
- **TDS on salary:** under the new or old regime, each payroll run estimates the year's salary (paid so far in the financial year by approved runs, this month, the full monthly pay for each month left while employed, and a previous employer's salary in the year of joining), works out the year's tax and cuts what is still to pay (less TDS already cut, here and by a previous employer) in equal parts over this month and the months left. Slabs for 2025-26 and 2026-27 (Budget 2026 kept them):

  | | New regime | Old regime |
  |---|---|---|
  | Standard deduction | ₹75,000 | ₹50,000, plus professional tax and the declared deductions |
  | Slabs | Nil to ₹4 lakh, 5% to 8 lakh, 10% to 12 lakh, 15% to 16 lakh, 20% to 20 lakh, 25% to 24 lakh, 30% above | Nil to ₹2.5 lakh, 5% to 5 lakh, 20% to 10 lakh, 30% above |
  | Rebate (87A) | No tax up to ₹12 lakh taxable, with marginal relief just above | No tax up to ₹5 lakh taxable |

  Surcharge (10% above ₹50 lakh, 15% above ₹1 crore, 25% above ₹2 crore, and 37% above ₹5 crore in the old regime, with marginal relief) and 4% health and education cess are added; taxable income and tax are rounded to ₹10. Earlier years use their own new-regime slabs. Not covered: higher exemption limits for senior citizens, income other than salary, and Form 16 or the 24Q return. A fixed monthly amount is cut as typed, as before; employees who had a fixed TDS keep it. TDS is never more than what the month's pay leaves after PF, ESI, professional tax and other deductions.

Every change, approval, cancellation, print and export is written to the audit log (filters **HR** and **Payroll**). Try it as `hr@spj.local` (HR at the Bhiwandi warehouse, cannot see pay) and `payroll@spj.local` (payroll for all of SPJ Traders).

## Manufacturing

Under **Manufacturing**: **Bills of materials** and **Production orders**. SPJ Engineering has the module turned on, with a demo BOM for a heavy duty steel bracket and a draft production order at the Nashik plant.

- **Bills of materials:** what one batch of a product takes: the product, how many one batch makes, each component with its quantity and a note, and the overhead per batch (labour, power and the like). The screen shows the estimated cost of a batch and of one unit at today's average cost. A BOM that production orders use cannot be deleted; mark it inactive instead.
- **Production orders:** pick a BOM, a branch and the quantity to make; components and overhead are scaled from the BOM, and can be changed to what was really used. The detail shows what the branch holds of each component and flags any shortage. **Complete** is refused when stock is short; otherwise it numbers the order (`NSK/PRD/2627/0001`), takes the components out of stock at their weighted average cost and brings the finished goods in at the cost of the components plus the overhead. It posts one journal entry: Inventory debited with the finished goods, credited with the components used, and the overhead credited to **5030 Production overheads absorbed**. **Cancel** needs a reason and the finished goods still in stock; it puts the stock back and reverses the entry. The job sheet prints with a draft or cancelled watermark, and completed prints are counted.
- **By-products and scrap:** a production order can also list other goods that come out of making it, such as off-cuts or a second grade, each with a quantity and a rate per unit. On completion they come into stock at that value, the value comes off the cost of the finished goods, and the entry debits Inventory with them too. Completion is refused if they are valued at as much as the components and overhead together. Cancelling needs them still in stock, like the finished goods.

Every change, completion, cancellation and print is written to the audit log (filter **Manufacturing**). Try it as `production@spj.local` (Nashik plant only).

## Point of sale

Under **Point of sale**: **POS sales**, **Counter returns** and **Cash sessions**. SPJ Retail has the module turned on, with six everyday goods (`RTL001` to `RTL006`) in stock at the Andheri and Thane stores.

- **Cash sessions:** a cashier opens a session at a store with the cash in the drawer, and bills in it until they close it. One open session per cashier per store. Closing asks for the cash counted; the screen shows the cash expected (opening cash plus cash sales, less cash paid back on counter returns) and the difference. A shortage or excess is posted to **5910 Cash short and excess** against Cash. The cashier closes their own session; a store manager (Approve) can close anyone's.
- **Bill at the counter:** scan or type an item code, or search by name; the price shown includes GST and the stock at the store. Change the quantity, price or discount per line. The total is rounded to the rupee. Pay by **cash, UPI, card or a split**; for cash, enter what the customer handed over and the screen shows the change. Saving numbers the bill (`AND/POS/2627/00001`), takes the goods out of stock at average cost and posts one entry: Cash for the cash part, **1120 Card and UPI receipts to settle** for UPI and card, Sales, CGST and SGST worked back out of the GST-inclusive prices, round off, and cost of goods sold against Inventory. A double click or a retry never saves the bill twice.
- **Business buyers and delivery to another state:** a bill can carry the buyer's GSTIN and name; it then goes to GSTR-1 as a B2B invoice. The place of supply is the store's state for goods taken at the counter, even when the buyer is registered in another state. Choose **Goods delivered to** another state (for example, from a Jharkhand store to Bihar) and the GST on the bill is IGST instead of CGST and SGST, posted to Output IGST.
- **POS sales:** every bill with search, dates, store and status filters, and the paid total. A bill can be cancelled, with a reason, only while its session is open; the goods go back and the entry is reversed. The 80 mm receipt prints with a GST summary by rate, and prints are counted.
- **Counter returns:** on a paid bill, **Take goods back** (store manager, Edit) picks the quantity of each line that came back, a reason, and how the money goes back (cash, UPI, card or a split). The refund is worked out from the bill itself, so returning the whole bill pays back exactly what was paid. It is paid from a cash session open now at the same store, even when the bill's own session is closed; a cash refund cannot be more than the drawer holds. Saving numbers it (`AND/PRT/2627/00001`), brings the goods back into stock at the cost they left at, and posts the reverse of the sale for what came back, including IGST. A bill with returns cannot be cancelled. A return can be cancelled, with a reason, while its session is open. In GSTR-1 a return is a credit note against its bill (CDNR for a business buyer, otherwise netted off B2C small) and is listed in the documents issued.

Counter sales appear in GSTR-1 (B2B, B2C large or small, credit notes and the documents issued) and GSTR-3B. Every open, close, bill, return, cancellation and print is written to the audit log (filter **Point of sale**). Try it as `cashier@spj.local` and `storemanager@spj.local`.

## Server setup

Everything runs with Docker on one Linux server: PostgreSQL, the API, the web app, Caddy for HTTPS, and a daily database backup. The files are in `deploy/`.

**What you need.** A Linux server (Ubuntu 24.04 works; 2 CPU, 4 GB RAM and 40 GB disk is enough to start), a domain or sub-domain such as `erp.yourcompany.in` whose DNS A record points to the server's IP address, and ports 80 and 443 open. Caddy gets and renews the HTTPS certificate by itself.

**1. Install Docker and get the code.**

```bash
curl -fsSL https://get.docker.com | sudo sh
git clone https://github.com/rajansoft1991/SPJ_GROUP_DUET.git
cd SPJ_GROUP_DUET/deploy
```

**2. Settings.** Copy the example and fill it in. Make each secret with `openssl rand -hex 32` (`POSTGRES_PASSWORD`, `JWT_SECRET`, `MFA_ENCRYPTION_KEY`) and set `DOMAIN` without `https://`. Keep a copy of `deploy/.env` somewhere safe and off the server: without `MFA_ENCRYPTION_KEY` nobody can use two-step sign-in after a restore. Never commit it.

```bash
cp .env.example .env
nano .env
```

**3. Build and prepare the database.** The first build takes a few minutes. The API never changes the database when it starts; the release command applies the migrations ([docs/RELEASE.md](docs/RELEASE.md)). Step 4 runs it for you, so for a new server go straight on.

```bash
sudo docker compose build
```

**4. Create the first company and the super admin, then start.** This works only on an empty database. It adds the standard roles, the business types you choose (with their category), one company, the chart of accounts, and a super admin. The group code is required (`-group-code`, exactly 4 characters starting with a letter). The company gets a head office only if you answer yes (`-head-office yes`) and give its code (`-head-office-code`, exactly 4 letters or digits); by default it has no head office, no location and no branch, and you add its first branch from the admin screens as an ordinary branch (a head office can be chosen later with *Make head office*). It prints a one-time password, which has to be changed at first sign-in. More companies, branches, users and roles are added from the admin screens.

```bash
sudo docker compose run --rm api -setup \
  -group-code SPJG -company-code SPJT -legal-name "SPJ Traders Private Limited" -short-name "SPJ Traders" \
  -state Jharkhand -gstin 20ABCDE1234F1ZE -types WHOLESALE -head-office no \
  -admin-email you@yourcompany.in -admin-name "Your Name"
sudo docker compose up -d
sudo docker compose ps          # every service should say Up; api and web say (healthy)
```

`-state` is the company's GST state (Jharkhand, Bihar or any other); `-gstin` is optional and has to match the state. `-head-office` is `no` (the default when it is left out without a terminal) or `yes`; only `yes` makes a head office, named "Head office, <city>" at `-city`, with the 4-character code given in `-head-office-code` (there is no default code). A city, an address or a head office code alone never makes one, and `-head-office-code` without `-head-office yes` is refused. To make one at setup: `-head-office yes -head-office-code HORN -city Ranchi`. `-types` takes one or more of ENGINEERING, FABRICATION, FOOD_PROCESSING, RETAIL, WHOLESALE, EXPORT, IMPORT, CONSULTING and TRANSPORT, comma-separated, the first being primary. `-group-code` has no default and setup stops without it; `-group-name` defaults to SPJ GROUP (Santan Parwati). Codes are made upper case but never shortened, padded or made up. Run in a terminal without these flags, the setup asks for each answer instead.

**Backups.** The `backup` service writes `deploy/backups/spj-YYYY-MM-DD_HHMM.dump` every day at `BACKUP_TIME` (India time, default 02:30) and keeps `BACKUP_KEEP_DAYS` days (default 14). If another backup runs in the same minute, it receives a unique suffix before `.dump`. Use the actual filename for restore. The backup directory must support hard links. Copy that folder to another machine or cloud storage regularly, because a backup on the same server is lost with the server. The *Database Backup* screen shows these daily backups too, so a super admin can download or restore one from the browser.

```bash
sudo docker compose exec backup /bin/sh /backup.sh now      # a backup straight away
sudo ./restore.sh backups/spj-2026-12-13_0230.dump          # put a backup back (asks you to type RESTORE; keeps the old database as spj_before_restore_<time>)
```

**Updating to a new version.** This needs a short maintenance window: take a backup, pull and build, stop the API and the web app, run the release command (it takes its own safety backup, applies migrations and historical updates, and can be run again safely), then start. The release refuses to run while the API is still serving. Migrations are applied one at a time and each stays applied, so a release that stops part-way leaves the database partly upgraded: keep the API stopped, then run the release again after fixing the cause, or go back to the earlier version with `deploy/rollback.sh` and the safety backup, never with the earlier version's own restore.sh ([docs/RELEASE.md](docs/RELEASE.md#rollback)).

```bash
sudo docker compose exec backup /bin/sh /backup.sh now
git pull
sudo docker compose build
sudo docker compose stop api web
sudo docker compose run --rm api -release
sudo docker compose up -d
```

**Useful commands.** `sudo docker compose logs -f api` shows the API log; `sudo docker compose restart api` restarts it; `sudo docker compose down` stops everything without deleting data (the database lives in a Docker volume).

## Layout of the code

```
backend/
  cmd/api/                 entry point: config, migrations, seed, routes
  internal/auth/           sessions, cookies, password flows, policy, two-step sign-in
  internal/authz/          permission engine (6 grant levels, cache, middleware)
  internal/admin/          admin API: users, grants, exceptions, roles, branches, company, audit
  internal/tax/            GST states and rates, money arithmetic in paise, financial years (shared by sales and purchase)
  internal/sales/          sales API: invoices, customers, CSV export
  internal/purchase/       purchase API: bills, suppliers, CSV export
  internal/orders/         quotations, sales orders and purchase orders, and turning them into the next document
  internal/reports/        sales, purchase and inventory reports
  internal/stock/          writes the stock ledger when documents are approved or cancelled
  internal/inventory/      inventory API: items, stock on hand, ledger, adjustments, transfers, CSV export
  internal/ledger/         the chart of accounts, the journal entries documents and payments post, year-end closing and the period lock
  internal/hr/             HR and payroll API: employees, attendance, leave, payroll rules, runs and payslips; calc.go works out a payslip
  internal/manufacturing/  manufacturing API: bills of materials and production orders
  internal/pos/            point-of-sale API: cash sessions, counter sales and returns
  internal/einvoice/       e-invoicing and e-way bills: the portals' JSON and checks, IRN, e-way bill validity, sandbox and GSP providers, settings and their APIs
  internal/finance/        finance API: accounts, account ledger, journal vouchers, payments and receipts, bank reconciliation, year-end closing, financial statements, GST returns, CSV export
  internal/db/migrations/  schema: identity, organisation, access, catalogue, sales, purchase, inventory, finance, orders, HR and payroll, manufacturing, point of sale, e-invoicing (with row-level security)
  internal/seed/           setup.go creates the first company and super admin on a new server; demo group, companies, roles, users (including HR, payroll and production managers, a cashier and a store manager), customers, suppliers, items, opening stock and journal vouchers
frontend/src/
  app/                     routes: (auth) pages, select-company, c/[companyId]/…
  components/shell/        sidebar, horizontal menu, top bar, switchers, customizer, palette
  components/views/        dashboard, module page frame, account
  components/admin/        the administration screens
  components/documents/    what the document modules share: page frame, status badge, pager, search box
  components/sales/        invoice list, form, detail and print; customers
  components/purchase/     bill list, form, detail and print; suppliers
  components/orders/       one list, form, detail and print for quotations, sales orders and purchase orders
  components/reports/      sales, purchase and inventory reports
  components/inventory/    items; stock on hand and movements; adjustment and transfer list, form, detail and print
  components/hr/           employees, attendance (day and month), leave requests, balances and types
  components/payroll/      payroll runs, run detail, payslips and the printable payslip, payroll rules
  components/manufacturing/ bills of materials; production order list, form, detail and print
  components/pos/          cash sessions, the billing screen, counter sales and returns, the 80 mm receipt
  components/finance/      chart of accounts, account ledger, journals, payments and receipts, bank reconciliation, year-end closing, financial statements, GST returns
  lib/                     API client, session, permissions, menu, preferences; documents.ts (money, states, data hooks), sales.ts, purchase.ts, orders.ts, inventory.ts, finance.ts, reports.ts, hr.ts, manufacturing.ts, pos.ts
scripts/dev-db.ps1         local PostgreSQL cluster
deploy/                    server setup: docker-compose.yml, Caddyfile (HTTPS), backup.sh, restore.sh and rollback.sh (+ restore-db.sh), .env.example
```

Sales invoices, quotations, sales orders, customers, purchase orders, purchase bills, suppliers, the four inventory screens, the sales, purchase and inventory reports, journal entries, the chart of accounts, payments and receipts, bank reconciliation, year-end closing, the financial statements, GST returns, the HR and payroll screens, the manufacturing screens and the point-of-sale screens have their real screens.
# SPJ_GROUP_DUET
