# Duet Common work for four businesses

Cursor branch `cursor-duet-common-four-9bfb`. This correction merged main `0ffbc9f1` and keeps migrations 00113 to 00115. Proposed-menu work is not on this branch.

## Migration numbers

| Number | File | Owner |
| --- | --- | --- |
| 00112 | `00112_plugin_registry.sql` | Common, unchanged |
| 00113 | `00113_channel_settings.sql` | Cursor PR #138, reserved |
| 00114 | `00114_item_alt_unit.sql` | Cursor PR #138, reserved |
| 00115 | `00115_search_match.sql` | Cursor PR #138, reserved |
| 00116 | `00116_plugin_registry_business.sql` | This branch. Same business-registry shape as Duet `00113_plugin_registry_business.sql` |
| 00117 | `00117_journal_source_registry.sql` | This branch. Replaces the rewritten journal source CHECK |
| 00118 | `00118_party_credit_hold.sql` | This branch. Party credit hold, limit, 60-day overdue and one-bill override |
| 00119 | `00119_voucher_amendments.sql` | This branch. In-place correction history for a posted invoice, receipt or journal |
| 00120 | `00120_employee_recovery.sql` | This branch. Approved employee shortage recovery, separate from typed other deductions |
| 00121 | `00121_petroleum_tax.sql` | This branch. Nil, exempt and non-GST kept apart; purchase-bill withholding |
| 00122 | `00122_item_gst_supply.sql` | This branch. A saved 0% item with no class stays nil-rated |
| 00123 | `00123_handling_common.sql` | This branch. Service expense mapping, sales tax treatment, receipt withholding |
| 00124 | `00124_operation_keys.sql` | This branch. Retry identity for a posted invoice, Payment Made or correction |
| 00125 | `00125_recovery_settlements.sql` | This branch. One identity for each other settlement of an employee recovery |
| 00126 | `00126_tds_receivable.sql` | This branch. TDS receivable when code 1410 is already used |

A Duet database that recorded `00113_plugin_registry_business.sql` is adopted by file name and checksum `d35f4200c0c118cc011136a11c65629349ac939a2c0d93628a1fc1368ad7b624`. The release archives that record, then applies 00116, which leaves the existing business tables in place. Known older Duet registries 00104, 00105 and 00108 are adopted the same way. An unknown name or checksum stops the release. This build skips 00113 to 00115. A later build can apply a skipped lower number only when that number is in the build. A database that already recorded #138 versions 113 to 115 was refused by this build with `migration history changed: version 113`. A database that already recorded this branch's version 116 was refused by the #138 build `a63c12c5` with `migration history changed: version 116`. Those two builds cannot upgrade each other's database until the files are reconciled. #140 was not imported into #138.

Duet module migrations that rewrite `journal_entries_source_check` must stop doing that. After 00117 the allowed sources live in `journal_sources`. Insert the module source there, and skip the rewrite when the CHECK is already gone.

## Call sites for Duet

