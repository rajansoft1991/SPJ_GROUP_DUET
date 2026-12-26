# Inactive item on documents

Current developer: CURSOR since 2026-12-26. Local draft only. Do not push until Rajan asks. No new push while an earlier PR is unmerged.

| Field | Record |
|---|---|
| Assignment | Keep working and keep each next delivery gap as a local draft. Earlier local drafts: `cursor-doc-identity-9bfb`, `cursor-journal-party-9bfb`. |
| Branch | `cursor-inactive-item-9bfb` from `cursor-journal-party-9bfb` at `a91b75f`. Not pushed. |
| Rule | Saving, editing or approving a new invoice, bill, quotation, sales order or purchase order is refused when a chosen item is inactive. A draft made from an earlier approved document can still be finished after that item is marked inactive. Credit notes, debit notes and goods receipts stay as they are, because they follow the source document. |
| Not changed | ACCESS_SCOPE and OPERATIONAL_SCOPE stay off. Six levels unchanged. No live data. |
| Checks | `TestDocumentsRefuseInactiveItem` passed locally. |
| Previous pushed full SHA | none |
| Next | Keep this draft local. Push one ready draft only when Rajan says to push, and only after the previous PR is merged. |
