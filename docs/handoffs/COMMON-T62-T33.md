# Common T62, T33 and client delivery

Current developer: Cursor, 27 December 2026.

| Field | Entry |
|---|---|
| Assignment | Rajan, 27 December 2026: continue draft PR #128 on `cursor-common-t62-t33-9bfb` from reviewed head `bf654c57b20da9a42720b49bc99aa386642d9752`. Fix challan-invoice credit-return source selection, credit-note cancel godown demand, and one focused regression. Do not open a new PR. Petroleum stays on #126. #124 waits for merge and post-merge CI. |
| Branch | `cursor-common-t62-t33-9bfb`, from main `b1b4cd30dab45c6d2a4eb34ddf983520eb586bea`. |
| Previous pushed full SHA | `bf654c57b20da9a42720b49bc99aa386642d9752` |
| Migrations | Common keeps `00104_supplier_irn_ewb.sql`. This batch adds no migration. #126 was not edited. Duet's next version is `00105`. |
| Not changed | Six levels, Head Office, live settings, secrets, deploy. No merge. Numbering, reconciliation and CSV import stay as merged. |

## Done

T62 and T33 remain as pushed on `c8c5f8d`.

Earlier on this draft: godown quantity follows the document date and the three negative-stock flags on sales; a credit-note return restores the source godown; inventory outward documents check godown quantity. Common registers honour the shared row size. E-document cards show why a document is not applicable. A no-op customer, supplier or item save leaves attribution unchanged. A posted invoice keeps its saved customer phone.

This follow-up: a credit return from a challan-billed invoice takes godown, manufacturer, pack and cost from the saved challan move; a direct line still uses the invoice move. Credit-note cancel checks dated quantity in that godown and the same maker/pack. A rejected cancel leaves status, stock and ledger unchanged. Adjustment and received-transfer cancel use the original inward godown. Debit-note return still checks the bill move's godown and now checks maker/pack in that godown.

Proof: `TestChallanInvoiceCreditReturn`, `TestClientDeliveryStockAndNotes`, `TestT60ClientFlowsReconcile`, `TestNegativeStockFlags`, `TestMakerPackStock`, `TestManufacturerPackChallanToInvoice`, `TestBillingHolds`, `TestF66StartedYears`, `register-pagesize.test.ts`, `applicability.test.ts`. Classification is in `docs/COMMON_CLIENT_DELIVERY.md`.

## Duet handoff

Do not edit #126 from this PR. After Common `00104` lands, Duet renumbers `00104_fixed_pump.sql` to `00105`. A demo database already at pump version 104: backup first; Common release refuses a mismatched `00104` checksum; Duet then applies missing `00103`, adds the supplier IRN columns, and records pump as `00105` without dropping pump tables.

## Next

Push this follow-up on the same draft. Keep the earlier Infrastructure run as a checkpoint. Use the final head for release evidence. Rajan merges. Do not merge. #124 waits for that merge and post-merge CI. External UAT still needs staging, devices, mailbox, T03 live rollout, T24 A39 and T56 MASTER-07.
