# Convert and receipt-bill replay

Current developer: CURSOR since 2026-12-26. Rajan asked on 26 December 2026 to push every ready draft.

| Field | Record |
|---|---|
| Assignment | Rajan, 26 December 2026: push every ready draft. Merge as each PR CI goes green, in stack order. |
| Branch | `cursor-convert-replay-9bfb` from `cursor-inactive-item-9bfb`. Stacked on the inactive-item PR. |
| Rule | Retrying convert of a quotation, sales order or purchase order returns the live document the first convert made. Retrying receipt-to-bill with the same supplier invoice returns the bill the first request made. A purchase order whose goods already came in on a receipt still refuses a direct bill. |
| Not changed | ACCESS_SCOPE and OPERATIONAL_SCOPE stay off. Six levels unchanged. No live data. |
| Checks | `TestConvertAndBillReplay` passed locally on 26 December 2026. Quotation convert, purchase-order convert and receipt-to-bill each retry to the same document with 200. CI on `5b01043` failed Regression (F07): the updated PR03 check ran against the older baseline API, which still refuses a second convert with 409. The baseline run now keeps that 409; the candidate run still expects 200 and the same invoice. |
| Previous pushed full SHA | `5b010437caa3ebd41b54fff97cc659538435b446` |
| Next | Stacked on the inactive-item PR. Merge this PR only after that PR is merged and this PR CI is green. |
