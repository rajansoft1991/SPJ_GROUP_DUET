# BOM request identity

Current developer: CURSOR since 2026-12-26. Local draft only. Do not push until Rajan asks. No new push while an earlier PR is unmerged.

| Field | Record |
|---|---|
| Assignment | Keep working and keep each next delivery gap as a local draft. |
| Branch | `cursor-bom-identity-9bfb` from `cursor-payroll-replay-9bfb` at `d8c3201`. Not pushed. |
| Rule | A new bill of materials without a UUID `Idempotency-Key` is refused and writes nothing. The same key returns the bill of materials the first request made. The form already keeps one identity for the open dialog. |
| Not changed | ACCESS_SCOPE and OPERATIONAL_SCOPE stay off. Six levels unchanged. No live data. |
| Checks | `TestBOMNeedsRequestIdentity`, `TestApproveRefusesInactiveStockItem`, `TestManufacturingCostHidden` and `TestCodeLock` passed locally on 26 December 2026. Frontend `tsc --noEmit` and `codelock-edit.test.tsx` passed. |
| Previous pushed full SHA | none |
| Next | Keep this draft local. Push one ready draft only when Rajan says to push, and only after the previous PR is merged. |
