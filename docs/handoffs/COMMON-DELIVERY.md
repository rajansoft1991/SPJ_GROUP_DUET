# Common delivery gaps

| Field | Entry |
|---|---|
| Assignment, ID, original branch → main, PR and permitted paths | Rajan, 27 December 2026: Common-only draft from current main. Numbering check, T60 reconcile, T36, T35, T11/T34. Then reject a partial horizontal CSV import. Petroleum stays on #126. |
| Current developer, session and start time | Cursor |
| Previous pushed full SHA | `f56e7a6a67009e88120453504b7099ca6cb51d30` |
| Last verified main SHA included | `45da761bfdac5c8cf086f35b98d9f0f3ccf1f377`. #125 merged. |
| Checks run | `TestT36HorizontalVerticalSamePreview`, `TestHorizontalRejectsPartialFile`, `TestHorizontalInvoiceImportRejectsPartial`, `TestHorizontalBillImportRejectsPartial`, `TestReadImport` and `TestT36HorizontalImportRejectsPartial` passed. Valid horizontal invoice and bill files still import. Malformed CSV, a non-empty item row without a document key, and a line past 20 reject the whole preview and commit. |
| Blockers | Staging, device and mailbox HOLD. |
| Owner decisions | 16-character series already approved. MASTER-07 Keep. F66 carry. Rajan merges. |
