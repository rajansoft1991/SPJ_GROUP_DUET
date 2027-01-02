# Duet and Common: one plug-in registry, and the Common dependency register

Duet, 30 Dec 2026, on Codex's assignment ("Common Compatibility, Petroleum and H&T Validation,
Warehouse CNF Preparation"). Demo branches only; nothing here goes to `main`. Rajan alone merges.
F28 stays PENDING and F95 HOLD.

## 1. Where the branches stand

| Branch | Draft PR | Base | Contents |
| --- | --- | --- | --- |
| `duet-d3` | #126 | `demo` | Petroleum: Fixed Pump with its bowser (filled from the pump, delivered at site) |
| `duet-handling` | #133 | `duet-d3` | H&T (Handling & Transporting) |
| `duet-cnf` | new draft | `duet-d3` | Warehouse (CNF) |

All three now carry `main` 5fe469e6 (merged into `duet-d3`, then `duet-d3` into each business branch;
no history rewritten). H&T and Warehouse sit on `duet-d3` only because the plug-in registry's
business-module part (below) is there; neither uses a Petroleum table, route or screen. Moving Pump
(Fuel On Call as its own business) is on hold (Rajan, 30 Dec).

## 2. The registry: Common's 00112 kept, Duet's 00108 replaced by 00113

Common #131 made `00112_plugin_registry.sql`: `plugin_installs` (code, kind common/business, version,
installed/removed), company switches through `company_modules` and the `company_enabled_modules` view,
the super admin's install and remove (Admin > Business Modules). Duet's `00108_plugin_registry.sql`
made a different `plugin_installs` for modules that bring their own schema.

What the merged build does:

- **00112 unchanged.** Never edited or renumbered.
- **00108 leaves the build.** Main left that number free, so nothing of Common's sits there.
- **New `00113_plugin_registry_business.sql`** adds to Common's table what a business module with its
  own migrations needs: status `install_requested` (Install asks; the release step applies the
  module's schema with the owner's rights, then marks it installed), `requested_by`, `requested_at`,
  `removed_by`, `backup_ref`, `backup_check_id`; and the tables `plugin_backup_checks` (backup verified
  before a remove), `plugin_branches` (branch switch inside a company, with RLS) and
  `migration_history_archive`. It refuses to run over these tables when they are not an adopted Duet
  registry (drift stops with SQLSTATE 42P07, as the readiness contract wants).
- **Go:** `internal/plugin/plugin.go` is Common's (Install, Remove, Installed, LockRegistry,
  RequireInstalled); Duet's module part is `plugin_modules.go` (RegisterModule also registers the
  Common spec; Gate uses Common's Installed). Install of a module with its own schema asks the release
  step for it; a compatible reinstall is installed at once; a schema newer than the build is refused.
  Remove of such a module answers "backup": it goes through its Business Modules page, which checks the
  backup first. `SnapshotForTest` lets a test reset the registry without unregistering compiled modules.
- **Company switch** (`admin/company.go`): registry lock, then "not installed" refused, then Duet's
  branch and state locks.

### Earlier Duet demo databases

