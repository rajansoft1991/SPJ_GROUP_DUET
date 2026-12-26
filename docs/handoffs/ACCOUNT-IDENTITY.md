# Account request identity

Current developer: CURSOR since 2026-12-26. Local draft only. Do not push until Rajan asks. No new push while an earlier PR is unmerged.

| Field | Record |
|---|---|
| Assignment | Keep working and keep each next delivery gap as a local draft. |
| Branch | `cursor-account-identity-9bfb` from `cursor-party-identity-9bfb` at `5254ed8`. Not pushed. |
| Rule | A new account without a UUID `Idempotency-Key` is refused and writes nothing. The same key returns the account the first request made, so a lost reply is not shown as a duplicate code. The form keeps one identity for the open dialog. |
| Not changed | ACCESS_SCOPE and OPERATIONAL_SCOPE stay off. Six levels unchanged. No live data. Bank owner and operators stay on the existing bank save. |
| Checks | `TestAccountNeedsRequestIdentity`, `TestCodeLock` and `TestF23ScopeModes` passed locally on 26 December 2026. Frontend `tsc --noEmit` and `codelock-edit.test.tsx` passed. |
| Previous pushed full SHA | none |
| Next | Keep this draft local. Push one ready draft only when Rajan says to push, and only after the previous PR is merged. |
