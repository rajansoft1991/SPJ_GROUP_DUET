# Master request identity

Current developer: CURSOR since 2026-12-26. Local draft only. Do not push until Rajan asks. No new push while an earlier PR is unmerged.

| Field | Record |
|---|---|
| Assignment | Keep working and keep each next delivery gap as a local draft. |
| Branch | `cursor-master-identity-9bfb` from `cursor-bom-identity-9bfb` at `a62aada`. Not pushed. |
| Rule | A new customer, supplier or item without a UUID `Idempotency-Key` is refused and writes nothing. The same key returns the master the first request made, including a blank code that was assigned automatically. The forms keep one identity for the open dialog. |
| Not changed | ACCESS_SCOPE and OPERATIONAL_SCOPE stay off. Six levels unchanged. No live data. CSV import commits keep their own key rule. |
| Checks | `TestMasterNeedsRequestIdentity`, `TestBOMNeedsRequestIdentity`, `TestConvertAndBillReplay`, `TestDocumentsRefuseInactiveItem`, `TestApproveRefusesInactiveParty` and `TestF23ScopeModes` passed locally on 26 December 2026. Masters `TestItemFromGroupProduct`, `TestItemFormUsesUnits` and `TestUnitSharedAcrossCompaniesYearsAndBranch` passed on a throwaway migrated database. Frontend `tsc --noEmit`, `items.test.tsx` and `codelock-edit.test.tsx` passed. |
| Previous pushed full SHA | none |
| Next | Keep this draft local. Push one ready draft only when Rajan says to push, and only after the previous PR is merged. |