A database made by an earlier Duet build holds its registry at 00104 (e828fd6), 00105 (622c4d1) or 00108
(713471c, PR #126 before this merge). The release step (`plugin.PlanLegacyDemo` / `AdoptLegacyDemo`), in
one transaction before goose: checks the record is a known Duet registry by file name and SHA-256,
archives it in `migration_history_archive`, removes it from `goose_db_version` and
`migration_checksums`, renames the old `plugin_installs` to `plugin_installs_duet_legacy` (and its key),
and writes one audit row. Then 00112 makes Common's table, and 00113 carries the old rows over as
business modules and keeps the old table as history (no app rights). An unknown checksum stops the
release before the safety backup, with nothing changed.

### Evidence (local, PostgreSQL 16, synthetic data)

| Check | Result |
| --- | --- |
| Fresh install to 113 | pass |
| `TestDuetDemoUpgrade` from 00104, 00105, 00108 (00108 also made by the real 713471c build with its demo seed): every migration recorded under its own name and checksum, old record archived once, one audit row, no row lost in pump, journal, stock or registry tables, business rows carried over, second release changes nothing | pass |
| Unknown registry checksum: refused, nothing changed, no backup written | pass |
| `TestDuetCleanInstallThenModule`: clean install has no module tables; a requested module is applied by the next release | pass |
| Readiness: down step gives the preceding schema; drift refused with the database's error; restore and lost-database cases | pass |
| Full release suite (interrupted and failed releases, rollback and restore scripts) | pass |
| `internal/db` (baseline, migration guard, GEO-01 order), plugin, admin, moduleadmin, dbroles, backup, demo units | pass |
| `cmd/api` (all, incl. Petroleum install, ON/OFF, remove with backup, reinstall; TestFoundationContract) | pass |
| archcheck, route inventory, module diagram | pass |
| Frontend: vitest 705 (Common build), tsc, eslint | pass |

### For Cursor

- **C-REG-2:** please keep 00113 for this file, or tell Duet the number to use; it only adds to 00112.
- **C-REG-3:** when Common needs install-requested or branch switches itself, take 00113's columns and
  tables as they are, so demo databases need no second move.
- **C-TEST-1:** `TestFoundationContract` (Common's test) reached the sign-in limit by address only if the
  test's earlier sign-ins fell in the same minute; on a slow or reused test database the per-email limit
  answered first and the test failed ("rate limit"). Commit 70d0e96e spends the address limit on purpose
  with new unknown emails before the check. Test-only; please take it on `main`.

## 3. Common dependency register (30 Dec 2026, against `main` 5fe469e6)

Implemented = in Common on main. Verified = a Duet module uses it and a test proves it. Pending = Common
has no such feature yet; the module records a stand-in and does not copy Common's work. Blocked = cannot
be done until Common gives it.

| Id | Need | Who needs it | Status | Evidence / stand-in in the demo |
| --- | --- | --- | --- | --- |
| C-HOLD-1 | Party credit hold (Rajan D4: manual block, credit limit, bill overdue over 60 days, one-bill override with reason) | Petroleum orders and credit slips; H&T vendor bills | **Pending** (main has item, company and branch billing holds, 00087: implemented; no party credit limit or overdue hold) | Synthetic hook `pump.SetPartyHold`, test only |
| C-PAY-1 | Payroll recovery: payroll reads what each employee owes under Salary advances | Petroleum salesman shortages | **Pending** | Shortages list per employee, posted to Salary advances; deduction typed by hand in payroll |
| C-POST-1 / C-SRC-1 | Journal source registry instead of the `journal_entries` source CHECK | Petroleum, H&T claims | **Pending** (Go `ledger.RegisterSource` labels sources; the database CHECK is still a list each module widens) | Module migration adds its source to the CHECK; a Common migration that rewrites it could drop them |
| C-CLAIM-1 | Party-wise claim postings: a plug-in journal line naming a party | H&T transit claims (vendor claim, transporter recovery) | **Pending** (`ledger.JournalLine` has no party) | Posts to Expenses payable / Advances with the party in the narration |
| C-NOTE-1 | Debit and credit note set-off against bills | H&T claim recovery; Warehouse fee corrections | **Pending** (`payment_allocations` take sales invoices and purchase bills only) | Notes made in Common, not set off |
| C-EXP-1 | Expense ledger mapping per item (labour, truck hire, demurrage, wharfage) | H&T bills; Petroleum expenses | **Pending** | Purchase bill lines post to one Purchase expenses account |
| C-RCM-1 | GST reverse charge on sales invoices (transport billed under RCM) | H&T transport bills | **Pending** for sales (purchase bills and notes have `reverse_charge`: implemented) | RCM transport bill at GST 0 with a note |
| C-TDS-1 | TDS on receipts (tax the customer deducts, 194C) | H&T vendor receipts; Warehouse fee receipts | **Pending** (TDS on payments made, 00027: implemented) | Not recorded on the receipt |
| C-PAY-2 | Payment allocations against bills | H&T weekly gang settlement | **Verified** (Common payment with allocations; `TestHandlingFlows`) | none needed |
| C-REV-1 | Cancel a module's posted receipt and invoice inside the module's transaction on a given date | Petroleum shift take-back | **Pending** | Duet adapter repeats Common's own cancel steps |
| C-HOLD-2 | Shared voucher cancellation safeguard: Common refuses to cancel a Common voucher a module depends on, naming the module screen | H&T purchase bills; Petroleum vouchers | **Pending** (demo hook `modguard.PurchaseBill` called first in Purchase cancel) | Demo hook only |
| C-INV-1 | Shared plug-in invoice helper (insert, number, post) | H&T and Warehouse fee bills | **Pending** | Each module repeats the helper |
| C-NUM-3 | Voucher types for the 16-character number: Warehouse WR, GP, LC, PK, WA; H&T and Petroleum codes | All three | **Pending** | Demo numbers `<branch>/<code>/<FY>/<n>` |
| C-REG-1 | Plug-in registry number and old-demo adoption | All | **Implemented and verified** by section 2 (needs Cursor's nod on 00113, C-REG-2) | |

Nothing in a business module copies one of these; each waits for Common and keeps its stand-in labelled.
