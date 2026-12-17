# SPJ_GROUP_DUET regression matrix (B02, F07)

Every merged pull request #1–#37, #39 and #40 (39 PRs; #38 is an Issue) mapped to the behaviour it has
today, the automated check that covers it, the expected outcome, and the results on the pre-B02
baseline and on the B02 candidate. Old PRs are not reopened and old releases are not rerun one by one:
each behaviour is tested on today's code, and where a later approved change replaced it, the
replacement is tested instead.

## How the results are produced

- **Suite:** `backend/internal/regression` (black-box: it starts a built API binary on a throwaway
  PostgreSQL database, signs in as the demo users and calls the HTTP API; synthetic data only).
- **Runner:** `scripts/regression/run.sh` builds one test binary from the candidate and runs it
  several times: baseline-clean and baseline-upgrade (PR #40 merge `b0bbb38`, upgraded from PR #39 `b1378c6`),
  candidate-clean, candidate-upgrade (from `b0bbb38`) and candidate-upgrade-older (from PR #27
  `41ac3c5`, the first release with its own database). From F10 it also runs candidate-roles-clean
  and candidate-roles-upgrade: the candidate served by a runtime login that reads and writes rows
  only, released by a separate owner and backed up by a maintenance login
  ([DATABASE_ROLES.md](DATABASE_ROLES.md)), so seven runs in all. Each run creates and drops its own `*_test`
  database; `internal/testdb` refuses any target whose name lacks `test` as a separate word, or whose
  URL does not itself name a local server (no empty host, no remote `hostaddr` or `PGHOSTADDR`, no service).
- **Classification:** `scripts/regression/summarize.py` sorts every test into PASS, FAIL, N/A (reason
  starts `N/A:`) or SKIPPED (any other skip). By default (CI) all seven runs are required; a subset only
  with an explicit `--runs`. In baseline and candidate runs alike, a missing run file, a run that did not
  finish, a test from `scripts/regression/required-tests.txt` that did not report, a FAIL or SKIPPED test
  or subtest, or an N/A anywhere but `TestUpgradeKeepsPreviousReleaseData` on a clean-install run fails CI
  job "Regression (F07)" and blocks promotion. `scripts/regression/summarize_test.py` checks these rules
  on synthetic input first.
- **Other automated checks referred to below:** Backend CI unit and database tests (`go test ./...`,
  the head office, master, preflight, key rotation and demo-unit steps), and Frontend CI `npm test`
  (Vitest).
- **Results recorded here:** CI run [49919094913](https://github.com/rajansoft1991/SPJ_GROUP_DUET/actions/runs/49919094913)
  on PostgreSQL 17.12, Go 1.27.4 ([summary](evidence/b02/regression-ci-49919094913.md)). "PASS ×2"
  means clean and upgrade runs both passed; the candidate column covers its three runs. The final
  candidate rerun is recorded in [B02 handoff](handoffs/B02.md) and the PR. Run
  [49920141811](https://github.com/rajansoft1991/SPJ_GROUP_DUET/actions/runs/49920141811) on the matrix
  commit gave the same counts ([summary](evidence/b02/regression-ci-49920141811.md)).

## B03: separate comparison against PR #41 merged main

The seven historical runs and their baselines above are unchanged. B03 adds a second, separate set in
the same CI job (step "Comparison against PR #41 merged main, clean and upgrade (B03)"), with its own
results folder:

| Run | API | Database |
|---|---|---|
| main41-clean | PR #41 merged main `0fd5b14` | empty |
| main41-upgrade | `0fd5b14` | seeded by the pre-B02 baseline `b0bbb38` |
| candidate-clean | the candidate | empty |
| candidate-upgrade-main41 | the candidate | seeded by `0fd5b14` (released first, since F09 builds migrate only in their release step) |

`summarize.py --main41` requires all four and lists every test whose result differs between
main41-clean and candidate-clean, or main41-upgrade and candidate-upgrade-main41; any difference blocks
promotion, as do the usual rules. Local result on PostgreSQL 16 (candidate `59f1e07` plus this change):
main41-clean 31 PASS + 1 N/A, main41-upgrade 32 PASS, candidate-clean 31 PASS + 1 N/A,
candidate-upgrade-main41 32 PASS, no differences, no blockers. The CI result is in the B03 handoff.

## B04: separate comparison against PR #42 merged main (pre-B04)

B04 adds a third separate set, after the PR #41 set, in the same CI job (step "Comparison against PR #42
merged main, clean and upgrade (B04)"), with its own results folder and artifact
`main42-comparison-results`:

| Run | API | Database |
|---|---|---|
| main42-clean | PR #42 merged main `7a8b44a` (pre-B04) | empty |
| main42-upgrade | `7a8b44a` | seeded by the pre-B02 baseline `b0bbb38` |
| candidate-clean | the candidate | empty |
| candidate-upgrade-main42 | the candidate | seeded by `7a8b44a` (released first) |

`summarize.py --main42` follows the same rules as `--main41`. CI run
[50108498959](https://github.com/rajansoft1991/SPJ_GROUP_DUET/actions/runs/50108498959) on `627aec6`:
main42-clean 31 PASS + 1 N/A, main42-upgrade 32 PASS, candidate-clean 31 PASS + 1 N/A,
candidate-upgrade-main42 32 PASS, no differences, no blockers. The same run gives the seven runs
(31 + 1 N/A clean, 32 upgrade) and the PR #41 set unchanged. CI run
[50110838110](https://github.com/rajansoft1991/SPJ_GROUP_DUET/actions/runs/50110838110) on `63a7b79`
(all of B04) gives the same counts for all three sets, no differences, no blockers. CODE-LOCK-01 adds observation D3 and a
second POS-NUMBER line (new three- and five-letter branch codes are refused); see the B04 handoff.
Correction Round 1: CI run
[50128613831](https://github.com/rajansoft1991/SPJ_GROUP_DUET/actions/runs/50128613831) on `61c3039` gives the
same counts for all three sets, no differences, no blockers. `TestPR12_SandboxEInvoiceAndEWayBill` now asserts
the known D3 refusal (422 `validation` on the 17-character transfer number) and fails if it stops or changes;
`TestD3TransferNumbers` keeps the legacy three-character path and the rollover case (`docs/D3_TRANSFER_NUMBER_DECISION.md`).

## Counts (CI run 49919094913)

| Run | PASS | FAIL | SKIPPED | N/A |
|---|---|---|---|---|
| baseline-clean | 31 | 0 | 0 | 1 |
| baseline-upgrade | 32 | 0 | 0 | 0 |
| candidate-clean | 31 | 0 | 0 | 1 |
| candidate-upgrade | 32 | 0 | 0 | 0 |
| candidate-upgrade-older | 32 | 0 | 0 | 0 |

The one N/A is `TestUpgradeKeepsPreviousReleaseData`, which only applies to a database made by an
earlier release. No result changed from baseline to candidate.

By PR: 37 of 39 PRs are covered by an automated check that passed on both the baseline and the
candidate; #22 is covered except for its Docker and HTTPS files (N/A, see the row); #31, #36, #37 and #39
are covered by document checks. No PR is FAIL. Gaps and observations are listed under each row and in
[Known defects and observations](#known-defects-and-observations).

## Matrix

| PR | What it changed | Behaviour today (or approved replacement) | Check | Expected | Baseline | Candidate | Gaps and notes |
|---|---|---|---|---|---|---|---|
| #1 | Initial application | Health, sign-in, sessions and the core API | `TestPR01_HealthSignInSessionsAndCoreAPI`; Backend unit tests | Health ok; `/me` refused before sign-in; wrong password refused; refresh and sign-out work | PASS ×2 | PASS ×3 | No CI record exists for #1 itself; nothing is claimed for it, only today's behaviour |
| #2 | Sales, purchase and inventory reports | Report totals follow approved documents only | `TestPR02_ReportTotalsFollowApprovedDocuments` | Approved bill and invoice move the purchase, sales and stock reports by their exact totals; trial balance stays balanced | PASS ×2 | PASS ×3 | No CI record for #2 itself |
| #3 | Orders, credit and debit notes, goods receipts, dashboard, group setup | Same | `TestPR03_OrdersReceiptsNotesAndDashboard`; group setup through `TestPR07`, `TestPR22` | Order converts to an invoice once (second conversion 409); notes and goods receipt post; dashboard shows sales, receivables and payables | PASS ×2 | PASS ×3 | |
| #4 | Two PDF documents added to `docs/` | Kept as history; the approved rules are `docs/ARCHITECTURE.md` and the Foundation Guide | `TestPR04_HistoricalPDFsAreNotCurrentRules`; `TestDocs_CurrentDocumentsExistAndLinksResolve` | No current document links to or cites the PDFs as rules | PASS ×2 | PASS ×3 | No CI record for #4. The PDFs remain in `docs/` and their file names use an older name for the project; whether to move or remove them is the owner's decision and outside B02 |
| #5 | Weighted average cost | Same, for companies on weighted average | `TestPR05_WeightedAverageCost` | Issue cost is the running weighted average | PASS ×2 | PASS ×3 | |
| #6 | Reorder levels by branch; notes off sales and purchase reports | Same | `TestPR06_BranchReorderLevels`; `TestPR02` | Branch level overrides the item level in the reorder report | PASS ×2 | PASS ×3 | |
| #7 | Six-level group tree; manage any company's locations | Six locked levels; group-level nodes; locations still group-shared in code (G7 target, per-company locations, is not built yet) | `TestPR07_SixLevelTreeAndGroupLevels`; `TestPR29`; Frontend `navigation`, `masters` | Category, sub-category and type nodes; a type under a category refused; a type in use cannot be deleted; delete goes to the group recycle bin and restores; company admin refused | PASS ×2 | PASS ×3 | |
| #8 | HR and payroll | Same | `TestPR08_HRAttendanceLeavePayroll` | Employee with date of birth; attendance; leave approved; payroll run approved with payslips | PASS ×2 | PASS ×3 | Individual post-merge CI was cancelled; covered now |
| #9 | Manufacturing: bills of materials and production | Same | `TestPR09_BOMProductionAndByProducts` | Completion without stock refused with no movement; completion consumes inputs, adds output and by-product at the right value; second completion refused | PASS ×2 | PASS ×3 | Individual post-merge CI was cancelled; covered now |
| #10 | Point of sale | Same | `TestPR10_CounterSaleReturnAndIGST` | Session, counter sale with a UUID idempotency key (repeat does not double), stock moves | PASS ×2 | PASS ×3 | |
| #11 | FIFO costing per company | Same | `TestPR11_FIFOCost` | Issue cost follows the oldest layers | PASS ×2 | PASS ×3 | |
| #12 | E-invoicing in sandbox mode | Same (sandbox only, no external service) | `TestPR12_SandboxEInvoiceAndEWayBill` | Draft refused; IRN of 64 characters, unchanged on repeat; cancel with reason and remark | PASS ×2 | PASS ×3 | |
| #13 | E-way bills for invoices and stock transfers | Same | `TestPR12_SandboxEInvoiceAndEWayBill` | Invoice and inter-state transfer each get a 12-digit e-way bill number; a bad vehicle number refused | PASS ×2 | PASS ×3 | Transfer part added at `7527595`; its first CI result is in the next run. Observation TRANSFER-NUMBER below |
| #14 | Two-step sign-in with an authenticator app | Optional per user; normal sign-in is the default since #23 | `TestPR14_OptionalMFA` | Enable with a TOTP code; sign-in asks for the code; replayed code refused; recovery code disables | PASS ×2 | PASS ×3 | |
| #15 | State professional tax; TDS from income-tax slabs | PT by branch state (Jharkhand and Bihar); TDS by regime | `TestPR08` (PT 100 Jharkhand, about 83.33 Bihar; slab TDS); Backend `internal/hr` unit tests | PT per state slab; TDS above the rebate, none inside it | PASS ×2 | PASS ×3 | Individual post-merge CI was cancelled. Slab TDS assertion added at `7527595` |
| #16 | Invoice PDF, email, CSV invoice import | Same; email only through a fake SMTP server in tests | `TestPR16_InvoicePDFEmailAndImport` | PDF starts `%PDF`; email reaches the fake server with the PDF; import creates the invoice | PASS ×2 | PASS ×3 | Individual post-merge CI was cancelled; covered now |
| #17 | Import bills, customers and suppliers | Same | `TestPR17_ImportCustomersSuppliersBills` | Preview, then commit creates the records | PASS ×2 | PASS ×3 | |
| #18 | Goods in transit, item import, inter-state transfers with IGST | Same | `TestPR18_TransfersInTransitItemImportIGST` | Dispatch moves stock to transit, receipt to the branch; item import; IGST on an inter-state transfer | PASS ×2 | PASS ×3 | Stacked PR: its merge commit `f6fbfe5` is not in main, but every content commit reached main through #17 (`d1caade`) |
| #19 | GST credit carried forward, GSTR-1 JSON, bank statement import, TDS on supplier payments, journal import | Same | `TestPR19_FinanceJournalsBankTDSAndGST` | Balanced journal posts, unbalanced refused; journal import; receipt clears the invoice; bank import; TDS and GSTR-1 reports | PASS ×2 | PASS ×3 | Stacked PR: merge commit `7ff89f4` not in main; content in main through #17 |
| #20 | POS returns and IGST; HR imports with PF and ESI files; production by-products | Same | `TestPR10`, `TestPR08`, `TestPR09` | Return restores stock, over-return refused; IGST on an inter-state counter sale; ECR and ESI files; missing UAN and no ESI member refused with their codes; employee import; by-product valued | PASS ×2 | PASS ×3 | Individual post-merge CI was cancelled; covered now |
| #21 | Admin two-step sign-in, approval limits, cost visibility, own records only | Same | `TestPR21_ScopeApprovalLimitsOwnRecordsAndCost`; `TestPR14` | Out-of-scope create 403; other company hidden; over-limit approval refused with no posting; executive cannot approve; own-records list; cost hidden when denied | PASS ×2 | PASS ×3 | |
| #22 | Docker, HTTPS, daily backup, first-company setup | First-company setup and backups tested; production Docker and HTTPS unchanged | `TestPR22_SetupFirstCompanyOnEmptyDatabase`; `TestPR28` | Setup only on an empty database, once; backup files made | PASS ×2 | PASS ×3 | Docker and HTTPS: N/A, B02 does not deploy or change production Docker configuration. Daily schedule and recovery belong to F08 |
| #23 | Date of birth, B2B counter sale e-invoice, normal sign-in, India GST rates, clean start, app name | Same | `TestPR08` (birth date), `TestPR23_CounterSaleEInvoice`, `TestPR23_IndiaGSTRates`, `TestPR01`, `TestPR22` | Birth date saved; counter sale to a registered buyer e-invoiced; only India GST rates; normal sign-in | PASS ×2 | PASS ×3 | App title text is not asserted by a test. Observation POS-NUMBER below |
| #24 | One branch for several companies | Location made at group level and mapped to companies (G7 per-company target not built yet) | `TestPR29_CompanyWithoutHeadOfficeThenExplicitMapping` | Mapping a location creates a non-head-office branch in the company | PASS ×2 | PASS ×3 | |
| #25 | Business types per branch | Branch mapping; enforced in enforce scope mode (G2) | `TestPR32_ScopeModesBranchMappingAndTypeGrants` | Compatibility mode allows an unmapped branch; enforce refuses it (422 `branch_not_ready`) with no row, allows after mapping | PASS ×2 | PASS ×3 | |
| #26 | Group Business menu, a list and form per level | Same, under the Business / Modules switch (#34) | `TestPR07`; Frontend `navigation`, `menu-switch`, `masters` | Each level listed and editable; menu switch keeps both views | PASS ×2 | PASS ×3 | |
| #27 | Local database named `spj_group_duet` | Same; tests can never use that name | `TestPR27_OwnDatabaseName`; candidate-upgrade-older run from `41ac3c5` | Default name; `internal/testdb` refuses it; data made by `41ac3c5` survives the upgrade | PASS ×2 | PASS ×3 | |
| #28 | Backup screen: make, download, upload, restore | Same; super admin only | `TestPR28_BackupCreateListDownloadDelete` | Company admin refused; backup is a `PGDMP` file; restore without `RESTORE` refused; path traversal not served | PASS ×2 | PASS ×3 | Full restore and point-in-time recovery are F08 |
| #29 | Company without a head office; map a branch later | Same (ORG-01 rule) | `TestPR29` | A company starts with no branch; a mapped or added branch is never head office automatically | PASS ×2 | PASS ×3 | Individual post-merge CI was cancelled; covered now |
| #30 | Recycle bin: no hard deletes | Same | `TestPR30_RecycleBinNoHardDeletes` | Deleted draft leaves lists, appears in the bin, restores as a draft with no posting; storekeeper refused | PASS ×2 | PASS ×3 | |
| #31 | Architecture and G1–G7 decisions (documents) | `docs/ARCHITECTURE.md`, `CLAUDE.md`, `README.md` | `TestDocs_CurrentDocumentsExistAndLinksResolve` | Files exist, name SPJ_GROUP_DUET, every relative link resolves | PASS ×2 | PASS ×3 | |
| #32 | Operational views 04, 05 and 07 | Same; compatibility and enforce scope modes | `TestPR32`; `docs/OPERATIONAL_VIEWS.md` in the document check | Type-grant-only user refused in enforce mode (403 `access_review`), allowed in compatibility mode | PASS ×2 | PASS ×3 | |
| #33 | Optional head office, explicit classification | Same | `TestPR33_ExplicitHeadOfficeSafeguards`; Backend head office database tests; Frontend `head-office`, `branch-dialog`, `branch-pending` | Non-admin refused; second head office without replace refused (409) and count stays 1; replace and demote audited | PASS ×2 | PASS ×3 | Observation #33 (Hindi reason) reproduced, below |
| #34 | Business / Modules switch, navigation inventory, master register | Same | `TestPR34_MasterRegister`; Frontend `menu-switch`, `nav-active`, `app-shell`, `context-selector`; document check | Register listed for admins, refused for a cashier; menu switch and context switching work | PASS ×2 | PASS ×3 | |
| #35 | Units of measure master | Same | `TestPR35_UnitsWithHistoryAndConcurrentSaves`; Backend master database tests; Frontend `masters` | Four parallel creates make one row; concurrent edit gives one 409; history kept; save without version refused. The actual Units form with a held-back answer: repeated Enter sends a second and third save and the name stays editable (D4) | PASS ×2 | PASS ×3 | Server side not reproduced; form side reproduced as pre-existing D4, below |
| #36 | Multi-agent collaboration and continuity (documents) | `docs/CONTINUITY.md`, `docs/HANDOFF.md` | Document check | Files exist, links resolve | PASS ×2 | PASS ×3 | |
| #37 | Foundation Guide in six batches (documents) | `docs/FOUNDATION_GUIDE.md` | Document check | Files exist, links resolve | PASS ×2 | PASS ×3 | |
| #39 | Simplified workflow (documents) | `AGENTS.md`, `CLAUDE.md`, `docs/CONTINUITY.md` | Document check | Files exist, links resolve | PASS ×2 | PASS ×3 | |
| #40 | B01: protection, drill, baseline, toolchain, environments, start-up preflight | Same | `TestPR40_BadSettingsStopBeforeDatabase`; Backend preflight and key rotation tests; CI on PostgreSQL 17 without Docker Hub | Bad settings stop before any database connection; preflight on PostgreSQL 17 | PASS ×2 | PASS ×3 | F02 stays PENDING with accepted risk |

## Known defects and observations

These are pre-existing: each is reproduced on the baseline `b0bbb38` as well as the candidate, so none is a
B02 regression. None is fixed in B02 (outside its scope); each needs the owner's decision.

| ID | What happens | Reproduction (test) | Impact | Status |
|---|---|---|---|---|
| #33 Hindi reason | A head office change reason in Hindi of 149 letters is refused as "over 300 characters" | `TestPR33` logs `OBSERVATION #33 REPRODUCED` | The length check counts bytes, not letters, so a Devanagari reason is limited to about 100 letters | Reproduced, pre-existing |
| #35 slow Units save, server | Repeated create or simultaneous edit during a slow save | `TestPR35` logs the statuses | Four parallel creates give one row and three refusals; simultaneous edits give one 409 | Not reproduced |
| D4 #35 slow Units save, form | In the Units form, with the server's answer held back, each extra Enter sends one more save, and the name can be edited while a rename is pending | Frontend `masters` test "Units form while a save is still on its way" (marked `fails` until fixed); same `units.tsx` on `b0bbb38` | The server keeps one unit (the extra creates are refused as duplicates) and refuses the extra rename as changed meanwhile, so no data is lost, but the user sees a confusing message, and a name typed while pending is not what was saved | Reproduced, pre-existing (UI) |
| POS-NUMBER | A counter sale at a branch with a five-letter code is numbered with 17 characters, and the e-invoice portal takes at most 16 | `TestPR23_CounterSaleEInvoice` logs `OBSERVATION POS-NUMBER REPRODUCED` | B2B counter sales at such branches cannot be e-invoiced; three- and four-letter codes work | Reproduced, pre-existing |
| TRANSFER-NUMBER | A stock transfer from a branch with a four-letter code is numbered with 17 characters and cannot get an e-way bill | `TestPR12` logs `OBSERVATION TRANSFER-NUMBER REPRODUCED` | Inter-state transfers over the threshold from such branches cannot get an e-way bill; three-letter codes work | Reproduced, pre-existing (first recorded at `7527595`) |

Details and suggested owner decisions are in [B02 known defects](evidence/b02/defects.md).

## Frontend checks referred to above

Vitest files run by Frontend CI: `entry-forms`, `entry-context`, `navigation`, `branch-pending`,
`branch-dialog`, `head-office`, `masters`, `context-selector` (company and branch context switching),
`app-shell`, `nav-active`, `entry-hints`, `menu-switch` (Business / Modules switch).
