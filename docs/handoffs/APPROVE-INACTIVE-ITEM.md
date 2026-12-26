# Approve inactive stock item

Current developer: CURSOR since 2026-12-26. Local draft only. Do not push until Rajan asks. No new push while an earlier PR is unmerged.

| Field | Record |
|---|---|
| Assignment | Keep working and keep each next delivery gap as a local draft. Earlier local drafts stay unpushed. |
| Branch | `cursor-approve-inactive-item-9bfb` from `cursor-convert-replay-9bfb` at `26f2c91`. Not pushed. |
| Rule | Approving a stock adjustment or transfer, or completing a production order, is refused when a chosen item is inactive. The draft stays a draft. Saving already refused an inactive item. |
| Not changed | ACCESS_SCOPE and OPERATIONAL_SCOPE stay off. Six levels unchanged. No live data. |
| Checks | `TestApproveRefusesInactiveStockItem` passed locally on 26 December 2026. Adjustment approve and production complete both stayed draft with 409 `item_inactive`. |
| Previous pushed full SHA | none |
| Next | Keep this draft local. Push one ready draft only when Rajan says to push, and only after the previous PR is merged. |
