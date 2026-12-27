# Common delivery gaps · 27 December 2026

Base: Common main `45da761bfdac5c8cf086f35b98d9f0f3ccf1f377` after #125 merged. Petroleum #126 stays on demo.

This note splits the #124 F56 map. Verified rows are reused. Only actual Common code gaps that block client delivery are fixed here.

## Code gaps fixed in this batch

| T-ID | Gap | Fix | Test |
|---|---|---|---|
| T15 | D3 note still described 17-character transfer numbers | Four-character transfers already issue the approved 16-character series; the note now matches the live issue | `TestD3TransferNumbers` |
| T16 | F43 note and unit test still described the old POS series | Four-character POS issues `MH04PS2627000001`; serial 1000000 is refused | `TestF43POSNumberLengths`, `TestF43POSNumbersLive` |
| T60 | Purchase payment, purchase return and party ledger were not in the F45 pack | Opening, purchase to payment, sale to receipt and returns reconcile to stock, party ledger and trial balance | `TestT60ClientFlowsReconcile` |
| T36 | Only the vertical invoice and bill file was accepted | Horizontal files expand to the same preview and commit. A malformed row, a non-empty item row without a document key, or a line past 20 rejects the whole file | `TestT36HorizontalVerticalSamePreview`, `TestHorizontalRejectsPartialFile`, `TestT36HorizontalImportRejectsPartial` |
| T35 | Invoice and bill lists had CSV only; goods receipts had no export | CSV, XLSX and Print on those registers | `TestT35RegisterExport` |
| T11, T34 | Company customers, suppliers and items had no history screen | History shows before and after; GSTIN is masked. Reads go through `audit.EntityHistory` with company scope | `TestT11CompanyMasterHistory`, `TestRepositoryBoundaries` |

## Evidence gaps, reused or still open

T09, T10, T18, T21, T22, T23, T26, T27, T28, T29, T33, T37, T40, T49, T50, T55, T57, T61, T64: the related screens or tests exist in part. This batch does not add a new product for them.

T04, T20, T54: group masters exist; company customers, suppliers, items and accounts stay company-owned. MASTER-07 stays Keep. Manufacturer and pack stock is #125 and is not on this main.

T03: scoped-access tests passed; live `ACCESS_SCOPE` and `OPERATIONAL_SCOPE` stay off.

## External blockers

| T-ID | Blocker |
|---|---|
| T12, T14 | Approved staging, a real mailbox and physical devices are missing. Local catcher and browser emulation are not those checks. HOLD. |
| T24 | A39 owner crosswalk is still open. |
| T56 | MASTER-07 Keep. No conversion. |
| T63 | Physical-device proof is blocked. The DC/GT screens themselves are verified. |

F66 opening: the closed year's balance remains the opening. No separate opening entry.