- `sales.PostPluginInvoice` and `sales.CancelPluginInvoice` in `backend/internal/sales/plugin_invoice.go`
- `sales.AmendSalesInvoice`, `finance.AmendReceipt` and `ledger.AmendJournal`. Same id, number, date and party. Pass company, user, request key, reason, expected version, and the pump shift and round. A repeated request key returns the first amendment.
- `hr.RecordRecoveryCharge`, `hr.ApproveRecoveryCharge`, `hr.SettleRecoveryOther`, `hr.RecoveryBalance` and `hr.StatementRecovery`. Charge by employee id and a unique source reference. The same source with a different employee, kind or amount is refused. `SettleRecoveryOther` now takes a settlement identity distinct from the charge source: `SettleRecoveryOther(ctx, tx, company, sourceRef, settlementRef, amount)`. The same settlement identity leaves the balance unchanged. A second legitimate settlement uses a new identity. An unapproved charge is kept and is not recovered. Payroll takes a separate `recoveryDeduction`; typed other deductions stay as they are.
- `finance.EligiblePaymentMade`, `finance.PostPaymentMade` and `finance.CancelPaymentMade`. Kinds are `supplier_payment` (purchase bills), `customer_refund` (unallocated receipt advances, one RF voucher per receipt), `employee_advance` (no bill documents; allocations are refused) and `customer_receipt` (the existing Credit Receipt path). A repeated request key returns the document already posted. Cancel each returned journal id of a refund.
- Item `gstSupply`: `taxable`, `nil`, `exempt` or `non_gst`. A rate of 0 with no class stays nil-rated. Mark fuel items `non_gst`. Do not treat every 0% line as non-GST.
- `purchase.SetGoodsPurchaseBuyer` and `purchase.RecordBillWithholding`. Withholding on a draft bill is refused unless the company is marked as a goods-purchase buyer, and refused when the seller already collected tax. The rate is entered. A payment that settles a bill already withheld cannot deduct the same tax again. Nothing is sent to a tax portal.
- E-invoice uses the existing sales-invoice service. A registered customer invoice with only a taxable delivery charge can be prepared. A wholly nil, exempt or non-GST invoice is not an e-invoice. Non-GST fuel and a taxable delivery charge are not put on one e-invoice.
- `ledger.PostJournal`, `ledger.RegisterSource`, `ledger.RecordSource`
- `modguard.CheckCancel` on sales invoice, payment, purchase bill, goods receipt and stock document cancel
- `plugin.ApplyRequested` and release adoption

Rajan approved CNF voucher codes WR, GP, LC, PK and WA on 2 January 2027. They are in `codes.VoucherTypes`. New issues use the 16-character form. Issued numbers already stored stay as they are. WO and WD are not in the registry.

Duet call sites still to wire on the Duet branches, proved only in disposable trees:

- CNF `nextNo` calls `codes.IssueNumber` for WR, GP, LC, PK and WA, and continues the serial across old tagged numbers and new 16-character numbers. WO and WD stay on the tagged form.
- CNF `postFee` calls `sales.PartyCreditHold` in the fee post. It still inserts the sales invoice itself and does not call `sales.PostPluginInvoice`. A credit-blocked principal was refused. The fee bill left no Common `operation_keys` row; the CNF request key is the module identity.
- Moving Pump registers `modguard.RegisterCancel`, sets the due date from the customer's credit days, calls `sales.PartyCreditHold` on a credit bill, and cancels through `sales.CancelPluginInvoice` with the module skip. Billed-amount tax stays as it is. `sales.AmendSalesInvoice` keeps the posted invoice id and number. Correction Mode still reverses and recloses until Duet switches that workflow.
- H&T `approveClaim` names the vendor as customer on the payable line and the transporter's `supplier_id` as supplier on the recoverable line. A missing supplier is left unnamed. Past journals are not rewritten.

## Proof so far

Disposable database `spj_duet_common_test` only.

