# Master request identity

Current developer: CURSOR since 2026-12-26. Rajan asked on 26 December 2026 to push every ready draft.

| Field | Record |
|---|---|
| Assignment | Rajan, 26 December 2026: push every ready draft. Merge as each PR CI goes green, in stack order. |
| Branch | `cursor-master-identity-9bfb` from `cursor-bom-identity-9bfb`. Stacked on the BOM identity PR. |
| Rule | A new customer, supplier or item without a UUID `Idempotency-Key` is refused and writes nothing. The same key returns the master the first request made, including a blank code that was assigned automatically. The forms keep one identity for the open dialog. |
| Not changed | ACCESS_SCOPE and OPERATIONAL_SCOPE stay off. Six levels unchanged. No live data. CSV import commits keep their own key rule. |
| Checks | `TestMasterNeedsRequestIdentity`, `TestBOMNeedsRequestIdentity`, `TestConvertAndBillReplay`, `TestDocumentsRefuseInactiveItem`, `TestApproveRefusesInactiveParty` and `TestF23ScopeModes` passed locally on 26 December 2026. Masters `TestItemFromGroupProduct`, `TestItemFormUsesUnits` and `TestUnitSharedAcrossCompaniesYearsAndBranch` passed on a throwaway migrated database. Frontend `tsc --noEmit`, `items.test.tsx` and `codelock-edit.test.tsx` passed. |
| Previous pushed full SHA | none |
| Next | Stacked on the BOM identity PR. Merge this PR only after that PR is merged and this PR CI is green. |
