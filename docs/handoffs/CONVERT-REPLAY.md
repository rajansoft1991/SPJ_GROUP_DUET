# Convert and receipt-bill replay

Current developer: CURSOR since 2026-12-26. Local draft only. Do not push until Rajan asks. No new push while an earlier PR is unmerged.

| Field | Record |
|---|---|
| Assignment | Keep working and keep each next delivery gap as a local draft. |
| Branch | `cursor-convert-replay-9bfb` from `cursor-inactive-item-9bfb` at `5e991d0`. Not pushed. |
| Rule | Retrying convert of a quotation, sales order or purchase order returns the live document the first convert made. Retrying receipt-to-bill with the same supplier invoice returns the bill the first request made. A purchase order whose goods already came in on a receipt still refuses a direct bill. |
| Not changed | ACCESS_SCOPE and OPERATIONAL_SCOPE stay off. Six levels unchanged. No live data. |
| Checks | `TestConvertAndBillReplay` passed locally on 26 December 2026. Quotation convert, purchase-order convert and receipt-to-bill each retry to the same document with 200. |
| Previous pushed full SHA | none |
| Next | Keep this draft local. Push one ready draft only when Rajan says to push, and only after the previous PR is merged. |