- `TestBusinessRegistryMigration`, `TestDuetBusinessRegistryAdoptsTo00116`, `TestUnknownBusinessRegistryStops`
- `TestJournalSourceRegistry`
- `TestPluginInvoicePostsOnceAndCancels`
- Readiness upgrade and drift tests, with 00116 and 00117 named in `newestTables`
- `TestVerifiedBackupBeforeRemove`: missing, unreadable, stale and incomplete backups are refused; a verified backup removes the module and keeps the row; reinstall shows it again
- `TestCommonOnlyBuild` with `-tags commononly`
- `TestPartyCreditHold`: 60 vs 61 days, partial settlement, limit, manual block, cash customer, override once, concurrent bills
- `TestAmendPostedSaleInPlace`: 10 L to 15 L to 8 L, same number, two histories, retry, rate-only stock unchanged, forced failure rolls back, stale version and cancelled invoice refused
- `TestAmendReceiptInPlace`: same receipt number, amount and allocation corrected, over-allocation refused
- `TestEmployeeShortageRecovery`: two employees, unapproved handover not recovered, other settlement, retry of the same source, partial payroll recovery, typed other deduction unchanged, cancel restores the balance
- `TestPaymentMadeBillWise`: supplier bills settle in part and together, the rest stays on account, party mismatch and overpayment are refused, two operators cannot settle one bill twice, retry and cancel are safe, Credit Receipt still settles an invoice, a customer refund uses an RF against a receipt advance, an employee advance refuses bill allocation
- `TestGSTRSections`, `TestEInvoiceSupplyClass` and `TestPetroleumTaxHandoffs`: Table 8 keeps nil, exempt and non-GST apart; GSTR-3B 3.1(e) takes non-GST; bill withholding needs the buyer setting, posts TDS payable, and a later payment cannot withhold the same bill again
- `TestR21GUpgradeFrom58`: a filed GST period still upgrades; the class backfill does not change the filed figures
- A customer save that changes nothing leaves `updated_at` as it was; a credit limit or block change still saves
- `TestHandlingCommonContracts`: mapped and unmapped service expenses, closed mapping refused, reverse charge and bill of supply, partial credit note, over-credit refused, receipt withholding, two-bill payment, claim journal party kept, unknown party refused
- Readiness upgrade and drift tests, with 00123 named in `newestTables`
- Disposable CNF consumer: `TestCNF*` and `TestCNFCommonContract`

## Numbering inventory (C-NUM-3)

Common `codes.VoucherTypes` holds the series the four modules reuse: Fixed Pump `SI`, `SA`, `RC`; Moving Pump `SI`, `SA`; H&T `SI`, `PI`; CNF fee bills `SI`; CNF vouchers `WR`, `GP`, `LC`, `PK` and `WA`. No issued voucher is renumbered.

INFRA-01: `deploy/production/tests/offsite-tests.sh` failed once on 2 January 2027 because the fixture names are dated December 2026 and remote retention uses that date. With a clean environment the suite was 72 passed and 1 failed. The early send and local-rotation checks now keep `OFFSITE_KEEP_DAYS=4000` so those December copies stay inside retention; later prune checks still use the default window. After that change the suite was 73 passed and 0 failed. Retention rules in `offsite-backup.sh` were not changed.

Party credit call sites: sales invoice draft and approve, sales order, `sales.PostPluginInvoice`, and `party_credit_hold` for a Duet module. POS cash sales are not checked.

Moving Pump consumer check (MP-C1), disposable tree only, not committed: existing Stage 1–4 tests passed against this Common branch. Two reopen and reclose cycles left one live posting set, 3 posted invoices, 6 cancelled invoices, 1 live `mpump.shift` journal and branch stock 5888. After disposable wiring, a credit-blocked customer stopped the close, a direct Common cancel was refused, and `sales.AmendSalesInvoice` kept the posted invoice id and number. On 2 January 2027 Rajan directed that Moving Pump use in-place correction of a posted sale, the same C-AMEND-1 contract as Fixed Pump, and confirmed the tanker difference: Net Sales − Delivered − Shortage + Excess, and a shift closes only at zero. The Duet branch still reverses and recloses until that workflow is switched.

H&T Common contracts: `ledger.PostJournal` keeps a customer or supplier on the line and refuses an unknown party. Past journals are not rewritten. A partial credit note reduces the invoice; a further note above the remaining value is refused. A service item can name an expense account; an unmapped service falls back to Purchased services and expenses; a closed mapping is refused. A sales invoice can store `reverse_charge` or `bill_of_supply`; reverse charge keeps the GST figures, leaves them out of the customer total and posts no output GST. A receipt can record tax the customer withheld: gross 1,000, bank 980, withholding 20, invoice outstanding falls by 1,000 once. One payment settled bills of 600 and 400 with two allocations and one posting.

