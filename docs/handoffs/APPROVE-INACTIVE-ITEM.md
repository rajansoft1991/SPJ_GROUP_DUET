# Approve inactive stock item

Current developer: CURSOR since 2026-12-26. Rajan asked on 26 December 2026 to push every ready draft.

| Field | Record |
|---|---|
| Assignment | Rajan, 26 December 2026: push every ready draft. Merge as each PR CI goes green, in stack order. |
| Branch | `cursor-approve-inactive-item-9bfb` from `cursor-convert-replay-9bfb`. Stacked on the convert-replay PR. |
| Rule | Approving a stock adjustment or transfer, or completing a production order, is refused when a chosen item is inactive. The draft stays a draft. Saving already refused an inactive item. |
| Not changed | ACCESS_SCOPE and OPERATIONAL_SCOPE stay off. Six levels unchanged. No live data. |
| Checks | `TestApproveRefusesInactiveStockItem` passed locally on 26 December 2026. Adjustment approve and production complete both stayed draft with 409 `item_inactive`. |
| Previous pushed full SHA | none |
| Next | Stacked on the convert-replay PR. Merge this PR only after that PR is merged and this PR CI is green. |
