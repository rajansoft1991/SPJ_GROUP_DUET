# Party request identity

Current developer: CURSOR since 2026-12-26. Local draft only. Do not push until Rajan asks. No new push while an earlier PR is unmerged.

| Field | Record |
|---|---|
| Assignment | Keep working and keep each next delivery gap as a local draft. |
| Branch | `cursor-party-identity-9bfb` from `cursor-employee-identity-9bfb` at `998bf74`. Not pushed. |
| Rule | A new party without a UUID `Idempotency-Key` is refused and writes nothing. The same key returns the party the first request made, including a blank code that was assigned automatically. The form keeps one identity for the open dialog. |
| Not changed | ACCESS_SCOPE and OPERATIONAL_SCOPE stay off. Six levels unchanged. No live data. Party approval, GSTIN add and account link stay as they are. |
| Checks | `TestPartyNeedsRequestIdentity`, `TestPartyIdentity`, `TestPartyAccounts` and `TestPartyAutoLinkAndBalances` passed locally on 26 December 2026 on a throwaway migrated database. Frontend `tsc --noEmit` and `parties.test.tsx` passed. |
| Previous pushed full SHA | none |
| Next | Keep this draft local. Push one ready draft only when Rajan says to push, and only after the previous PR is merged. |
