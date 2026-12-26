# DUET-FIX · Duet correction assignment through PR #116 (handoff)

| Field | Entry |
|---|---|
| Current developer | Cursor, 26 December 2026. Duet's session is stopped. Previous developer: Claude Duet. |
| Assignment | Rajan, 26 December 2026: GSTR-1 and GSTR-3B branch coverage follow each return's own calculation, on draft PR #118 from `83bb99101d92493863c6e93975d8e15398116812`. Earlier: GST scope window from Duet head `19e8390`. |
| Previous pushed full SHA | `83bb99101d92493863c6e93975d8e15398116812` |
| Branch → main | `duet-fix-01` → `main`, from main `7d787b3` (#107). main has since moved to `eff6085` (#108, #109); see Merge notes. |
| Migrations | Main keeps `00083_group_request_keys.sql` and `00084_gst_credit_gstin.sql`. This PR adds `00085_refund_source.sql`, `00086_party_link_ist_day.sql`, `00087_billing_holds.sql`, `00088_payment_refunds.sql`, `00089_gst_attribution.sql`. |
| Not changed | Six levels and G1–G7, navigation, views 04/05/07, FY and closed-period rules, CT/RF series, maker/checker, scope flags (both modes), request identity and replay, live flags, deploy, repository settings, VPS. F28 stays PENDING; F95 stays HOLD. |

## Correction checklist

| # | Finding | Disposition | Proof |
|---|---|---|---|
| 01 | Bounce accepted non-cheque modes | Fixed. Server refuses a bounce for cash, UPI, card and transfer with no writes; the screen shows the option only for cheques. Plain cancel keeps its effective date; a bounce in a closed period is refused. | `finance/contra_db_test.go` TestBounceOnlyCheque; `payment-bounce.test.tsx` |
| 02 | Earlier bank reconciliation changed after a later bounce | Fixed. `bankLinesAt(asOf)` decides hidden pairs and cancelled flags as of the statement date, in screen, CSV and summary. | TestBankReconciliationBeforeBounce (failed on the old code) |
| 03 | RF direction and ageing | Fixed. RF checks one party, customer refund = debit, supplier recovery = credit, on create, edit and approval (old drafts too). An RF may name the advance it pays back (`journal_entries.refund_payment_id`, 00083); it cannot exceed what is unallocated; the advance cannot be cancelled while a posted refund names it; ageing and the payment detail subtract posted refunds. | TestRefundAdvance: ₹1,000 − ₹300 = ₹700 in detail, ageing and ledger; over-refund, wrong side, two parties, tampered draft refused; cancel restores ₹1,000 |
| 04 | Party ledger CSV outside the download gate | Fixed. Route uses `authz.ProtectDownload`; mandatory audit; a pause gives 429 before any data. | TestPartyLedgerExport (failed on the old code for the pause) |
| 05 | Party ledger totals and voucher labels | Fixed. Totals per company and per side (customer, supplier) on screen and CSV, never netted; CT and RF named, unknown types fall back safely. | TestPartyLedger; `parties.test.tsx` |
| 06 | Finance report dates past today | Fixed. `tax.ParseReportDate` caps at today in IST for finance reports, exports and the Day Book; due and plan dates untouched. | `tax_test.go` TestReportDateCap (IST midnight); TestFinanceReportDatesNotFuture |
| 07 | GST export combined same-state registrations | Fixed. One return per company, GSTIN and month. A document counts only under the GSTIN recorded at posting (00058) and from a branch in that state. Documents with no recorded GSTIN, or another state's GSTIN, are listed, counted nowhere, and block the final CSV and JSON (409 `attribution_exceptions`); the preview stays. A state's opening credit is not applied when the state has two registrations. Historical GSTINs found on documents are listed. | `finance/gst_registration_db_test.go` TestGSTOneRegistration (two GSTINs in Jharkhand, one missing GSTIN, one Bihar bill under the Jharkhand GSTIN, no double count, other months free); `gst-holds.test.tsx` |
| 08 | Day Book silently cut non-accounting rows | Fixed. One limit across kinds, `ordersLimited` marker, CSV refused while limited. Day Book already opens on today (`daybook.go` readDayBook, `daybook.tsx`). | `daybook_db_test.go`; `daybook.test.tsx` |
| 09 | Party registration eligibility differed by path | Fixed. One rule (active, valid from on or before the IST day, not cancelled by then) in the automatic link (00084 `party_gstin_in_effect`), the review list, manual link and new account. A registration not in effect is only a PAN match, which a master approver confirms. Old links stay. | `masters/party_effective_db_test.go` (failed on the old code) |
| 10 | G7 exceptions had no review path | Fixed. `GET /group/location-review`, read-only, for group administrators (company-level admins get 403), on the Branch Location page. | `cmd/api/g7_review_db_test.go` (ids, retired history, drift, no head office given, two companies at one address stay two rows); `g7-review.test.tsx` |
| 11 | COMMON-05 list columns | Fixed for the ten voucher lists: quantity per unit (never converted) and Last changed; payments and journals have no quantity, counter documents no "updated by". Six CSV exports carry Quantity and Created/Updated by and at. | `cmd/api/list_columns_db_test.go`; `list-columns.test.tsx` |
| 12 | Logout without the refresh cookie | Fixed. A valid access token ends its own session; other sessions continue; audit says which way. CSP, proxy banners, request IP and sign-in caching stay with the platform owner (Cursor's #117 also tracks F28). F28 stays PENDING. | `cmd/api/f26_revocation_db_test.go` 4b (failed on the old code) |
| 13 | Branch code starting with 0 | Read-only preflight. Branch list and new-branch dialog warn; an e-invoice or e-way bill for such a number is refused before any portal call with the cause named. Code alphabet, numbering, codes and issued numbers unchanged. | `codes/voucher_test.go` TestEDocumentNoteForLeadingZero; `einvoice_test.go` TestNumberStartingWithZero; `branch-edoc.test.tsx` |
| 14 | Product rules not wired to billing | Partly fixed: Product Stop Billing, Company All Billing and Branch All Billing (00085 `billing_hold`), checked in sales invoice create, edit, approve and counter sale, before any write; reason required to turn off; audited. Everything else in item 14 is listed below as owner decisions or coordination. | `cmd/api/billing_holds_db_test.go`; `billing-switch.test.tsx` |

## Owner decisions and blocked items (not built)

1. **Leading-zero branch codes (13):** keep warning only, or change the code alphabet, or a fallback series. Owner's written choice.
2. **Negative-stock precedence (14):** Product × Company × Branch eligibility against #95's D2 (branch + business type exemption and audited override). Cursor's #117 also waits on this.
3. **Loose sale and break-pack (14):** Rajan's D3 is decided, but costing, return treatment and shared stock reservations sit in the stock engine (Cursor's seam). Needs a single writer.
4. **Manufacturer Required Yes/No (14):** no approved policy found in the repository or decisions.
5. **Stock-aware, manufacturer-first selection and optional product units (14):** billing screen and Product Master changes beyond this correction.
6. **Company voucher-category switches (Accounting, Inventory, Adjustment) and branch category switches (14):** linked documents and cancellation while held are not decided. Cancelling a bill while billing is held is allowed for now.
7. **GST (07):** a held document needs evidence and a separate approval to get one registration; no such screen is built. Opening credit per registration (it is stored per state) is a later change.
8. **Refund (03):** a refund against a specific bill, and refunds before 00083, keep no source link; nothing is subtracted from an arbitrary invoice.
9. **Universal master lists (11):** not changed in this PR.

## Round 2 corrections (Rajan, 26 Dec 2026, on reviewed head `28b0324d2ed72e11471966205bf1dfd394f7e21b`)

| # | Correction | Change | Test result |
|---|---|---|---|
| R1 | GST export and F07 regression (replaced by round 3 G1 to G4) | Cause: the regression fixture gives the demo company two Maharashtra GSTINs (edocs and PR18 branches) beside demo branches with none, so the hold was right and the fixture incomplete. A state with one registration now counts its branches that have no GSTIN in that registration (as before DUET-FIX 07, and as #117 does); with two or more their documents hold every return of the state. PR19 now builds its own Gujarat fixture: one branch with its own GSTIN exports its GSTR-1 JSON (200); a second Gujarat GSTIN plus a Gujarat branch with none then holds the file (`attribution_exceptions`); a Kerala branch with no GSTIN has no file (`no_gstin`). F07's baseline runs (the older API) keep the old one-return-per-state check (`baselineAPI()`, as other corrections do). | `TestGSTOneRegistration`: two GSTINs in one state, the one-registration case (fails on the old code), a branch's GSTIN change keeps its invoice on the recorded GSTIN (historical registration), a user whose right misses a branch gets 403 on view and export, another month unaffected: pass. Regression: PR19 alone, with PR18, and the full suite on the candidate API, and the full suite on the F07 baseline API (b0bbb38): pass. |
| R2 | Refund and advance balance | The refund check locks the advance, then reads allocations and approved refunds in a statement of its own; allocation uses the same rule (`advanceLeft`: allocations plus approved refunds never pass the amount). | `TestRefundAdvanceRace` (4 rounds each): two ₹700 refunds of a ₹1,000 advance approved together, one passes, the other stays a draft with no number; a refund and an allocation together, one passes. On the old code both refunds passed (`[200 200]`). `TestRefundAdvance`, `TestRefundVoucher`: pass. |
| R3 | Migration coordination with #117 | Main merged in (#108 to #111); neither PR is merged. See the plan below. #117's branch is untouched. | Readiness (fresh install and migration drift) with a built API: pass. Clean install and upgrade run in CI (Regression F07 candidate-clean / candidate-upgrade / candidate-upgrade-older, Readiness F11, Release F09/F34). |
| — | Billing switches | No change this round. | `TestBillingHolds` after the main merge: pass. |

Not started this round, as asked: negative stock, loose sale, manufacturer required, separate voucher-category switches.

## Round 3 corrections (Rajan, 26 Dec 2026, on reviewed head `f07f8490501277e2324f6b4081c932a4b3182176`)

Round 3 replaces round 2's one-registration rule: a voucher with no recorded GSTIN is now never given to a registration.

| # | Correction | Change | Test |
|---|---|---|---|
| G1 | No guessed GSTIN | A taxable voucher of the company and period with no recorded GSTIN, or with a GSTIN of another state than its branch's, is listed in the preview, counted in no return, and holds every final CSV/JSON of that company and period, even where its state has one registration. Other companies and periods go on. Giving such a voucher a registration needs evidence and a separate approval, which is not built yet (see blockers). | `TestGSTOneRegistration`: one GSTIN in West Bengal with a voucher of none (October held for every GSTIN of the company, September not), another company of the group not held, November legacy voucher and cross-state voucher held. F07 `TestDUETFIX07_SingleGSTINMissingVoucher`. |
| G2 | Recorded GSTIN decides | A voucher counts in the return of the GSTIN recorded when it was posted, also after its branch moved to another GSTIN and the old GSTIN now sits on another branch. | `TestGSTOneRegistration` (gB moves from Ranchi B to Ranchi F). F07 `TestDUETFIX07_BranchGSTINChange`. |
| G3 | Branch coverage | A return covers every branch whose vouchers of the period carry its GSTIN, and every branch using it now; a right that misses one gets 403 on the preview and the export. | `TestGSTOneRegistration`: clerks at Ranchi F and Ranchi A, seven cases. |
| G4 | F07 fixture | The demo companies' branches have no GSTIN, so their vouchers hold their files. GST checks in F07 build a company of their own (`gstCompany`), with a branch that has its GSTIN. They read the preview where they can, because downloads count toward the user's export pause (20 in ten minutes), which hit PR08's exports in the first local run. | F07 full suite on the candidate and on the baseline API (b0bbb38): pass. |
| R1 | Refunds at every branch | `payment_refunds(payment)` (migration `00086`, security definer, lifts only the branch limit for one sum, keeps the company limit, returns an amount and a count) feeds the refund check, the allocation limit, the advance's figures and its cancellation. The cancel message names only the refunds the user can open and counts the rest ("1 at a branch you cannot open"). Permissions are unchanged: the clerk still cannot open the other branch's refund. | `TestRefundAdvanceOtherBranch`: a branch-limited clerk, a ₹400 refund at the other branch, the clerk's ₹700 refused (₹600 left), ₹600 passes, allocation refused, cancel refused without naming the hidden refund. On the old code the ₹700 passed (201). `TestRefundAdvanceRace` and `TestRefundAdvance`: pass. |
| M1 | Main and #117 | Main merged in (#112). #117 is still a draft, and its branch is untouched. | See merge notes. |

## Round 4 corrections (Rajan, 26 Dec 2026, on reviewed head `83fe547cafe8d9dd8a0bab63ce680f43459961af`)

| # | Correction | Change | Test (synthetic PostgreSQL 16) |
|---|---|---|---|
| R1 | Refund company boundary | `payment_refunds` (`00086`, not applied anywhere, so changed in place) first checks the advance: a payment of the session's companies and, with a branch limit, of those branches; otherwise it refuses (SQLSTATE 42501). It then sums only that company's posted refunds, at any branch. The checks are written out, so a superuser owner (test databases) and a non-superuser owner held by row-level security (production) answer alike. The branch's refund details stay hidden; only the amount and a count are used. | `TestRefundAndGSTFunctionsCompanyBoundary`, run with the function owned by the superuser and by `erp_app` (no superuser, no BYPASSRLS): company A gets ₹400 (one refund at its other branch); company B's posted refund naming A's advance is never counted; B's session, a two-company session limited to B's branch, A limited to the other branch and no company are refused. The previous `00086` gave ₹1,399 in 2 refunds and answered B's session. `TestRefundAdvanceOtherBranch`, `TestRefundAdvanceRace`, `TestRefundAdvance`: pass. |
| G1 | Branch moved to another state | A document counts in the return of the GSTIN recorded when it was posted, whatever state its branch is in today; the old filter on the branch's current state is gone. | `TestGSTOneRegistration`: Ranchi M posts under gM in August, then moves to Bihar with a new GSTIN; gM's return keeps the invoice (historical registration, final), the new GSTIN gets none. The November invoice of the branch now in Bihar counts in gA (₹1,700; the old code gave ₹1,000). |
| G2 | Inward transfer | An inward transfer is judged by its receipt date and destination GSTIN, for the return and for the hold. | Sent 28 July from gA, received 3 August by gW: July's gA return has it outward, August's gW return inward, August's gA return not. A second receipt in August with no destination GSTIN holds August for the company and not July. |
| G3 | Hold also when hidden | `gst_attribution` (`00087`) counts, at every branch of a company of the session, the period's documents per recorded GSTIN and branch, and those with no proper GSTIN, naming none. A branch-limited user's preview shows their own branches' held documents in full, and the rest as one line ("1 more document(s) ... at branches you cannot open"); the final CSV/JSON is refused with the general hold message. Branch coverage and historical registrations now come from it too, so they hold under production's database roles. | The clerk at Ranchi A sees October held by West Bengal's KOL2/1 without its number; the export is refused without naming it. Another company's October and the company's September still export. `gst_attribution` refuses a company outside the session (both owners). |
| M1 | Main and #117 | Main merged in (#116). #117 is still a draft, and its branch is untouched. | Readiness (fresh install, drift) with `00087` newest: pass. |

## Round 5: merged with #117 on main (Rajan, 26 Dec 2026, on reviewed head `4f72f5576edaf317512b83869798c4ff2e76e249`)

#117 merged into main as `51de0f2`. Main keeps its applied `00083_group_request_keys` and `00084_gst_credit_gstin`. This PR's five unused migrations are now `00085_refund_source`, `00086_party_link_ist_day`, `00087_billing_holds`, `00088_payment_refunds`, `00089_gst_attribution`, with readiness 85 to 89.

The combined GST flow starts from #117's code on main and adds #118's parts:

| Behaviour | From | Where |
|---|---|---|
| A state with two or more GSTINs asks for the GSTIN before figures or export (`chooseGstin`, `gstin_required`); a GSTIN alone names its state | #117 (+ #118 for the GSTIN-only address) | `gstScope` |
| Opening credit per GSTIN; the state-level row is kept and not guessed onto one of two GSTINs (`creditReview`); carry-forward starts at the selected GSTIN's opening credit; `00084` down refuses while GSTIN rows exist | #117 | `gst_credit.go`, `00084` |
| A document counts under the GSTIN saved when it was posted, also after its branch moved to another state or GSTIN; an inward transfer by its receipt date and destination GSTIN | #117 and #118 | `keepGSTIN`, `loadGSTLines`, branch scope |
| Company-and-period hold on the final CSV/JSON (`gstin_unattributed`), counted at every branch, also for a branch-limited user: blank or malformed saved GSTIN, outward transfer by `from_gstin`, inward by `to_gstin` on its receipt date | #117 rule, #118 count (`gst_attribution`, `00089`, adds malformed GSTINs) | `gstAttribution` |
| The preview lists the held documents as branch rights allow: in full at the user's branches, one counted line for the rest (`exceptions`, `final`) | #118 | `gst()`, `Holds` on the GST page |
| A return covers every branch of its state and every branch whose documents carry a GSTIN of that state; a right missing one gets 403 | #117 (state-wide) and #118 (moved branches) | `gstScope` |
| The saved-GSTIN and branch-history reads run with the company scope (`companyTx`), not on the bare pool, so they also answer under production's database roles | #118 fix to #117's queries | `gstScope` |

Changed in #117's tests to the combined behaviour: `TestGSTCompanyPeriodHoldIgnoresBranchLimit` now expects the company-wide user to see the held voucher's number and the branch-limited user a count without it (Rajan, round 4: details by permission). `TestGSTOneRegistration` follows #117's API (registrations per state, GSTIN chosen when there are two, state-wide branch rights).

## Round 6: GST scope window and carry-forward (Rajan, 26 Dec 2026, from Duet head `19e8390`)

On `19e8390`, `gstScope` collected every saved GSTIN and historical branch from all dates, including malformed identifiers. A January malformed GSTIN and a former Ranchi branch, both before the February opening credit, made the March Maharashtra return ask for a GSTIN and list Ranchi.

The scope now keeps a valid saved GSTIN and a former branch only for the filing period and, for carry-forward, from that GSTIN's opening credit through the day before the filing month. A malformed identifier is not a registration. A former branch inside the carry-forward window still requires the branch right. The carry-forward hold uses `gst_attribution` for the same window, so a malformed saved GSTIN and an inward transfer by receipt date hold GSTR-3B. An unresolved entry before the opening credit does not hold the later return.

| Check | Result |
|---|---|
| `TestGSTScopeWindowAndCarryForward` on `19e8390` | Failed: March `chooseGstin` with registrations `27AAAAA0000A1Z5` and `27NOT-A-GSTIN`, branches Mumbai, Pune, Ranchi. |
| Same test after the fix | Pass. March selection stays on the one GSTIN; a branch-limited user can open March; January still refuses that user; a February former-branch document refuses March; a February malformed GSTIN and a February inward receipt hold March GSTR-3B; March GSTR-1 still exports. |
| GST and refund suite, including `TestGSTCreditGSTINRollbackKeepsRows` and `TestF37MigrationGuard` | Pass. |
| F07 `TestDUETFIX07_SingleGSTINMissingVoucher`, `TestDUETFIX07_BranchGSTINChange`, `TestPR19_FinanceJournalsBankTDSAndGST` | Pass. |
| Clean install and upgrade from merged #117 schema 84 | Clean install 89. Main API schema 84, then this build 89. |

## Round 7: branch coverage by return (Rajan, 26 Dec 2026, from `83bb991`)

On `83bb991`, GSTR-1 and GSTR-3B used one branch list. A February Ranchi document inside the March carry-forward window made the March GSTR-1 export 403 for a user who covers Mumbai and Pune.

GSTR-1 CSV and JSON now require the current branches of the state and every branch whose saved GSTIN of the chosen registration falls in the filing month. GSTR-3B also requires branches in that GSTIN's carry-forward window from its opening credit. The company-period hold still stops both exports. The GST page asks for GSTR-3B coverage when that return is open. A later month's GSTR-1 download stays available when only the carried-forward credit needs review.

| Check | Result |
|---|---|
| `TestGSTReturnBranchCoverageFollowsEachReturn` on `83bb991` | Failed: March GSTR-1 export 403, "your right does not cover Ranchi". |
| Same test after the fix | Pass. Limited user March GSTR-1 CSV and JSON 200; March GSTR-3B 403; company user March GSTR-3B 200; a March blank GSTIN then holds both exports with 409. |
| `TestGSTScopeWindowAndCarryForward` and the GST and refund suite, including rollback and `TestF37MigrationGuard` | Pass. |
| F07 `TestDUETFIX07_SingleGSTINMissingVoucher`, `TestDUETFIX07_BranchGSTINChange`, `TestPR19_FinanceJournalsBankTDSAndGST` | Pass. |
| Frontend `gst-holds.test.tsx` | Pass, 2 tests. |

## Merge notes

- **Migrations.** Main (with #117) ends at `00084`. This PR adds `00085` to `00089`, none applied anywhere. A later PR that adds migrations renumbers after whichever merges first.
- #117 is on main as `51de0f2`. Shared GST files are merged in this PR. Round 6 limits historical scope and carry-forward to the filing window. Round 7 applies that window to GSTR-3B and keeps GSTR-1 on the filing month.
- Regenerated: `docs/API_ROUTES.md`, `docs/MODULES.md`. New package `internal/listcols` (shared libraries).

## Tests run locally (synthetic PostgreSQL 16)

- Go, every package with `TEST_DATABASE_URL` set: all pass except tests that need their own CI job settings (backup publication, database roles, demo seed, release, readiness, recovery, regression). `TestFoundationContract` passes run alone; it fails when other packages write to the same database at the same time.
- Readiness with a built API and a test database: pass. `internal/db` migration tests: pass.
- New tests listed in the checklist: pass, and the marked ones fail on the old code.
- Frontend: vitest 49 files, 614 tests pass; typecheck and eslint clean.
- CI on the pushed head is the record.
