# Party request identity

Current developer: CURSOR since 2026-12-26. Rajan asked on 26 December 2026 to push every ready draft.

| Field | Record |
|---|---|
| Assignment | Rajan, 26 December 2026: push every ready draft. Merge as each PR CI goes green, in stack order. |
| Branch | `cursor-party-identity-9bfb` from `cursor-employee-identity-9bfb`. Stacked on the employee identity PR. |
| Rule | A new party without a UUID `Idempotency-Key` is refused and writes nothing. The same key returns the party the first request made, including a blank code that was assigned automatically. The form keeps one identity for the open dialog. |
| Not changed | ACCESS_SCOPE and OPERATIONAL_SCOPE stay off. Six levels unchanged. No live data. Party approval, GSTIN add and account link stay as they are. |
| Checks | `TestPartyNeedsRequestIdentity`, `TestPartyIdentity`, `TestPartyAccounts` and `TestPartyAutoLinkAndBalances` passed locally on 26 December 2026 on a throwaway migrated database. Frontend `tsc --noEmit` and `parties.test.tsx` passed. |
| Previous pushed full SHA | none |
| Next | Stacked on the employee identity PR. Merge this PR only after that PR is merged and this PR CI is green. |
