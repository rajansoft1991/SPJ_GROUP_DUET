# Four delivery fixes

Current developer: Cursor, 26 December 2026.

| Field | Entry |
|---|---|
| Assignment | Rajan, 26 December 2026: from latest main `b29c2dae3f527aef3de1f05c7a58fd07d227845d` (#118 merged), one draft PR with stock integrity, e-document GSTIN, party retry after upgrade, and voucher preflight. |
| Branch | `cursor-four-delivery-fixes-9bfb` → `main`. Remote already has branch `cursor`, so `cursor/...` cannot be pushed. |
| Previous pushed full SHA | `c73e48e8e0c93b84473192f2ffc0e6484a8391dc` |
| Main merged in | `d1a7dc8f67afad19b22baabbb076e65c0c722da7` (#120). No file overlap with this branch. |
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

## Review fixes, 26 December 2026

1. Party retry writes `group_request_keys` only through `idem.RememberGroup`. A held key with a different payload or result is `idempotency_mismatch`.
2. Transfer cancel checks destination stock on the receipt date, the date of the reversal. Goods still there can be cancelled. Goods already used still stop the cancel.
3. A transfer with no saved destination GSTIN stops e-way generation. An unregistered customer invoice still uses URP.
4. F07 `ensureStockAt` seeds opening stock on the invoice date. The backdated stock guard stays.

Before, on `e894afc`: `TestRepositoryBoundaries` failed on the masters write; transfer cancel returned 409 with 0 at the destination; interstate e-way used URP; party retry ignored a conflicting group key; F07 `TestG01_BankReplay` failed because opening stock was dated today.

## After merging main `d1a7dc8`

Synthetic PostgreSQL on the merged tree: `TestRepositoryBoundaries`, `TestUpgradeFromMerged118`, `TestRefundDateNotBeforeSource`, `TestSalesOrderConvertBillingHold`, GST coverage, refund boundary and race, `TestStockIntegrityDates`, `TestTransferCancelUsesReceiptDate`, `TestEDocumentSavedGSTIN`, `TestPartyRetryAfterUpgrade`, `TestNegativeStockD2` passed.

On `c73e48e`, Backend and F07 passed. Infra deploy scenarios were still running.

## Next

Draft PR for review. Do not merge.