Warehouse CNF consumer check, disposable tree only, not committed: existing `TestCNF*` tests passed against this Common branch, including the 100 MT preview at 10 a tonne that becomes stale after another 20 MT. After disposable wiring, the fee bill posted through `sales.PostPluginInvoice` to the principal's customer with one sales journal, an SI number, no company stock move and no CNF goods journal. A warehouse receipt number used the 16-character WR series. A direct Common cancel of that fee invoice was refused because CNF registers the cancel guard. A partial credit note reduced the fee invoice; a further note above the remaining value was refused. A receipt recorded tax the customer withheld and settled the remaining fee once. A credit-blocked principal customer stopped the next fee bill. On 2 January 2027 Rajan kept the mixed zero-fee policy: a mixed bill links zero-fee sources, and those linked sources cannot be cancelled.

H&T disposable wiring: `TestHandlingFlows` posted a transit claim whose payable line named the vendor customer and whose recoverable line named the transporter supplier. Existing H&T rake, flow, popup, scope and transit tests passed in that tree.

## Correction pass, 2 January 2027

Reviewed head `6da7b50ec797a277e8ab32cf1cf6384151116f2e`. Findings were reproduced against the Go services and a disposable PostgreSQL database, not SQLite.

Batch 0, shared financial safety, is in this commit:

- C01: `ledger.PriorAmendment` and `operation_keys` bind a retry to the original document, party, branch and payload. A different document under the same key returns `idempotency_conflict` and no snapshot. A genuine retry still returns the first result after the version changes. Cancelled and draft records are refused. `sales.PluginInvoiceStatus` and `finance.PaymentMadeStatus` are the safe lookups.
- C02: `finance.AmendReceipt` locks the payment and documents, checks branch, refunds and withholding, and writes allocation events at the payment date.
- C03: Payment Made cancel checks the owning kind, voucher type and live refunds. `sales.CancelPluginInvoice` refuses an active e-way bill even when the owning workflow skips the module guard.
- C04: one line classifier writes `taxable`, `nil`, `exempt`, `non_gst`, `reverse_charge` or `bill_of_supply`. Mixed stays on the header. Amendment keeps the stored line history and reverse-charge journal. A credit-limit increase is checked on the extra exposure only.

Proof database: `spj_duet_corr_test`. Tests: `TestCorrectionSafetySales`, `TestCorrectionSafetyReceipt`, plus `TestAmendPostedSaleInPlace`, `TestAmendReceiptInPlace`, `TestPluginInvoicePostsOnceAndCancels` and `TestPaymentMadeBillWise`.

Batch 1, Fixed Pump:

- C05: settlement identity. `TestRecoverySettlementIdentity`: charge 150, settle 50 twice with the same identity leaves 100 outstanding; a second identity of 50 leaves 50. Conflicting employee on the same source is refused. Unapproved charge is not settled. A later other settlement of 10 and a payroll recovery of 40 run together and leave 0; reversing that payroll restores 40. A settlement above the open balance is refused.
- C06: refund posting reads the receipt branch. Cheque needs a trimmed number of at most 40 characters; cash clears the instrument. Refund replay keeps 64, 65 and 257 outputs plus a remainder. `TestPaymentMadeScopeChequeAndRefundCount`.
- C07: disposable combination of this Common head with #126 `duet-d3` `21b6e17c`, database `spj_duet_fp_test`, test `TestFixedPumpInPlaceSaleCorrection`. 10 L to 15 L to 8 L kept invoice id, number, party and date; linked receipt stayed 500; one live sales journal; retry and forced rollback held. Pump schema applied only after the disposable tree stopped rewriting `journal_entries_source_check` and inserted `pump.shift`, `pump.settlement`, `pump.claim` and `pump.cashdiff` into `journal_sources`. That migration change stays with Duet. Legacy reversed shifts stay blocked on #126 (`recovery_required`); Common does not auto-recover them. Duet still has to call `sales.AmendSalesInvoice` from Correction Mode.

