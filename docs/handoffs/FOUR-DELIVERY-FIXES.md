# Four delivery fixes

Current developer: Cursor, 26 December 2026.

| Field | Entry |
|---|---|
| Assignment | Rajan, 26 December 2026: from latest main `b29c2dae3f527aef3de1f05c7a58fd07d227845d` (#118 merged), one draft PR with stock integrity, e-document GSTIN, party retry after upgrade, and voucher preflight. |
| Branch | `cursor-four-delivery-fixes-9bfb` → `main`. Remote already has branch `cursor`, so `cursor/...` cannot be pushed. |
| Previous pushed full SHA | none |
| Migrations | Main ends at `00089_gst_attribution`. This PR adds `00090_party_legacy_request_keys.sql`. Applied migrations are unchanged. |
| Not changed | Six levels, G1–G7, Head Office, ACCESS_SCOPE and OPERATIONAL_SCOPE stay off. Issued voucher numbers, 4+2+4+6 format, and migration `00081` stay. No merge, deploy, or live data. |

## Fixes

1. Stock integrity. Outward checks use the document date. A later receipt does not cover an earlier sale, and a later balance cannot go below zero. Goods receipt cancel that would take stock below zero is refused; status, stock and ledger stay. D2 exemption and override stay.
2. E-document GSTIN. E-way bills use the invoice saved issuing GSTIN and the transfer saved source and destination GSTIN. A missing historical issuing GSTIN stops generation until evidence and approval. Issued e-documents stay.
3. Party retry. An old company-scoped key returns the same party when operation, payload, party and group are confirmed, including a retry from another company of the same group. An unclear key is `review_required`. Another group stays isolated.
4. Voucher preflight. Read-only check of formatted and legacy numbers for leading zero, serial zero, overflow and collisions.

## Checks

Before, on `b29c2da`: `TestPreflightRewrite` missed a formatted leading zero; `TestStockIntegrityDates` approved a backdated sale; `TestEDocumentSavedGSTIN` used the later branch GSTIN; `TestPartyRetryAfterUpgrade` created a second party.

After, synthetic PostgreSQL: those four tests passed; `TestNegativeStockD2`, `TestVoucherPreflightCompanyScope`, `TestD3TransferNumbers`, `TestPartyNeedsRequestIdentity`, `TestUpgradeFromMerged118` (89 to 90), GST coverage, refund boundary and race, `TestRefundVoucher`, `TestRefundAdvance`, readiness upgrade and drift, and `gst-holds.test.tsx` passed.

## Next

Draft PR for review. Do not merge.
