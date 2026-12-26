# Inactive item on documents

Current developer: CURSOR since 2026-12-26. Rajan asked on 26 December 2026 to push every ready draft.

| Field | Record |
|---|---|
| Assignment | Rajan, 26 December 2026: push every ready draft. Merge as each PR CI goes green, in stack order. |
| Branch | `cursor-inactive-item-9bfb` from `cursor-journal-party-9bfb` at `3f07b48`, stacked on PR #103. Rebased onto that head after PR #102 merged. |
| Rule | Saving, editing or approving a new invoice, bill, quotation, sales order or purchase order is refused when a chosen item is inactive. A draft made from an earlier approved document can still be finished after that item is marked inactive. Credit notes, debit notes and goods receipts stay as they are, because they follow the source document. |
| Not changed | ACCESS_SCOPE and OPERATIONAL_SCOPE stay off. Six levels unchanged. No live data. |
| Checks | `TestDocumentsRefuseInactiveItem` passed locally. |
| Previous pushed full SHA | none |
| Next | Stacked on PR #103. Merge this PR only after PR #103 is merged and this PR CI is green. |