VAT on fuel was already decided by Rajan on 27 December 2026: the OMC deposits VAT, fuel is billed at the VAT-inclusive pump price with GST 0 and no dealer VAT ledger. On 2 January 2027 Rajan left legacy reversed-shift recovery undecided for now: where the original voucher cannot be proved, do not auto-recover or reissue. A name, an unapproved difference or a stock shortage is not charged as employee recovery. Duet branches were not pushed.

Batch 2, Moving Pump, disposable combination only, not committed:

- Common head `e65d6e59` with #137 `duet-petroleum-moving-pump` `1ea068bd`. Database `spj_duet_mp_test`. Tests `TestMovingPumpStage4` (reverse and reclose baseline) and `TestMovingPumpInPlaceCorrection`.
- Before close, tanker A: Net Sales 105, Delivered 105, Shortage 2, Excess 2, Transfer 10, Difference 0. Tanker B Difference 0.
- Current #137 close still writes due date equal to the invoice date and does not call `sales.PartyCreditHold`. With that committed close, a credit-blocked customer still posted. The disposable tree then set the due date from credit days and called `sales.PartyCreditHold`; the blocked close returned 409. That wiring stays with Duet.
- After close, the credit bill kept GST 0 and billed 98 L against 100 L actual. Two in-place corrections, 98 L to 90 L to 95 L, kept the invoice id and number. One live sales journal, two amendments, retry, and forced rollback held. A linked receipt of 5,000 stayed one receipt; `finance.AmendReceipt` then left 4,000 paid. Direct cancel returned 409.
- Duet still has to switch Correction Mode from reverse and reclose to `sales.AmendSalesInvoice`, insert `mpump.shift` into `journal_sources`, and stop rewriting `journal_entries_source_check`.

Batch 3, H&T C08, on working tree from `8ef51b8c5064df7e12d9452c1e0af508fbf59089`. Database `spj_duet_corr_test`. Command: `TEST_DATABASE_URL=postgres://postgres:postgres@127.0.0.1:55432/spj_duet_corr_test?sslmode=disable go test ./internal/ledger ./internal/db ./cmd/api ./internal/readiness -count=1` with the named tests. Readiness used a rebuilt `/tmp/duet-common-api`.

- Claim journal amend now checks the party, account and branch of this company. `TestClaimJournalAmendParties`: unknown party, wrong-company customer, customer id used as supplier, other-company account, and other-company branch were refused. A later amend kept vendor customer and transporter supplier.
- TDS certificate longer than 40 characters is refused. `TestHandlingCommonContracts`: draft certificate `SYN-OLD` read back, draft edit to `SYN-194C`, posted receipt certificate `SYN-194C`, TDS `20.00`, net `980.00`. Cancel reopened the invoice, net TDS receivable for that receipt became `0.00`, and the TDS register no longer listed it.
- 00123 left a company without TDS receivable when code 1410 was already used. `TestTDSReceivableWhen1410Occupied`: occupied 1410 stayed `Own tax deposit`; that company received `tds_receivable` on `1410-S`; a company with free 1410 received `1410`. `TestNewCompanyTDSReceivable`: a company created after the migration, given its chart by `EnsureChart`, received `1410`, or `1410-S` when 1410 was already used, and the occupied name stayed.
- Readiness upgrade and drift passed with 00126 named in `newestTables` as `function:tds_receivable_ready`.
- Status: fixed in this commit. Duet still names claim parties on create. No H&T transporter party records were invented.
- Backend CI on that head failed `TestRepositoryBoundaries` because Payment Made cancel reads `operation_keys`, and `TestModulesDocDiagram` because `docs/MODULES.md` was behind `ownership.json`. The reviewed read is listed and the diagram was regenerated.

