# BOM request identity

Current developer: CURSOR since 2026-12-26. Rajan asked on 26 December 2026 to push every ready draft.

| Field | Record |
|---|---|
| Assignment | Rajan, 26 December 2026: push every ready draft. Merge as each PR CI goes green, in stack order. |
| Branch | `cursor-bom-identity-9bfb` from `cursor-payroll-replay-9bfb`. Stacked on the payroll-replay PR. |
| Rule | A new bill of materials without a UUID `Idempotency-Key` is refused and writes nothing. The same key returns the bill of materials the first request made. The form already keeps one identity for the open dialog. |
| Not changed | ACCESS_SCOPE and OPERATIONAL_SCOPE stay off. Six levels unchanged. No live data. |
| Checks | `TestBOMNeedsRequestIdentity`, `TestApproveRefusesInactiveStockItem`, `TestManufacturingCostHidden` and `TestCodeLock` passed locally on 26 December 2026. Frontend `tsc --noEmit` and `codelock-edit.test.tsx` passed. |
| Previous pushed full SHA | none |
| Next | Stacked on the payroll-replay PR. Merge this PR only after that PR is merged and this PR CI is green. |