Batch 4, Warehouse CNF, disposable combination only, not committed. Common head `d1fbfa21` with `origin/duet-cnf` `bbe7b72c`, then the CNF-14 patch from that branch. Database `spj_duet_cnf_test`. Command: `TEST_DATABASE_URL=postgres://postgres:postgres@127.0.0.1:55432/spj_duet_cnf_test?sslmode=disable go test ./cmd/api -run 'TestCNF' -count=1`. Existing `TestCNFWarehouse`, `TestCNFOneDataset`, `TestCNFFocused`, `TestCNFBillRace`, `TestCNFBookPhysical`, `TestCNFReviewedPost`, `TestCNFSaleOrder`, `TestCNFPostStatus` and `TestCNFCommonConsumer` passed in 27s. The merge kept Common for the 18 conflicting files. A duplicate business-module mount in the disposable router was removed there only.

- `TestCNFCommonConsumer`: a credit-blocked principal returned 409 `party_credit_hold` and posted no invoice. After the block was cleared, the fee invoice reconciled subtotal, GST, round off and a whole-rupee total, with no stock move and no goods journal. The same lines through `sales.PostPluginInvoice` gave the same total. Common cancel of the fee invoice was refused. WR, GP, LC, PK and WA are in the registry; WO and WD are not. Two receipts were `DIBRWR` plus the financial year plus `000001` and `000002`. Eight concurrent receipts continued the series to `000010`. An issued number stayed.
- Disposable `TestCNFBatch4Proof`, not committed: WR, GP, LC, PK and WA were 16 characters. Second branch PATN started at `000001`. The previous financial year started at `000001`. The first issued receipt number stayed. The fee invoice notes began `Warehouse (C&F) handling fee` and the SI number was 16 characters. A partial credit note reduced the fee invoice. A further note for the full line quantity returned 422. A receipt with TDS 2.00 settled the remaining fee once, and TDS receivable was `2.00`. The fee bill left no Common operation key.
- Status: Common numbering and credit-hold contracts held in this disposable tree. Duet still has to keep `nextNo` and the credit-hold call on the CNF branch, and `postFee` still does not post through `sales.PostPluginInvoice`. This disposable prototype is not release readiness. Mixed zero-fee policy stays as Rajan kept it on 2 January 2027.

Release evidence on Common head `d1fbfa21`, 2 January 2027:

- `go test ./internal/archcheck -count=1` passed.
- `TEST_DATABASE_URL=.../commononly_test go test -tags commononly -count=1 -run '^TestCommonOnlyBuild$' ./cmd/api/` passed.
- Readiness passed with rebuilt `/tmp/duet-common-api` and `READY_DATABASE_URL=.../spj_ready_test`.
- `env -u SPJ_VAR -u SPJ_BACKUP_DIR -u SPJ_OFFSITE_CONF bash deploy/production/tests/offsite-tests.sh` passed, 73 passed and 0 failed. An earlier run in this environment failed because inherited `SPJ_BACKUP_DIR` pointed at another backup directory. The script was not changed for that rerun.
- Frontend `npm test -- --run`: 67 files, 692 tests, passed.
- Reservation: Common alone applied 00112 then 00116 to 00126 on `spj_reserve_common_first_test`. #138 alone applied 00112 to 00115 on `spj_reserve_test`. Cross-upgrade of those two databases was refused as recorded above.
- Not run: a full backend `go test ./...` on this head, browser journeys, and any live database. Duet branches were not pushed. Release readiness is not claimed.

## Correction pass, 3 January 2027

Reviewed head `25ab1d47` conflicted with main `0ffbc9f1`. Main was merged without rewriting history. Item save keeps `alt_unit`, `alt_factor`, `gst_supply` and `expense_account_id`. Invoice item lookup reads HSN, unit, GST rate and GST supply together. Readiness probes 113 to 126 stay. `docs/API_ROUTES.md` and `docs/MODULES.md` were regenerated. A saved sales invoice draft can be sent back with `reverseCharge`. An omitted flag leaves the tax treatment unchanged. A sent flag must match the tax treatment.

Payment approval requires the version the reviewer opened. A stale version returns 409 and posts nothing. Common UI sends that version. Missing version is refused.

Legacy Payment Made replay, with no `operation_keys` row, compares branch, party, account, date, amount, kind and allocations. A deleted refund row is not a live posted set. A 1024-journal refund replays; a further row is a conflict. Modern replay still uses the stored operation result. Reference is part of the modern Payment Made identity. Narration is stored and is not part of that identity. Legacy replay does not compare reference or narration.

Plug-in invoice identity includes the effective business type. Reference, notes and line description are stored and are not identity. A retry that names the original type still returns the first invoice after the company primary type changes. A retry that omits the type uses the current primary type and conflicts.

Cancel of Payment Made and of a plug-in invoice trims the reason and requires 3 to 200 characters. A cancellation date after today, before the document date, or in a closed period is refused before reversal. An ordinary payment or journal is not cancelled as Payment Made. A forced failure on the last refund journal rolls the earlier cancellations back.

Identity policy tests: `TestPaymentMadeLegacyReplayMatchesRequest`, `TestPaymentMadeReplayAllocationsRefundsAndOwnership`, `TestPluginInvoiceReplayBindsBusinessType`, `TestFinanceApproveChecksVersion`, `TestItemKeepsAlternateUnitSupplyAndExpense`, `TestOrderDraftChooseManufacturer`.

Proof on this working tree, disposable database `spj_duet_corr_test` only:

- `TEST_DATABASE_URL=.../spj_duet_corr_test SPJ_REQUIRE_DB_TESTS=1 go test ./cmd/api -count=1` passed in 471s.
- `go test ./internal/finance ./internal/sales ./internal/inventory ./internal/archcheck ./internal/plugin -count=1` passed.
- Browser on localhost:3012, disposable database `spj_stale_ui_test`: a 100.00 draft opened for approval, edited to 120.00, then approved at the opened version. The page showed the stale message, the draft stayed 120.00 at version 2, and a fresh review posted `PUNEPY2627000001` at 120.00.

### Disposable combinations, not delivered

Duet branches were not edited or pushed.

- Fixed Pump `#126` `834eaa68` with this Common tree. Local-only patches: drop the duplicate `00113_plugin_registry_business.sql` file, skip the journal source CHECK rewrite when Common 00117 has already removed it, and mount business modules once. `TestPumpCorrectionMode` and `TestFixedPumpShift` passed. Correction Mode still refuses 10 L to 15 L with `C-AMEND-1`. `TestAmendPostedSaleInPlace` passed on the combination. Duet still has to call `sales.AmendSalesInvoice`. Legacy reversed-shift recovery stays guarded.
- Moving Pump `#137` `c64cea9f` unchanged. `TestMovingPumpStage4` and `TestMovingPumpCorrectionKept` passed. Close sets the due date from credit days. The close path does not call `sales.PartyCreditHold`.
- H&T `#133` `cbcafb15` unchanged. `SPJ_FINANCE_APPROVE_CONTRACT=1 TestFinanceApproveChecksVersion` failed: approve of reviewed version 1 after an edit to version 2 returned 200. `payment-detail.tsx` and `payment-form.tsx` still post approval with no body. `TestHandlingFlows`, `TestHandlingRake` and `TestHandlingContractRenewal` passed. Claim-amendment, TDS certificate and occupied-1410 tests named in the earlier handoff are not on this tip.
- Warehouse CNF `#136` `940d5b60` unchanged. `TestCNFFocused`, `TestCNFNumberContinuity` and `TestCNFWarehouse` passed. `postFee` inserts `sales_invoices` itself and calls `billing_hold`, not `sales.PostPluginInvoice` or `sales.PartyCreditHold`.

Release readiness is not claimed.
